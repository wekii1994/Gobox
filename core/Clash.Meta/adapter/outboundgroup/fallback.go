package outboundgroup

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/metacubex/mihomo/common/callback"
	N "github.com/metacubex/mihomo/common/net"
	"github.com/metacubex/mihomo/common/utils"
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
)

type FallbackOption struct{}

type Fallback struct {
	*GroupBase
	disableUDP     bool
	testUrl        string
	selected       string
	selectedMu     sync.RWMutex
	expectedStatus string
}

func (f *Fallback) Now() string {
	proxy := f.findAliveProxy(false, true)
	return proxy.Name()
}

func (f *Fallback) peekNow() string {
	proxy := f.findAliveProxy(false, false)
	return proxy.Name()
}

func (f *Fallback) TestURL() string {
	return f.testUrl
}

// DialContext implements C.ProxyAdapter
func (f *Fallback) DialContext(ctx context.Context, metadata *C.Metadata) (C.Conn, error) {
	isLatencyProbe := C.IsLatencyTestContext(ctx)
	if !isLatencyProbe {
		f.markTrafficUsed(ctx)
	}
	proxy := f.findAliveProxy(true, true)
	c, err := proxy.DialContext(ctx, metadata)
	if err == nil {
		c.AppendToChains(f)
		if !isLatencyProbe && !N.NeedHandshake(c) {
			f.onDialSuccess()
		}
	} else if !isLatencyProbe {
		f.onDialFailed(proxy.Type(), metadata, err, f.healthCheck)
	}

	if N.NeedHandshake(c) {
		c = callback.NewFirstWriteCallBackConn(c, func(err error) {
			if isLatencyProbe {
				return
			}
			if err == nil {
				f.onDialSuccess()
			} else {
				f.onDialFailed(proxy.Type(), metadata, err, f.healthCheck)
			}
		})
	}

	return c, err
}

// ListenPacketContext implements C.ProxyAdapter
func (f *Fallback) ListenPacketContext(ctx context.Context, metadata *C.Metadata) (C.PacketConn, error) {
	if !C.IsLatencyTestContext(ctx) {
		f.markTrafficUsed(ctx)
	}
	proxy := f.findAliveProxy(true, true)
	pc, err := proxy.ListenPacketContext(ctx, metadata)
	if err == nil {
		pc.AppendToChains(f)
	}

	return pc, err
}

// SupportUDP implements C.ProxyAdapter
func (f *Fallback) SupportUDP() bool {
	if f.disableUDP {
		return false
	}

	proxy := f.findAliveProxy(false, true)
	return proxy.SupportUDP()
}

// IsL3Protocol implements C.ProxyAdapter
func (f *Fallback) IsL3Protocol(metadata *C.Metadata) bool {
	return f.findAliveProxy(false, true).IsL3Protocol(metadata)
}

// MarshalJSON implements C.ProxyAdapter
func (f *Fallback) MarshalJSON() ([]byte, error) {
	all := []string{}
	for _, proxy := range f.GetProxies(false) {
		all = append(all, proxy.Name())
	}
	nowName := f.Now()
	f.selectedMu.RLock()
	selected := f.selected
	f.selectedMu.RUnlock()
	return json.Marshal(map[string]any{
		"type":           f.Type().String(),
		"now":            nowName,
		"all":            all,
		"testUrl":        f.testUrl,
		"expectedStatus": f.expectedStatus,
		"fixed":          selected,
		"hidden":         f.Hidden(),
		"icon":           f.Icon(),
		"emptyFallback":  f.EmptyFallback().Name(),
	})
}

// Unwrap implements C.ProxyAdapter
func (f *Fallback) Unwrap(metadata *C.Metadata, touch bool) C.Proxy {
	proxy := f.findAliveProxy(touch, true)
	return proxy
}

func (f *Fallback) findAliveProxy(touch bool, clearDeadSelected bool) C.Proxy {
	proxies := f.GetProxies(touch)
	f.selectedMu.RLock()
	selected := f.selected
	f.selectedMu.RUnlock()
	for _, proxy := range proxies {
		if len(selected) == 0 {
			if proxy.AliveForTestUrl(f.testUrl) {
				return proxy
			}
		} else {
			if proxy.Name() == selected {
				if proxy.AliveForTestUrl(f.testUrl) {
					return proxy
				} else if clearDeadSelected {
					f.selectedMu.Lock()
					if f.selected == selected {
						f.selected = ""
					}
					f.selectedMu.Unlock()
				}
			}
		}
	}

	if selected != "" {
		if proxy := firstAliveProxy(proxies, f.testUrl); proxy != nil {
			return proxy
		}
	}

	return proxies[0]
}

func (f *Fallback) Set(name string) error {
	var p C.Proxy
	for _, proxy := range f.GetProxies(false) {
		if proxy.Name() == name {
			p = proxy
			break
		}
	}

	if p == nil {
		return errors.New("proxy not exist")
	}

	f.selectedMu.Lock()
	f.selected = name
	f.selectedMu.Unlock()
	if !p.AliveForTestUrl(f.testUrl) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond*time.Duration(5000))
		defer cancel()
		expectedStatus, _ := utils.NewUnsignedRanges[uint16](f.expectedStatus)
		_, _ = p.URLTest(ctx, f.testUrl, expectedStatus)
	}

	return nil
}

func (f *Fallback) ForceSet(name string) {
	f.selectedMu.Lock()
	f.selected = name
	f.selectedMu.Unlock()
}

func (f *Fallback) Providers() []P.ProxyProvider {
	return f.providers
}

func (f *Fallback) Proxies() []C.Proxy {
	return f.GetProxies(false)
}

func NewFallback(option GroupCommonOption, fallbackOption FallbackOption, emptyFallback C.Proxy, providers []P.ProxyProvider) (*Fallback, error) {
	return &Fallback{
		GroupBase: NewGroupBase(GroupBaseOption{
			Name:           option.Name,
			Type:           C.Fallback,
			Hidden:         option.Hidden,
			Icon:           option.Icon,
			Filter:         option.Filter,
			ExcludeFilter:  option.ExcludeFilter,
			ExcludeType:    option.ExcludeType,
			TestTimeout:    option.TestTimeout,
			MaxFailedTimes: option.MaxFailedTimes,
			EmptyFallback:  emptyFallback,
			Providers:      providers,
		}),
		disableUDP:     option.DisableUDP,
		testUrl:        option.URL,
		expectedStatus: option.ExpectedStatus,
	}, nil
}

func (f *Fallback) healthCheck() {
	timeout := time.Duration(f.GroupBase.testTimeout) * time.Millisecond
	roundTimeout := roundBudget(len(f.GetProxies(false)), timeout)
	ctx, cancel := context.WithTimeout(context.Background(), roundTimeout)
	defer cancel()
	_, _ = f.HealthCheckContext(ctx)
}

// HealthCheckContext refreshes all candidates, including currently unselected ones.
func (f *Fallback) HealthCheckContext(ctx context.Context) (map[string]uint16, error) {
	return f.GroupBase.runHealthCheckContext(ctx, f, f, f.testUrl, f.expectedStatus, nil, false)
}
