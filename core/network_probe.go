package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/common/utils"
	"github.com/metacubex/mihomo/component/resolver"
	"github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/tunnel"
)

const (
	networkSettleDelay      = 300 * time.Millisecond
	networkRetryBackoff     = 1200 * time.Millisecond
	primaryProbeConcurrency = 3
	probeBusyRetryDelay     = 50 * time.Millisecond
	resetNetworkMaxDuration = 75 * time.Second
	fallbackProbeMaxBudget  = 30 * time.Second
)

var (
	resetNetworkMu        sync.Mutex
	resetNetworkCancel    context.CancelFunc
	resetNetworkActive    bool
	resetNetworkSuspended bool
	smartProbeCancel      context.CancelFunc
	smartProbeSeq         uint64
	networkProbeRound     atomic.Uint64
	networkProbeInFlight  atomic.Int32
)

func isNetworkProbeInFlight() bool {
	return networkProbeInFlight.Load() > 0
}

// runBoundedProbes owns both the semaphore token and WaitGroup registration.
// A canceled submission never creates a goroutine without a token.
func runBoundedProbes(ctx context.Context, count, limit int, probe func(context.Context, int) bool) bool {
	if count <= 0 || limit <= 0 || ctx.Err() != nil {
		return false
	}
	if limit > count {
		limit = count
	}
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	var mu sync.Mutex
	anySuccess := false
submit:
	for index := 0; index < count; index++ {
		if ctx.Err() != nil {
			break
		}
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			break submit
		}
		if ctx.Err() != nil {
			<-slots
			break
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			if probe(ctx, i) {
				mu.Lock()
				anySuccess = true
				mu.Unlock()
			}
		}(index)
	}
	wg.Wait()
	return anySuccess
}

func isAutoGroup(p *adapter.Proxy) bool {
	if p == nil {
		return false
	}
	switch p.Type() {
	case constant.URLTest, constant.Fallback:
		return true
	default:
		return false
	}
}

func hasPrimaryAutoKeyword(name string) bool {
	lower := strings.ToLower(name)
	for _, kw := range []string{"自动", "auto", "url-test", "best", "优选", "极速", "主力"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// classifyAutoGroups partitions auto groups into primary and secondary based on active selector chains and naming.
func classifyAutoGroups() (primary []*adapter.Proxy, secondary []*adapter.Proxy) {
	allProxies := tunnel.Proxies()
	activeNames := make(map[string]struct{})

	for _, raw := range allProxies {
		p, ok := raw.(*adapter.Proxy)
		if !ok || p.Type() != constant.Selector {
			continue
		}
		chainVisited := map[string]struct{}{
			p.Name(): {},
		}
		curr := p
		for curr != nil {
			pg, ok := UnwrapProxyAdapter(curr.ProxyAdapter).(outboundgroup.ProxyGroup)
			if !ok {
				break
			}
			nowName := pg.Now()
			if nowName == "" {
				break
			}
			activeNames[nowName] = struct{}{}
			if _, visited := chainVisited[nowName]; visited {
				break
			}
			chainVisited[nowName] = struct{}{}
			nextRaw, exists := allProxies[nowName]
			if !exists {
				break
			}
			nextProxy, ok := nextRaw.(*adapter.Proxy)
			if !ok {
				break
			}
			curr = nextProxy
		}
	}

	for _, raw := range allProxies {
		p, ok := raw.(*adapter.Proxy)
		if !ok || !isAutoGroup(p) {
			continue
		}
		_, isActive := activeNames[p.Name()]
		if isActive {
			primary = append(primary, p)
		} else {
			secondary = append(secondary, p)
		}
	}

	if len(primary) == 0 && len(secondary) > 0 {
		primary = secondary
		secondary = nil
	}

	sort.SliceStable(primary, func(i, j int) bool {
		_, aActive := activeNames[primary[i].Name()]
		_, bActive := activeNames[primary[j].Name()]
		if aActive != bActive {
			return aActive
		}
		aHasKw := hasPrimaryAutoKeyword(primary[i].Name())
		bHasKw := hasPrimaryAutoKeyword(primary[j].Name())
		if aHasKw != bHasKw {
			return aHasKw
		}
		return primary[i].Name() < primary[j].Name()
	})
	return primary, secondary
}

type failureResetter interface {
	ResetConsecutiveFailures()
}

func resetAllGroupsConsecutiveFailures() {
	for _, raw := range tunnel.Proxies() {
		if p, ok := raw.(*adapter.Proxy); ok {
			if r, ok := UnwrapProxyAdapter(p.ProxyAdapter).(failureResetter); ok {
				r.ResetConsecutiveFailures()
			}
		}
	}
}

type candidateCountGroup interface {
	GetProxies(touch bool) []constant.Proxy
}

type timeoutAwareGroup interface {
	TestTimeout() time.Duration
}

func getGroupCandidateCount(proxy *adapter.Proxy) int {
	if proxy == nil {
		return 1
	}
	unwrapped := UnwrapProxyAdapter(proxy.ProxyAdapter)
	if cg, ok := unwrapped.(candidateCountGroup); ok {
		return len(cg.GetProxies(false))
	}
	if pg, ok := unwrapped.(outboundgroup.ProxyGroup); ok {
		return len(pg.Proxies())
	}
	return 1
}

func getGroupTestTimeout(proxy *adapter.Proxy) time.Duration {
	if proxy == nil {
		return 5 * time.Second
	}
	unwrapped := UnwrapProxyAdapter(proxy.ProxyAdapter)
	if tg, ok := unwrapped.(timeoutAwareGroup); ok {
		if d := tg.TestTimeout(); d > 0 {
			return d
		}
	}
	return 5 * time.Second
}

func calculateGroupProbeBudget(proxy *adapter.Proxy, competingCandidates ...int) time.Duration {
	count := getGroupCandidateCount(proxy)
	competing := 0
	if len(competingCandidates) > 0 && competingCandidates[0] > 0 {
		competing = competingCandidates[0]
	}
	timeout := getGroupTestTimeout(proxy)
	return outboundgroup.RoundBudget(count+competing, timeout)
}

type contextHealthCheckedGroup interface {
	HealthCheckContext(context.Context) (map[string]uint16, error)
}

// A probe from an earlier network may still hold the group while its canceled
// dials unwind. Wait within this round's budget, then test the current network.
func healthCheckWhenAvailable(ctx context.Context, checker contextHealthCheckedGroup) (map[string]uint16, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		results, err := checker.HealthCheckContext(ctx)
		if !errors.Is(err, outboundgroup.ErrHealthCheckInFlight) {
			return results, err
		}
		if !waitOrCancel(ctx, probeBusyRetryDelay) {
			return nil, ctx.Err()
		}
	}
}

func probeGroupsConcurrently(ctx context.Context, groups []*adapter.Proxy) bool {
	if len(groups) == 0 {
		return false
	}
	return len(probeGroupsCollectFailed(ctx, groups)) == 0
}

func probeGroupsCollectFailed(ctx context.Context, groups []*adapter.Proxy) []*adapter.Proxy {
	if len(groups) == 0 {
		return nil
	}
	totalCandidates := 0
	for _, g := range groups {
		totalCandidates += getGroupCandidateCount(g)
	}

	succeeded := make([]bool, len(groups))

	_ = runBoundedProbes(ctx, len(groups), primaryProbeConcurrency,
		func(probeCtx context.Context, index int) bool {
			g := groups[index]
			checker, ok := UnwrapProxyAdapter(g.ProxyAdapter).(contextHealthCheckedGroup)
			if !ok {
				return false
			}
			done := markNetworkProbing(g.Name())
			defer done()

			groupCount := getGroupCandidateCount(g)
			competingCandidates := totalCandidates - groupCount
			if competingCandidates < 0 {
				competingCandidates = 0
			}
			budget := calculateGroupProbeBudget(g, competingCandidates)
			testCtx, cancel := context.WithTimeout(probeCtx, budget)
			defer cancel()
			results, err := healthCheckWhenAvailable(testCtx, checker)
			if err == nil && testCtx.Err() == nil && len(results) > 0 {
				succeeded[index] = true
				return true
			}
			return false
		})

	var failed []*adapter.Proxy
	for i, g := range groups {
		if !succeeded[i] {
			failed = append(failed, g)
		}
	}
	return failed
}

func waitOrCancel(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func cancelResetNetwork() {
	resetNetworkMu.Lock()
	defer resetNetworkMu.Unlock()
	cancelResetNetworkLocked()
}

func cancelResetNetworkLocked() {
	if resetNetworkCancel != nil {
		resetNetworkCancel()
		resetNetworkCancel = nil
	}
	if smartProbeCancel != nil {
		smartProbeCancel()
		smartProbeCancel = nil
	}
}

func beginSmartNetworkProbe() (context.Context, context.CancelFunc, uint64) {
	resetNetworkMu.Lock()
	defer resetNetworkMu.Unlock()
	if resetNetworkSuspended || networkProbeInFlight.Load() > 0 {
		return nil, nil, 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), resetNetworkMaxDuration)
	smartProbeSeq++
	seq := smartProbeSeq
	smartProbeCancel = cancel
	networkProbeInFlight.Add(1)
	return ctx, cancel, seq
}

func finishSmartNetworkProbe(seq uint64, cancel context.CancelFunc) {
	if cancel != nil {
		cancel()
	}
	resetNetworkMu.Lock()
	if smartProbeSeq == seq {
		smartProbeCancel = nil
	}
	resetNetworkMu.Unlock()
	networkProbeInFlight.Add(-1)
}

// A stopped session cannot be restarted by a delayed network-change callback.
// Both this flag and the probe context are changed under the same lock.
func setNetworkProbeSession(active bool) {
	resetNetworkMu.Lock()
	defer resetNetworkMu.Unlock()
	resetNetworkActive = active
	cancelResetNetworkLocked()
}

// Resuming only removes the suspension gate; it never starts a stopped session.
func setNetworkProbeSuspended(suspended bool) {
	resetNetworkMu.Lock()
	defer resetNetworkMu.Unlock()
	resetNetworkSuspended = suspended
	if suspended {
		cancelResetNetworkLocked()
	}
}

func beginResetNetwork(reset func()) (context.Context, context.CancelFunc) {
	resetNetworkMu.Lock()
	defer resetNetworkMu.Unlock()
	if !resetNetworkActive || resetNetworkSuspended {
		return nil, nil
	}
	cancelResetNetworkLocked()
	ctx, cancel := context.WithTimeout(context.Background(), resetNetworkMaxDuration)
	resetNetworkCancel = cancel
	// Keep synchronous cleanup inside the lifecycle boundary. Otherwise a reset
	// accepted just before stop could close a newly started session's sockets.
	// HTTP probes run after this lock is released and use the cancelable context.
	reset()
	return ctx, cancel
}

func snapshotGroupSelections(groups []*adapter.Proxy) map[string]string {
	res := make(map[string]string, len(groups))
	for _, g := range groups {
		if pg, ok := UnwrapProxyAdapter(g.ProxyAdapter).(outboundgroup.ProxyGroup); ok {
			res[g.Name()] = pg.Now()
		}
	}
	return res
}

func probeProvidersFallback(ctx context.Context, providerMap map[string]P.ProxyProvider) bool {
	type providerProbeItem struct {
		proxy          constant.Proxy
		url            string
		timeout        time.Duration
		expectedStatus utils.IntRanges[uint16]
	}
	var items []providerProbeItem
	seen := make(map[string]bool)
	defaultTestURL := constant.DefaultTestURL()

	for _, p := range providerMap {
		if p == nil {
			continue
		}
		p.Touch()
		url := p.HealthCheckURL()
		if url == "" {
			url = defaultTestURL
		}
		timeout := 5 * time.Second
		var expectedStatus utils.IntRanges[uint16]
		if configured, ok := p.(interface {
			HealthCheckExpectedStatus() utils.IntRanges[uint16]
		}); ok {
			expectedStatus = configured.HealthCheckExpectedStatus()
		}
		if configured, ok := p.(interface{ HealthCheckTimeout() time.Duration }); ok {
			if value := configured.HealthCheckTimeout(); value > 0 {
				timeout = value
			}
		}

		for _, proxy := range p.Proxies() {
			if proxy == nil {
				continue
			}
			dedupKey := fmt.Sprintf("%p|%s|%s|%s", proxy, url, expectedStatus.String(), timeout)
			if !seen[dedupKey] {
				seen[dedupKey] = true
				items = append(items, providerProbeItem{
					proxy:          proxy,
					url:            url,
					timeout:        timeout,
					expectedStatus: expectedStatus,
				})
			}
		}
	}

	probeCtx, probeCancel := context.WithTimeout(ctx, fallbackProbeMaxBudget)
	defer probeCancel()

	return runBoundedProbes(probeCtx, len(items), primaryProbeConcurrency, func(probeCtx context.Context, idx int) bool {
		if probeCtx.Err() != nil {
			return false
		}
		item := items[idx]
		nodeCtx, nodeCancel := context.WithTimeout(probeCtx, item.timeout)
		defer nodeCancel()
		_, err := item.proxy.URLTest(nodeCtx, item.url, item.expectedStatus)
		return err == nil
	})
}

func handleResetNetwork() {
	ctx, cancel := beginResetNetwork(func() {
		closeConnections()
		closeIdleOutbounds(tunnel.Proxies(), tunnel.Providers())
		resolver.ResetConnection()
		handleFlushDnsCache()
		resetAllGroupsConsecutiveFailures()
	})
	if ctx == nil {
		return
	}

	probeRound := networkProbeRound.Add(1)
	resetCtx := outboundgroup.WithProbeRound(ctx, probeRound)
	networkProbeInFlight.Add(1)

	go func(resetCtx context.Context) {
		defer networkProbeInFlight.Add(-1)
		defer cancel()
		defer outboundgroup.CleanupProbeRound(probeRound)

		if !waitOrCancel(resetCtx, networkSettleDelay) {
			return
		}

		primaryGroups, secondaryGroups := classifyAutoGroups()
		beforeSelections := snapshotGroupSelections(primaryGroups)

		if len(primaryGroups) > 0 {
			failedGroups := probeGroupsCollectFailed(resetCtx, primaryGroups)
			ok := len(failedGroups) == 0
			if !ok && waitOrCancel(resetCtx, networkRetryBackoff) {
				handleFlushDnsCache()
				retryRound := networkProbeRound.Add(1)
				retryCtx := outboundgroup.WithProbeRound(resetCtx, retryRound)
				defer outboundgroup.CleanupProbeRound(retryRound)
				failedGroups = probeGroupsCollectFailed(retryCtx, failedGroups)
				ok = len(failedGroups) == 0
			}
			if resetCtx.Err() == nil {
				if ok && len(secondaryGroups) == 0 {
					markSmartNetworkHandled()
				} else if smartPickEnabled() {
					scheduleSmartNetworkTest()
				}
			}
		} else if probeProvidersFallback(resetCtx, tunnel.Providers()) && resetCtx.Err() == nil {
			markSmartNetworkHandled()
		}

		if resetCtx.Err() != nil {
			return
		}

		hasChanged := false
		for _, g := range primaryGroups {
			if pg, ok := UnwrapProxyAdapter(g.ProxyAdapter).(outboundgroup.ProxyGroup); ok {
				before := beforeSelections[g.Name()]
				after := pg.Now()
				if before != "" && after != "" && before != after {
					hasChanged = true
					if !isGroupProxyAlive(g.ProxyAdapter, before) {
						go handleCloseGroupStaleConnections(g.Name(), before, time.Now())
					}
				}
			}
		}
		if hasChanged {
			notifyGroupsChanged()
		}
	}(resetCtx)
}
