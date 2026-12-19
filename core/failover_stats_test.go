package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/common/utils"
	"github.com/metacubex/mihomo/constant"
	cp "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/tunnel"
)

func waitForFailoverSaveSync(t *testing.T, expectedDir string) {
	t.Helper()
	failoverMu.Lock()
	targetSeq := stateSeq
	failoverMu.Unlock()

	deadline := time.Now().Add(3 * time.Second)
	for {
		failoverMu.Lock()
		pending := hasPendingTask
		failoverMu.Unlock()

		statsWriteMu.Lock()
		committedSeq := lastCommittedSeq
		committedDir := lastCommittedDir
		statsWriteMu.Unlock()

		if !pending && committedDir == expectedDir && committedSeq >= targetSeq {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf(
				"timed out waiting for failover save sync (dir=%q, pending=%v, committedDir=%q, committedSeq=%d, wantSeq>=%d)",
				expectedDir,
				pending,
				committedDir,
				committedSeq,
				targetSeq,
			)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func mustGetFailoverStats(t *testing.T) FailoverStats {
	t.Helper()
	stats, err := handleGetFailoverStats()
	if err != nil {
		t.Fatalf("unexpected error getting failover stats: %v", err)
	}
	return *stats
}

func TestFailoverStatsRecordAndRollover(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "failover_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	oldTimeNow := timeNowFunc
	defer func() { timeNowFunc = oldTimeNow }()

	// Clean initial state
	if _, err := handleResetFailoverStats(); err != nil {
		t.Fatal(err)
	}

	// 1. Same node or invalid parameters should be ignored
	recordFailover("AutoGroup", "NodeA", "NodeA")
	recordFailover("", "NodeA", "NodeB")
	recordFailover("AutoGroup", "", "NodeB")
	recordFailover("AutoGroup", "NodeA", "")

	stats := mustGetFailoverStats(t)
	if stats.Total != 0 || stats.Today != 0 || len(stats.Records) != 0 {
		t.Fatalf("expected 0 stats for invalid/same-node failover, got total=%d today=%d", stats.Total, stats.Today)
	}

	// 2. Day 1: 3 failover events
	day1, _ := time.Parse("2006-01-02 15:04:05", "2026-11-04 10:00:00")
	timeNowFunc = func() time.Time { return day1 }

	recordFailover("AutoGroup", "NodeA", "NodeB")
	recordFailover("AutoGroup", "NodeB", "NodeC")
	recordFailover("FallbackGroup", "Node1", "Node2")

	stats = mustGetFailoverStats(t)
	if stats.Total != 3 {
		t.Fatalf("expected total=3 on day 1, got %d", stats.Total)
	}
	if stats.Today != 3 {
		t.Fatalf("expected today=3 on day 1, got %d", stats.Today)
	}
	if stats.Date != "2026-11-04" {
		t.Fatalf("expected date=2026-11-04, got %s", stats.Date)
	}
	if len(stats.Records) != 3 {
		t.Fatalf("expected 3 records, got %d", len(stats.Records))
	}
	// Newest first
	if stats.Records[0].GroupName != "FallbackGroup" || stats.Records[0].Before != "Node1" || stats.Records[0].After != "Node2" {
		t.Fatalf("expected newest record first, got %+v", stats.Records[0])
	}

	// 3. Day 2: date rollover
	day2, _ := time.Parse("2006-01-02 15:04:05", "2026-11-05 08:30:00")
	timeNowFunc = func() time.Time { return day2 }

	// First query on day 2 before any new event should reflect today=0, total=3
	stats = mustGetFailoverStats(t)
	if stats.Today != 0 {
		t.Fatalf("expected today=0 after day rollover query, got %d", stats.Today)
	}
	if stats.Total != 3 {
		t.Fatalf("expected total=3, got %d", stats.Total)
	}

	// Record 1 event on day 2
	recordFailover("AutoGroup", "NodeC", "NodeA")
	stats = mustGetFailoverStats(t)
	if stats.Today != 1 {
		t.Fatalf("expected today=1 on day 2, got %d", stats.Today)
	}
	if stats.Total != 4 {
		t.Fatalf("expected total=4 on day 2, got %d", stats.Total)
	}
	if stats.Date != "2026-11-05" {
		t.Fatalf("expected date=2026-11-05, got %s", stats.Date)
	}

	// 4. Persistence verification: wait for async save worker then verify failover_stats.json content
	waitForFailoverSaveSync(t, tempDir)
	filePath := filepath.Join(tempDir, failoverStatsFile)
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("failed to read persisted failover_stats.json: %v", err)
	}
	var loaded FailoverStats
	if err := json.Unmarshal(data, &loaded); err != nil {
		t.Fatalf("failed to unmarshal persisted failover_stats.json: %v", err)
	}
	if loaded.Total != 4 || loaded.Today != 1 || len(loaded.Records) != 4 {
		t.Fatalf("persisted data mismatch: %+v", loaded)
	}

	// 5. Test Cap at maxFailoverRecords (50)
	for i := 0; i < 60; i++ {
		recordFailover("StressGroup", fmt.Sprintf("N%d", i), fmt.Sprintf("N%d", i+1))
	}
	stats = mustGetFailoverStats(t)
	if len(stats.Records) != maxFailoverRecords {
		t.Fatalf("expected capped records at %d, got %d", maxFailoverRecords, len(stats.Records))
	}
	if stats.Total != 64 {
		t.Fatalf("expected total=64, got %d", stats.Total)
	}

	// 6. Reset
	if _, err := handleResetFailoverStats(); err != nil {
		t.Fatal(err)
	}
	stats = mustGetFailoverStats(t)
	if stats.Total != 0 || stats.Today != 0 || len(stats.Records) != 0 {
		t.Fatalf("expected reset stats to be all 0, got %+v", stats)
	}
}

func TestFailoverStatsIPCMethodCalls(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "failover_ipc_test_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	if _, err := handleResetFailoverStats(); err != nil {
		t.Fatal(err)
	}
	recordFailover("Group1", "A", "B")

	stats, err := handleGetFailoverStats()
	if err != nil {
		t.Fatalf("expected handleGetFailoverStats to succeed, got error: %v", err)
	}
	if stats == nil || stats.Total != 1 || stats.Today != 1 {
		t.Fatalf("unexpected data from handleGetFailoverStats: %+v", stats)
	}

	statsReset, err := handleResetFailoverStats()
	if err != nil {
		t.Fatalf("expected handleResetFailoverStats to succeed, got error: %v", err)
	}
	if statsReset == nil || statsReset.Total != 0 || statsReset.Today != 0 {
		t.Fatalf("expected reset to return zeroed FailoverStats snapshot, got: %+v", statsReset)
	}

	statsAfter, err := handleGetFailoverStats()
	if err != nil {
		t.Fatalf("expected second handleGetFailoverStats to succeed, got: %v", err)
	}
	if statsAfter == nil || statsAfter.Total != 0 || statsAfter.Today != 0 {
		t.Fatalf("expected 0 stats after reset, got: %+v", statsAfter)
	}
}
func TestFailoverStatsHomeDirReloadOnLateInit(t *testing.T) {
	// Point 8: Verify that early query before HomeDir is set does NOT lock wrong state
	dir1, err := os.MkdirTemp("", "failover_dir1_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir1)

	dir2, err := os.MkdirTemp("", "failover_dir2_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir2)

	oldHome := constant.Path.HomeDir()
	defer constant.SetHomeDir(oldHome)

	// Step 1: In dir2, write a pre-existing stats file with Total=42
	existingStats := FailoverStats{
		Total:   42,
		Today:   5,
		Date:    todayDateString(),
		Records: []FailoverRecord{{Time: timeNowFunc().UnixMilli(), GroupName: "G", Before: "A", After: "B"}},
	}
	data, _ := json.Marshal(existingStats)
	_ = os.WriteFile(filepath.Join(dir2, failoverStatsFile), data, 0o644)

	// Step 2: Simulate early query in dir1 (or empty home)
	constant.SetHomeDir(dir1)
	earlyStats := mustGetFailoverStats(t)
	if earlyStats.Total != 0 {
		t.Fatalf("expected early query in empty dir to return 0, got %d", earlyStats.Total)
	}

	// Step 3: Now app initializes real home dir (dir2)
	constant.SetHomeDir(dir2)

	// Step 4: Next query must load real stats from dir2!
	loaded := mustGetFailoverStats(t)
	if loaded.Total != 42 {
		t.Fatalf("expected reload from new HomeDir to find Total=42, got %d", loaded.Total)
	}

	// Step 5: Recording an event should advance to 43 and not overwrite with 1!
	recordFailover("G", "B", "C")
	afterEvent := mustGetFailoverStats(t)
	if afterEvent.Total != 43 {
		t.Fatalf("expected total to advance to 43, got %d", afterEvent.Total)
	}
}

type mockProxyWithAlive struct {
	constant.Proxy
	name  string
	alive bool
}

func (m *mockProxyWithAlive) Name() string                    { return m.name }
func (m *mockProxyWithAlive) AliveForTestUrl(url string) bool { return m.alive }

type mockGroupWithProxies struct {
	constant.ProxyAdapter
	name    string
	proxies []constant.Proxy
}

func (m *mockGroupWithProxies) Name() string                           { return m.name }
func (m *mockGroupWithProxies) GetProxies(touch bool) []constant.Proxy { return m.proxies }
func (m *mockGroupWithProxies) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{
		"name": m.name,
	})
}

func TestNetworkProbingHealthyReselectionSuppressed(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "probe_suppress_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)
	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	_, _ = handleResetFailoverStats()

	nodeA := &mockProxyWithAlive{name: "NodeA", alive: true}
	nodeB := &mockProxyWithAlive{name: "NodeB", alive: true}
	group := &mockGroupWithProxies{name: "TestGroup", proxies: []constant.Proxy{nodeA, nodeB}}

	tunnel.UpdateProxies(map[string]constant.Proxy{
		"TestGroup": adapter.NewProxy(group),
	}, nil)
	t.Cleanup(func() { tunnel.UpdateProxies(nil, nil) })

	// Case 1: Passive failover (not in network probing) -> MUST record!
	outboundgroup.OnGroupNowChanged(group, "TestGroup", "NodeA", "NodeB")
	stats := mustGetFailoverStats(t)
	if stats.Total != 1 {
		t.Fatalf("expected passive failover to be recorded (Total=1), got %d", stats.Total)
	}

	// Case 2: During network probe, both NodeA and NodeB are healthy -> MUST BE SUPPRESSED!
	done := markNetworkProbing("TestGroup")
	outboundgroup.OnGroupNowChanged(group, "TestGroup", "NodeB", "NodeA")
	done()

	stats = mustGetFailoverStats(t)
	if stats.Total != 1 {
		t.Fatalf("expected healthy node latency reselection during network probe to be suppressed (Total=1), got %d", stats.Total)
	}

	// Case 3: During network probe, but NodeA is dead (alive=false) -> MUST record!
	nodeA.alive = false
	done = markNetworkProbing("TestGroup")
	outboundgroup.OnGroupNowChanged(group, "TestGroup", "NodeA", "NodeB")
	done()

	stats = mustGetFailoverStats(t)
	if stats.Total != 2 {
		t.Fatalf("expected dead node switch during network probe to be recorded (Total=2), got %d", stats.Total)
	}

	// Case 4: Routine healthy reselection via OnGroupSelectionChanged -> must NOT increment Total!
	groupNowsLock.Lock()
	groupsChangedSent = false
	groupNowsLock.Unlock()

	outboundgroup.OnGroupSelectionChanged("TestGroup", "NodeB", "NodeA")

	groupNowsLock.Lock()
	sent := groupsChangedSent
	groupNowsLock.Unlock()
	if !sent {
		t.Fatalf("expected OnGroupSelectionChanged to mark groupsChangedSent=true")
	}
	stats = mustGetFailoverStats(t)
	if stats.Total != 2 {
		t.Fatalf("expected OnGroupSelectionChanged not to increment Total (want 2), got %d", stats.Total)
	}
}

func TestFailoverStatsResetWinsOverStaleSave(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "stale_save_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)
	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	// Step 1: Record 1 event
	recordFailover("G", "A", "B")

	// Step 2: Prepare a stale save task with seq=1 (simulating worker holding old snapshot)
	staleTask := pendingSaveTask{
		homeDir: tempDir,
		seq:     1,
		stats:   FailoverStats{Total: 1, Today: 1, Date: todayDateString()},
	}

	// Step 3: Now reset is called (advances seq and commits 0 to disk)
	if _, err := handleResetFailoverStats(); err != nil {
		t.Fatal(err)
	}

	// Step 4: Now the delayed worker commits its stale task
	commitSaveTask(staleTask)

	// Step 5: Verify disk file remains 0 and was NOT overwritten by stale task!
	data, err := os.ReadFile(filepath.Join(tempDir, failoverStatsFile))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk FailoverStats
	_ = json.Unmarshal(data, &onDisk)
	if onDisk.Total != 0 {
		t.Fatalf("stale save task overwrote reset on disk! expected Total=0, got %d", onDisk.Total)
	}
}

type mockProxyWithURLAlive struct {
	constant.Proxy
	name         string
	aliveByURL   map[string]bool
	defaultAlive bool
}

func (m *mockProxyWithURLAlive) Name() string { return m.name }
func (m *mockProxyWithURLAlive) AliveForTestUrl(url string) bool {
	if val, ok := m.aliveByURL[url]; ok {
		return val
	}
	return m.defaultAlive
}

type mockGroupWithCustomURL struct {
	constant.ProxyAdapter
	name    string
	testURL string
	proxies []constant.Proxy
}

func (m *mockGroupWithCustomURL) Name() string                           { return m.name }
func (m *mockGroupWithCustomURL) GetProxies(touch bool) []constant.Proxy { return m.proxies }
func (m *mockGroupWithCustomURL) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{
		"name":    m.name,
		"testUrl": m.testURL,
	})
}

func TestFailoverStatsURLSpecificAliveCheck(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "url_check_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)
	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	_, _ = handleResetFailoverStats()

	customGroupURL := "https://group-custom.com/generate_204"

	// NodeA: alive on default URL (""), but DEAD on group custom URL!
	nodeA := &mockProxyWithURLAlive{
		name:         "NodeA",
		defaultAlive: true,
		aliveByURL: map[string]bool{
			customGroupURL: false,
		},
	}
	nodeB := &mockProxyWithURLAlive{
		name:         "NodeB",
		defaultAlive: true,
		aliveByURL: map[string]bool{
			customGroupURL: true,
		},
	}
	group := &mockGroupWithCustomURL{
		name:    "CustomGroup",
		testURL: customGroupURL,
		proxies: []constant.Proxy{nodeA, nodeB},
	}

	tunnel.UpdateProxies(map[string]constant.Proxy{
		"CustomGroup": adapter.NewProxy(group),
	}, nil)
	t.Cleanup(func() { tunnel.UpdateProxies(nil, nil) })

	// Even during network probe: since NodeA is dead on customGroupURL, it MUST be counted as failover!
	done := markNetworkProbing("CustomGroup")
	outboundgroup.OnGroupNowChanged(group, "CustomGroup", "NodeA", "NodeB")
	done()

	stats := mustGetFailoverStats(t)
	if stats.Total != 1 {
		t.Fatalf("expected dead node on group-url to be recorded as failover (Total=1), got %d", stats.Total)
	}
}

func TestFailoverStatsDirectorySwitchDoesNotPolluteEmptyDir(t *testing.T) {
	dir1, err := os.MkdirTemp("", "pollute_dir1_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir1)

	dir2, err := os.MkdirTemp("", "pollute_dir2_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir2)

	oldHome := constant.Path.HomeDir()
	defer constant.SetHomeDir(oldHome)

	// Step 1: Record 1 failover in dir1
	constant.SetHomeDir(dir1)
	recordFailover("G", "A", "B")
	stats1 := mustGetFailoverStats(t)
	if stats1.Total != 1 {
		t.Fatalf("expected Total=1 in dir1, got %d", stats1.Total)
	}

	// Step 2: Switch HomeDir to fresh empty dir2 (no file exists)
	constant.SetHomeDir(dir2)

	// Step 3: Querying dir2 must return 0, NOT dir1's 1!
	stats2 := mustGetFailoverStats(t)
	if stats2.Total != 0 {
		t.Fatalf("switching to empty dir2 must return Total=0, got %d", stats2.Total)
	}
}

func TestFailoverStatsAtomicRenamePreservesOldFileOnFailure(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "atomic_rename_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	filePath := filepath.Join(tempDir, failoverStatsFile)

	// Step 1: Write an existing valid file with Total=100
	initialStats := FailoverStats{Total: 100, Today: 10, Date: todayDateString()}
	if err := writeFailoverStatsAtomic(filePath, initialStats); err != nil {
		t.Fatalf("initial write failed: %v", err)
	}

	// Step 2: Lock the target file by opening it without sharing
	lockHandle, err := os.OpenFile(filePath, os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	// Step 3: Try to write new stats while locked -> must fail
	newStats := FailoverStats{Total: 999, Today: 99, Date: todayDateString()}
	err = writeFailoverStatsAtomic(filePath, newStats)
	// On Windows, rename over locked file fails; on Unix it might succeed, so only assert preservation
	lockHandle.Close()

	// Step 4: Regardless of whether err occurred or not, the old file must NEVER have been destroyed!
	data, readErr := os.ReadFile(filePath)
	if readErr != nil {
		t.Fatalf("file was deleted or became missing! %v", readErr)
	}
	var current FailoverStats
	if err := json.Unmarshal(data, &current); err != nil {
		t.Fatalf("file content corrupted: %v", err)
	}
	if err != nil && current.Total != 100 {
		t.Fatalf("failed rename corrupted or wiped previous file! got Total=%d", current.Total)
	}

	// Step 5: Verify no temporary .tmp files leaked in directory
	entries, _ := os.ReadDir(tempDir)
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".tmp" {
			t.Fatalf("leaked temporary file: %s", entry.Name())
		}
	}
}

func TestFailoverStatsCoalescingPreservesLatestSnapshot(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "coalesce_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)
	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	_, _ = handleResetFailoverStats()

	// Simulate disk congestion by holding statsWriteMu
	statsWriteMu.Lock()

	// Record 25 events in rapid succession while disk worker is blocked
	for i := 0; i < 25; i++ {
		recordFailover("CoalesceGroup", fmt.Sprintf("Node%d", i), fmt.Sprintf("Node%d", i+1))
	}

	// Unblock disk worker
	statsWriteMu.Unlock()

	// Wait for worker to drain latest snapshot
	waitForFailoverSaveSync(t, tempDir)

	// Memory must be 25
	stats := mustGetFailoverStats(t)
	if stats.Total != 25 {
		t.Fatalf("expected memory Total=25, got %d", stats.Total)
	}

	// Disk must ALSO be 25 (not stuck at older snapshot)!
	data, err := os.ReadFile(filepath.Join(tempDir, failoverStatsFile))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk FailoverStats
	_ = json.Unmarshal(data, &onDisk)
	if onDisk.Total != 25 {
		t.Fatalf("persisted snapshot was lost during congestion! expected Total=25 on disk, got %d", onDisk.Total)
	}
}

func TestFailoverStatsPostResetNewEventNotOverwrittenByReset(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "post_reset_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)
	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	// 1. Initial state: 1 failover
	recordFailover("G", "A", "B")
	waitForFailoverSaveSync(t, tempDir)

	// 2. Prepare an older reset task at seq=2 (Total=0)
	staleResetTask := pendingSaveTask{
		homeDir: tempDir,
		seq:     2,
		stats:   FailoverStats{Total: 0, Today: 0, Date: todayDateString()},
	}

	// 3. Meanwhile, a new post-reset event arrives and commits with seq=3 (Total=1)
	statsWriteMu.Lock()
	lastCommittedSeq = 3
	lastCommittedDir = tempDir
	postResetStats := FailoverStats{Total: 1, Today: 1, Date: todayDateString()}
	_ = writeFailoverStatsAtomic(filepath.Join(tempDir, failoverStatsFile), postResetStats)
	statsWriteMu.Unlock()

	// 4. Now the delayed reset tries to commit its older seq=2 task
	err = commitSaveTask(staleResetTask)
	if err != nil {
		t.Fatal(err)
	}

	// 5. Verify disk still has Total=1 (seq=3 was NOT overwritten by older seq=2 reset)
	data, err := os.ReadFile(filepath.Join(tempDir, failoverStatsFile))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk FailoverStats
	_ = json.Unmarshal(data, &onDisk)
	if onDisk.Total != 1 {
		t.Fatalf("older reset task rolled back disk to Total=0! expected Total=1, got %d", onDisk.Total)
	}
}

func TestFailoverStatsUnreadableHomeDoesNotWipePreviousHome(t *testing.T) {
	dir1, err := os.MkdirTemp("", "valid_home_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir1)

	dir2, err := os.MkdirTemp("", "unreadable_home_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir2)

	oldHome := constant.Path.HomeDir()
	defer constant.SetHomeDir(oldHome)

	// 1. In dir1: record a failover event, verify Total=42
	constant.SetHomeDir(dir1)
	initStats := FailoverStats{Total: 42, Today: 5, Date: todayDateString()}
	data, _ := json.Marshal(initStats)
	_ = os.WriteFile(filepath.Join(dir1, failoverStatsFile), data, 0o644)

	stats := mustGetFailoverStats(t)
	if stats.Total != 42 {
		t.Fatalf("expected Total=42 in dir1, got %d", stats.Total)
	}

	// 2. In dir2: create a directory with the same name as failover_stats.json so os.ReadFile fails
	badPath := filepath.Join(dir2, failoverStatsFile)
	if err := os.Mkdir(badPath, 0o755); err != nil {
		t.Fatal(err)
	}

	// 3. Switch to dir2
	constant.SetHomeDir(dir2)

	// 4. Calling get or reset must return an error!
	if _, err := handleGetFailoverStats(); err == nil {
		t.Fatalf("expected handleGetFailoverStats on unreadable home to fail with error")
	}
	if _, err := handleResetFailoverStats(); err == nil {
		t.Fatalf("expected handleResetFailoverStats on unreadable home to fail with error")
	}

	// 5. Verify dir1's file was NEVER wiped or touched!
	data1, err := os.ReadFile(filepath.Join(dir1, failoverStatsFile))
	if err != nil {
		t.Fatalf("dir1 stats file missing! %v", err)
	}
	var loaded1 FailoverStats
	_ = json.Unmarshal(data1, &loaded1)
	if loaded1.Total != 42 {
		t.Fatalf("previous home was wiped or corrupted! expected Total=42, got %d", loaded1.Total)
	}

	// 6. Switch back to dir1: must properly reload dir1 and restore Total=42!
	constant.SetHomeDir(dir1)
	statsBack := mustGetFailoverStats(t)
	if statsBack.Total != 42 {
		t.Fatalf("expected returning to dir1 to reload Total=42, got %d", statsBack.Total)
	}

	// 7. Record a new event in dir1: must advance to 43 (NOT 1!)
	recordFailover("G", "B", "C")
	waitForFailoverSaveSync(t, dir1)

	statsAfter := mustGetFailoverStats(t)
	if statsAfter.Total != 43 {
		t.Fatalf("expected Total=43 after recording event in dir1, got %d", statsAfter.Total)
	}

	dataAfter, err := os.ReadFile(filepath.Join(dir1, failoverStatsFile))
	if err != nil {
		t.Fatal(err)
	}
	var onDiskAfter FailoverStats
	_ = json.Unmarshal(dataAfter, &onDiskAfter)
	if onDiskAfter.Total != 43 {
		t.Fatalf("disk in dir1 corrupted after returning from unreadable home! expected Total=43 on disk, got %d", onDiskAfter.Total)
	}
}

func TestFailoverStatsEmptyHomeReturnsError(t *testing.T) {
	oldHome := constant.Path.HomeDir()
	defer constant.SetHomeDir(oldHome)

	constant.SetHomeDir("")
	if _, err := handleGetFailoverStats(); err == nil {
		t.Fatalf("expected handleGetFailoverStats to return error when HomeDir is empty")
	}
	if _, err := handleResetFailoverStats(); err == nil {
		t.Fatalf("expected handleResetFailoverStats to return error when HomeDir is empty")
	}
}

func TestFailoverStatsCorruptFileBackupAndFieldSanitization(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "corrupt_sanitize_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)

	oldHome := constant.Path.HomeDir()
	defer constant.SetHomeDir(oldHome)

	// 1. Corrupted JSON is backed up to .corrupt and resets cleanly to zero state
	subDirCorrupt := filepath.Join(tempDir, "corrupt_case")
	if err := os.MkdirAll(subDirCorrupt, 0o755); err != nil {
		t.Fatal(err)
	}
	statsPath := filepath.Join(subDirCorrupt, failoverStatsFile)
	corruptRaw := []byte("{invalid json!!!")
	if err := os.WriteFile(statsPath, corruptRaw, 0o644); err != nil {
		t.Fatal(err)
	}
	constant.SetHomeDir(subDirCorrupt)
	stats := mustGetFailoverStats(t)
	if stats.Total != 0 || stats.Today != 0 || len(stats.Records) != 0 {
		t.Fatalf("expected clean zero state after corrupt JSON, got %+v", stats)
	}
	backupData, err := os.ReadFile(statsPath + ".corrupt")
	if err != nil {
		t.Fatalf("expected .corrupt backup file to exist, got err: %v", err)
	}
	if string(backupData) != string(corruptRaw) {
		t.Fatalf("corrupt backup mismatch: got %q, want %q", string(backupData), string(corruptRaw))
	}

	// 2. Negative counts, bad date, negative timestamps, invalid records, and >50 records are sanitized
	subDirSanitize := filepath.Join(tempDir, "sanitize_case")
	if err := os.MkdirAll(subDirSanitize, 0o755); err != nil {
		t.Fatal(err)
	}
	oversized := make([]FailoverRecord, 0, maxFailoverRecords+15)
	// Invalid records should be filtered out
	oversized = append(oversized,
		FailoverRecord{Time: 100, GroupName: "", Before: "A", After: "B"},
		FailoverRecord{Time: 101, GroupName: "G", Before: "A", After: "A"},
	)
	for i := 0; i < maxFailoverRecords+10; i++ {
		ts := int64(1000 + i)
		if i == 0 {
			ts = -999
		}
		oversized = append(oversized, FailoverRecord{
			Time:      ts,
			GroupName: "Auto",
			Before:    "NodeA",
			After:     "NodeB",
		})
	}
	dirtyStats := FailoverStats{
		Total:   -10,
		Today:   -5,
		Date:    "invalid-date",
		Records: oversized,
	}
	dirtyData, _ := json.Marshal(dirtyStats)
	if err := os.WriteFile(filepath.Join(subDirSanitize, failoverStatsFile), dirtyData, 0o644); err != nil {
		t.Fatal(err)
	}

	constant.SetHomeDir(subDirSanitize)
	sanitized := mustGetFailoverStats(t)
	if sanitized.Total != 0 || sanitized.Today != 0 {
		t.Fatalf("expected negative Total/Today clamped to 0, got Total=%d Today=%d", sanitized.Total, sanitized.Today)
	}
	if sanitized.Date != todayDateString() {
		t.Fatalf("expected invalid Date reset to today (%s), got %q", todayDateString(), sanitized.Date)
	}
	if len(sanitized.Records) != maxFailoverRecords {
		t.Fatalf("expected Records truncated to %d, got %d", maxFailoverRecords, len(sanitized.Records))
	}
	if sanitized.Records[0].Time != 0 {
		t.Fatalf("expected negative record timestamp clamped to 0, got %d", sanitized.Records[0].Time)
	}

	// 3. Today > Total is clamped down to Total when date matches today
	subDirTodayCap := filepath.Join(tempDir, "today_cap_case")
	if err := os.MkdirAll(subDirTodayCap, 0o755); err != nil {
		t.Fatal(err)
	}
	cappedStats := FailoverStats{
		Total:   3,
		Today:   9,
		Date:    todayDateString(),
		Records: nil,
	}
	cappedData, _ := json.Marshal(cappedStats)
	if err := os.WriteFile(filepath.Join(subDirTodayCap, failoverStatsFile), cappedData, 0o644); err != nil {
		t.Fatal(err)
	}
	constant.SetHomeDir(subDirTodayCap)
	capped := mustGetFailoverStats(t)
	if capped.Total != 3 || capped.Today != 3 {
		t.Fatalf("expected Today capped to Total (3), got Total=%d Today=%d", capped.Total, capped.Today)
	}
	if capped.Records == nil {
		t.Fatalf("expected non-nil empty Records slice")
	}
}

type mockTrafficTimeGroup struct {
	constant.ProxyAdapter
	last time.Time
}

func (m *mockTrafficTimeGroup) LastTrafficAt() time.Time { return m.last }

type mockFailoverTestAdapter struct {
	*outbound.Base
	alive       atomic.Bool
	failURLTest atomic.Bool
}

func (m *mockFailoverTestAdapter) DialContext(ctx context.Context, metadata *constant.Metadata) (constant.Conn, error) {
	return nil, errors.New("mock dial error")
}

func (m *mockFailoverTestAdapter) ListenPacketContext(ctx context.Context, metadata *constant.Metadata) (constant.PacketConn, error) {
	return nil, errors.New("mock udp error")
}

type mockFailoverProxy struct {
	constant.Proxy
	adapter *mockFailoverTestAdapter
}

func (p *mockFailoverProxy) Name() string               { return p.adapter.Name() }
func (p *mockFailoverProxy) Type() constant.AdapterType { return p.adapter.Type() }
func (p *mockFailoverProxy) DialContext(ctx context.Context, metadata *constant.Metadata) (constant.Conn, error) {
	return p.adapter.DialContext(ctx, metadata)
}
func (p *mockFailoverProxy) ListenPacketContext(ctx context.Context, metadata *constant.Metadata) (constant.PacketConn, error) {
	return p.adapter.ListenPacketContext(ctx, metadata)
}
func (p *mockFailoverProxy) AliveForTestUrl(string) bool { return p.adapter.alive.Load() }
func (p *mockFailoverProxy) LastDelayForTestUrl(string) uint16 {
	if !p.adapter.alive.Load() {
		return math.MaxUint16
	}
	return 50
}
func (p *mockFailoverProxy) URLTest(ctx context.Context, url string, expected utils.IntRanges[uint16]) (uint16, error) {
	if p.adapter.failURLTest.Load() {
		p.adapter.alive.Store(false)
		return 0, errors.New("probe failed")
	}
	p.adapter.alive.Store(true)
	return 50, nil
}

type mockFailoverProvider struct {
	cp.ProxyProvider
	proxies []constant.Proxy
}

func (p *mockFailoverProvider) Proxies() []constant.Proxy                          { return p.proxies }
func (p *mockFailoverProvider) Touch()                                             {}
func (p *mockFailoverProvider) Version() uint32                                    { return 1 }
func (p *mockFailoverProvider) HealthCheck()                                       {}
func (p *mockFailoverProvider) HealthCheckExpectedStatus() utils.IntRanges[uint16] { return nil }
func (p *mockFailoverProvider) HealthCheckTimeout() time.Duration                  { return 5 * time.Second }

func TestFailoverStatsIgnoresIdleGroupsAndRecordsTrafficActiveGroup(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "idle_vs_active_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)
	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	if _, err := handleResetFailoverStats(); err != nil {
		t.Fatal(err)
	}

	makeNode := func(name string, fail bool) *mockFailoverProxy {
		base := outbound.NewBase(outbound.BaseOption{Name: name, Type: constant.Vmess})
		inner := &mockFailoverTestAdapter{Base: base}
		inner.alive.Store(!fail)
		inner.failURLTest.Store(fail)
		return &mockFailoverProxy{Proxy: adapter.NewProxy(inner), adapter: inner}
	}

	// 1. Idle unused URLTest ("TW-Auto"): switching from tw1 -> tw2 via HealthCheckContext
	//    or after synthetic latency probe MUST NOT record failover.
	tw1 := makeNode("TW-1", false)
	tw2 := makeNode("TW-2", false)
	twAuto, err := outboundgroup.NewURLTest(
		outboundgroup.GroupCommonOption{Name: "TW-Auto", URL: "http://example.test", TestTimeout: 300},
		outboundgroup.URLTestOption{Tolerance: 50},
		tw1,
		[]cp.ProxyProvider{&mockFailoverProvider{proxies: []constant.Proxy{tw1, tw2}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	// Seed initial pick to TW-1 while both healthy
	_, _ = twAuto.HealthCheckContext(context.Background())
	// Mark TW-1 to fail next probe -> HealthCheckContext switches to TW-2
	tw1.adapter.failURLTest.Store(true)
	_, _ = twAuto.HealthCheckContext(context.Background())
	if got := twAuto.Now(); got != "TW-2" {
		t.Fatalf("expected idle TW-Auto to switch to TW-2, got %q", got)
	}

	// Also invoke synthetic latency-test dial on idle group
	_, _ = twAuto.DialContext(constant.WithLatencyTestContext(context.Background()), &constant.Metadata{Host: "example.test"})

	stats := mustGetFailoverStats(t)
	if stats.Total != 0 {
		t.Fatalf("expected idle TW-Auto failover to be ignored (Total=0), got %d (%+v)", stats.Total, stats.Records)
	}

	// 2. Idle Fallback ("HK-Auto"): HealthCheckContext failover when unused MUST NOT record failover.
	hk1 := makeNode("HK-1", false)
	hk2 := makeNode("HK-2", false)
	hkFallback, err := outboundgroup.NewFallback(
		outboundgroup.GroupCommonOption{Name: "HK-Auto", URL: "http://example.test", TestTimeout: 300},
		outboundgroup.FallbackOption{},
		hk1,
		[]cp.ProxyProvider{&mockFailoverProvider{proxies: []constant.Proxy{hk1, hk2}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = hkFallback.HealthCheckContext(context.Background()) // seed HK-1
	hk1.adapter.failURLTest.Store(true)
	_, _ = hkFallback.HealthCheckContext(context.Background())
	if got := hkFallback.Now(); got != "HK-2" {
		t.Fatalf("expected idle HK-Auto fallback to switch to HK-2, got %q", got)
	}

	stats = mustGetFailoverStats(t)
	if stats.Total != 0 {
		t.Fatalf("expected idle HK-Auto fallback to be ignored (Total=0), got %d", stats.Total)
	}

	// 3. Active URLTest ("JP-Auto"): once real traffic dials through shared Selectors,
	//    deselecting one selector preserves the other active entry; deselecting all
	//    selectors ignores subsequent idle checks.
	jp1 := makeNode("JP-1", false)
	jp2 := makeNode("JP-2", false)
	jpAuto, err := outboundgroup.NewURLTest(
		outboundgroup.GroupCommonOption{Name: "JP-Auto", URL: "http://example.test", TestTimeout: 300},
		outboundgroup.URLTestOption{Tolerance: 50},
		jp1,
		[]cp.ProxyProvider{&mockFailoverProvider{proxies: []constant.Proxy{jp1, jp2}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	otherNode := makeNode("Other", false)
	jpProxy := adapter.NewProxy(jpAuto)
	selA, err := outboundgroup.NewSelector(
		outboundgroup.GroupCommonOption{Name: "Proxy"},
		outboundgroup.SelectorOption{DefaultSelected: "JP-Auto"},
		otherNode,
		[]cp.ProxyProvider{&mockFailoverProvider{proxies: []constant.Proxy{jpProxy, otherNode}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	selB, err := outboundgroup.NewSelector(
		outboundgroup.GroupCommonOption{Name: "Streaming"},
		outboundgroup.SelectorOption{DefaultSelected: "JP-Auto"},
		otherNode,
		[]cp.ProxyProvider{&mockFailoverProvider{proxies: []constant.Proxy{jpProxy, otherNode}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = jpAuto.HealthCheckContext(context.Background()) // picks JP-1
	_, _ = selA.DialContext(context.Background(), &constant.Metadata{Host: "a.example.com"})
	_, _ = selB.DialContext(context.Background(), &constant.Metadata{Host: "b.example.com"})

	// Deselecting selB leaves selA still active on JP-Auto, so failover records.
	if err := selB.Set("Other"); err != nil {
		t.Fatal(err)
	}
	jp1.adapter.failURLTest.Store(true)
	_, _ = jpAuto.HealthCheckContext(context.Background()) // fails over JP-1 -> JP-2

	stats = mustGetFailoverStats(t)
	if stats.Total != 1 || len(stats.Records) != 1 || stats.Records[0].GroupName != "JP-Auto" {
		t.Fatalf("expected active JP-Auto failover recorded while selA active (Total=1), got Total=%d Records=%+v", stats.Total, stats.Records)
	}

	// 4. Deselecting selA as well clears remaining activity so later idle check is ignored.
	if err := selA.Set("Other"); err != nil {
		t.Fatal(err)
	}
	jp2.adapter.failURLTest.Store(true)
	jp1.adapter.failURLTest.Store(false)
	_, _ = jpAuto.HealthCheckContext(context.Background())

	stats = mustGetFailoverStats(t)
	if stats.Total != 1 {
		t.Fatalf("expected deselected JP-Auto switch to be ignored (Total=1), got %d", stats.Total)
	}

	// 5. Window expiration check on isTrafficActiveGroup.
	now := time.Now()
	if !isTrafficActiveGroup(&mockTrafficTimeGroup{last: now.Add(-time.Minute)}, now) {
		t.Fatalf("expected 1m-old traffic to remain active")
	}
	if isTrafficActiveGroup(&mockTrafficTimeGroup{last: now.Add(-activeFailoverTrafficWindow - time.Second)}, now) {
		t.Fatalf("expected expired traffic (>5m) to be treated as idle")
	}
}

func TestResetFailoverStatsRollbackOnCommitFailure(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "reset_rollback_*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tempDir)
	oldHome := constant.Path.HomeDir()
	constant.SetHomeDir(tempDir)
	defer constant.SetHomeDir(oldHome)

	if _, err := handleResetFailoverStats(); err != nil {
		t.Fatal(err)
	}
	recordFailover("G1", "A", "B")
	waitForFailoverSaveSync(t, tempDir)

	statsPath := filepath.Join(tempDir, failoverStatsFile)
	if err := os.Remove(statsPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(statsPath, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(statsPath, "blocker"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := handleResetFailoverStats(); err == nil {
		t.Fatal("expected handleResetFailoverStats to fail when stats path is a non-empty directory")
	}
	stats := mustGetFailoverStats(t)
	if stats.Total != 1 {
		t.Fatalf("expected in-memory stats rollback to preserve Total=1, got %d", stats.Total)
	}
}
