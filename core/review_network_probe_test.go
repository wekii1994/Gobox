package main

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/adapter/provider"
	"github.com/metacubex/mihomo/common/utils"
	"github.com/metacubex/mihomo/constant"
	cp "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/tunnel"
)

func TestReviewNetworkProbeWaitsForFreshRound(t *testing.T) {
	var calls atomic.Int32
	group := adapter.NewProxy(&mockAutoGroupAdapter{
		name: "busy-then-ready", groupType: constant.URLTest,
		healthCheckContextFunc: func(context.Context) (map[string]uint16, error) {
			if calls.Add(1) == 1 {
				return nil, fmt.Errorf("older network round: %w", outboundgroup.ErrHealthCheckInFlight)
			}
			return map[string]uint16{"fresh-node": 25}, nil
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if !probeGroupsConcurrently(ctx, []*adapter.Proxy{group}) {
		t.Fatal("fresh network probe did not complete after the previous round released the group")
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("reported success without testing the new network: calls=%d, want 2", got)
	}
}

type reviewProviderProbeProxy struct {
	constant.Proxy
	status             string
	budget             time.Duration
	acceptsServerError bool
}

func (p *reviewProviderProbeProxy) URLTest(ctx context.Context, _ string, expected utils.IntRanges[uint16]) (uint16, error) {
	p.status = expected.String()
	p.acceptsServerError = expected.Check(500)
	if deadline, ok := ctx.Deadline(); ok {
		p.budget = time.Until(deadline)
	}
	return 10, nil
}

func TestReviewProviderFallbackPreservesHealthPolicy(t *testing.T) {
	node := &reviewProviderProbeProxy{}
	expected, err := utils.NewUnsignedRanges[uint16]("204")
	if err != nil {
		t.Fatal(err)
	}
	proxies := []constant.Proxy{node}
	hc := provider.NewHealthCheck(proxies, "https://example.test/health", 1500, 0, true, expected)
	pd, err := provider.NewCompatibleProvider("configured-provider", proxies, hc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pd.Close() })
	probeProvidersFallback(context.Background(), map[string]cp.ProxyProvider{pd.Name(): pd})
	if node.status != "204" || node.acceptsServerError {
		t.Errorf("provider HTTP policy lost: expected=%s, accepts 500=%v", node.status, node.acceptsServerError)
	}
	if node.budget <= 0 || node.budget > 1500*time.Millisecond {
		t.Errorf("provider timeout lost: got %v, want at most 1.5s", node.budget)
	}
}

func TestReviewNetworkProbeBusyIsNotSuccess(t *testing.T) {
	group := adapter.NewProxy(&mockAutoGroupAdapter{
		name: "always-busy", groupType: constant.Fallback,
		healthCheckContextFunc: func(context.Context) (map[string]uint16, error) {
			return nil, outboundgroup.ErrHealthCheckInFlight
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if probeGroupsConcurrently(ctx, []*adapter.Proxy{group}) {
		t.Fatal("an unfinished old-network probe must not satisfy a new-network check")
	}
	if isNetworkProbing(group.Name()) {
		t.Fatal("network probing marker leaked after cancellation")
	}
}

func TestSmartNetworkProbeAndSuspendGuards(t *testing.T) {
	t.Cleanup(func() {
		tunnel.UpdateProxies(nil, nil)
		coreSuspended.Store(false)
		stopSmartPickTimer()
		stopSmartNetworkTimer()
		configureSmartPick(false)
		smartNetwork.mu.Lock()
		smartNetwork.enabled = false
		smartNetwork.key = ""
		smartNetwork.tested = time.Time{}
		smartNetwork.mu.Unlock()
	})

	// 1. Suspending must suppress both smartPick and smartNetwork timers.
	coreSuspended.Store(true)
	configureSmartPick(true)
	scheduleSmartPick()
	smartState.mu.Lock()
	hasSmartTimer := smartState.timer != nil
	smartState.mu.Unlock()
	if hasSmartTimer {
		t.Fatal("scheduleSmartPick armed timer while core is suspended")
	}

	smartNetwork.mu.Lock()
	smartNetwork.key = "wifi:home"
	smartNetwork.mu.Unlock()
	setNetworkKey("cell:46000")
	smartNetwork.mu.Lock()
	hasNetTimer := smartNetwork.timer != nil
	smartNetwork.mu.Unlock()
	if hasNetTimer {
		t.Fatal("setNetworkKey armed network retest timer while core is suspended")
	}

	// 2. markSmartNetworkHandled cancels pending retest and updates last tested time.
	coreSuspended.Store(false)
	scheduleSmartNetworkTest()
	markSmartNetworkHandled()
	smartNetwork.mu.Lock()
	hasNetTimer = smartNetwork.timer != nil
	testedSet := !smartNetwork.tested.IsZero()
	smartNetwork.mu.Unlock()
	if hasNetTimer || !testedSet {
		t.Fatalf("after markSmartNetworkHandled: timer=%v testedSet=%v, want false/true", hasNetTimer, testedSet)
	}

	// 3. testSmartGroups uses probeGroupsConcurrently with markNetworkProbing & HealthCheckContext
	// and probes only URLTest groups (not Fallback groups).
	var sawProbing atomic.Bool
	var hcCalls, fallbackCalls atomic.Int32
	urlGroup := adapter.NewProxy(&mockAutoGroupAdapter{
		name:      "SmartAuto",
		groupType: constant.URLTest,
		healthCheckContextFunc: func(context.Context) (map[string]uint16, error) {
			hcCalls.Add(1)
			sawProbing.Store(isNetworkProbing("SmartAuto"))
			return map[string]uint16{"n1": 35}, nil
		},
	})
	fallbackGroup := adapter.NewProxy(&mockAutoGroupAdapter{
		name:      "FallbackGroup",
		groupType: constant.Fallback,
		healthCheckContextFunc: func(context.Context) (map[string]uint16, error) {
			fallbackCalls.Add(1)
			return map[string]uint16{"n2": 45}, nil
		},
	})
	tunnel.UpdateProxies(map[string]constant.Proxy{
		"SmartAuto":     urlGroup,
		"FallbackGroup": fallbackGroup,
	}, nil)

	testSmartGroups()
	if hcCalls.Load() != 1 || fallbackCalls.Load() != 0 || !sawProbing.Load() {
		t.Fatalf("testSmartGroups hcCalls=%d fallbackCalls=%d sawProbing=%v, want 1/0/true", hcCalls.Load(), fallbackCalls.Load(), sawProbing.Load())
	}
	if isNetworkProbing("SmartAuto") {
		t.Fatal("network probing marker leaked after testSmartGroups")
	}
}
