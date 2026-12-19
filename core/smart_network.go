package main

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
)

const (
	smartNetworkSettle = 5 * time.Second
	smartNetworkRetest = time.Minute
)

var smartNetwork struct {
	mu      sync.Mutex
	enabled bool
	key     string
	timer   *time.Timer
	tested  time.Time
	changed atomic.Int64
}

func configureSmartNetwork(enable bool, key string) {
	s := &smartNetwork
	s.mu.Lock()
	s.enabled = enable
	s.mu.Unlock()
	setNetworkKey(key)
}

func setNetworkKey(key string) {
	s := &smartNetwork
	s.mu.Lock()
	changed := key != "" && s.key != "" && key != s.key
	if key != "" {
		s.key = key
	}
	if changed {
		s.changed.Store(time.Now().UnixNano())
		if !isCoreSuspended() {
			scheduleSmartNetworkTestLocked()
		}
	}
	network := ""
	if s.enabled {
		network = s.key
	}
	reload := setDelayNetwork(network)
	s.mu.Unlock()
	if changed {
		markDelayGrace()
	}
	if reload {
		if isCoreSuspended() {
			invalidateSmartPick()
		} else {
			reloadSmartPick()
		}
	}
}

func stopSmartNetworkTimer() {
	s := &smartNetwork
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
}

func markSmartNetworkHandled() {
	s := &smartNetwork
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.tested = time.Now()
	s.mu.Unlock()
}

func scheduleSmartNetworkTest() {
	s := &smartNetwork
	s.mu.Lock()
	defer s.mu.Unlock()
	scheduleSmartNetworkTestLocked()
}

func scheduleSmartNetworkTestLocked() {
	s := &smartNetwork
	if s.timer != nil {
		s.timer.Stop()
	}
	delay := max(smartNetworkSettle, time.Until(s.tested.Add(smartNetworkRetest)))
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() { runSmartNetworkTest(timer) })
	s.timer = timer
}

func runSmartNetworkTest(timer *time.Timer) {
	s := &smartNetwork
	s.mu.Lock()
	if s.timer != timer {
		s.mu.Unlock()
		return
	}
	s.timer = nil
	s.mu.Unlock()
	if !smartPickEnabled() || isCoreSuspended() || !isProxyRunning() {
		return
	}
	if isNetworkProbeInFlight() {
		return
	}
	s.mu.Lock()
	s.tested = time.Now()
	s.mu.Unlock()
	testSmartGroups()
}

func isProxyRunning() bool {
	runLock.Lock()
	defer runLock.Unlock()
	return isRunning
}

func isCoreSuspended() bool {
	return coreSuspended.Load()
}

func collectSmartURLTestGroups() []*adapter.Proxy {
	var groups []*adapter.Proxy
	for _, proxy := range tunnel.Proxies() {
		outbound, group, ok := proxyGroupOf(proxy)
		if !ok {
			continue
		}
		if group.Type() != constant.URLTest {
			continue
		}
		groups = append(groups, outbound)
	}
	return groups
}

func testSmartGroups() {
	groups := collectSmartURLTestGroups()
	if len(groups) == 0 {
		return
	}
	ctx, cancel, seq := beginSmartNetworkProbe()
	if ctx == nil {
		return
	}
	round := networkProbeRound.Add(1)
	probeCtx := outboundgroup.WithProbeRound(ctx, round)
	defer func() {
		finishSmartNetworkProbe(seq, cancel)
		outboundgroup.CleanupProbeRound(round)
	}()
	probeGroupsConcurrently(probeCtx, groups)
	if probeCtx.Err() == nil && !isCoreSuspended() && isProxyRunning() {
		resetSmartPicks(nil)
	}
}
