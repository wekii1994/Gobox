package outboundgroup

import (
	"context"
	"errors"

	"github.com/metacubex/mihomo/common/utils"
	C "github.com/metacubex/mihomo/constant"
)

// OnHealthCheckCompleted refreshes optional post-probe selection state (such as
// smart-pick snapshots) synchronously before evaluating the group's new active node.
var OnHealthCheckCompleted func(groupName string)

type nowProvider interface {
	Now() string
}

type nonMutatingNowProvider interface {
	peekNow() string
}

func currentNow(now nowProvider) string {
	if p, ok := now.(nonMutatingNowProvider); ok {
		return p.peekNow()
	}
	return now.Now()
}

func (gb *GroupBase) runHealthCheckContext(
	ctx context.Context,
	group C.ProxyAdapter,
	now nowProvider,
	testURL, expectedStatus string,
	resetPick func(),
	syncSmart bool,
) (map[string]uint16, error) {
	if !gb.probing.CompareAndSwap(false, true) {
		return nil, ErrHealthCheckInFlight
	}
	defer gb.probing.Store(false)

	before := currentNow(now)
	expected, err := utils.NewUnsignedRanges[uint16](expectedStatus)
	if err != nil {
		return nil, err
	}
	if resetPick != nil {
		resetPick()
	}
	result, err := gb.URLTest(ctx, testURL, expected)
	if resetPick != nil {
		resetPick()
	}

	// If the entire probe task was actively canceled (e.g. route epoch changed or reset network),
	// never apply stale switch results or update failure state.
	if errors.Is(ctx.Err(), context.Canceled) {
		return result, ctx.Err()
	}

	// If parent deadline expired before all candidates finished:
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		// If at least one candidate succeeded before deadline, we have verified alive proxy(ies).
		if len(result) > 0 {
			gb.UpdateConsecutiveFailures(false)
			if syncSmart && OnHealthCheckCompleted != nil {
				OnHealthCheckCompleted(gb.Name())
				if resetPick != nil {
					resetPick()
				}
			}
			after := now.Now()
			gb.notifyHealthCheckSelection(group, testURL, before, after, result)
		}
		// In both partial success and zero success, the probe was truncated by parent deadline.
		// Return result along with ctx.Err() (context.DeadlineExceeded) so callers can distinguish
		// truncated/incomplete checks from complete ones while still accessing verified alive results.
		return result, ctx.Err()
	}

	// Normal complete check (ctx.Err() == nil):
	allFailed := err != nil || len(result) == 0
	gb.UpdateConsecutiveFailures(allFailed)

	// If at least one candidate succeeded, evaluate valid switch
	if len(result) > 0 {
		if syncSmart && OnHealthCheckCompleted != nil {
			OnHealthCheckCompleted(gb.Name())
			if resetPick != nil {
				resetPick()
			}
		}
		after := now.Now()
		gb.notifyHealthCheckSelection(group, testURL, before, after, result)
	}

	return result, err
}

// notifyHealthCheckSelection distinguishes recovery/latency reselection from a
// failed node. Only the latter may close existing connections and count as a
// failover. The selected replacement must have succeeded in this probe round.
func (gb *GroupBase) notifyHealthCheckSelection(group C.ProxyAdapter, testURL, before, after string, result map[string]uint16) {
	if before == "" || after == "" || before == after {
		return
	}
	if _, verified := result[after]; !verified {
		return
	}
	for _, proxy := range gb.GetProxies(false) {
		if proxy.Name() == before && proxy.AliveForTestUrl(testURL) {
			if OnGroupSelectionChanged != nil {
				OnGroupSelectionChanged(gb.Name(), before, after)
			}
			return
		}
	}
	if OnGroupNowChanged != nil {
		OnGroupNowChanged(group, gb.Name(), before, after)
	}
}
