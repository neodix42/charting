package screener

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func overnightDubai(t *testing.T, day, hour, minute, second int) time.Time {
	t.Helper()
	zone, err := time.LoadLocation("Asia/Dubai")
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2024, 1, day, hour, minute, second, 0, zone)
}
func overnightClock(m *Manager, at time.Time) func(time.Time) {
	var nanos atomic.Int64
	nanos.Store(at.UnixNano())
	zone := at.Location()
	m.mu.Lock()
	m.overnightNow = func() time.Time { return time.Unix(0, nanos.Load()).In(zone) }
	m.mu.Unlock()
	return func(value time.Time) { nanos.Store(value.UnixNano()) }
}
func overnightStoredAsset(t *testing.T, m *Manager) string {
	t.Helper()
	id := "hyperliquid-" + publicAlertSymbol("perpetual", "BTC")
	if err := writeHyperliquidAsset(m.directory, Instrument{ID: id, NativeID: "BTC", Market: "perpetual", Name: "BTC"}); err != nil {
		t.Fatal(err)
	}
	writeDataFile(t, m, id+"-d1-2024-01-03-2024-01-05.csv", "timestamp,open,high,low,close,volume\n1704240000000,1,3,1,2,2\n1704326400000,2,4,2,3,3\n")
	return id
}

func TestOvernightWindowUsesLocalWallTimeAcrossDSTAndFinalUTCClosure(t *testing.T) {
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		at      time.Time
		elapsed time.Duration
	}{{time.Date(2024, 3, 10, 1, 0, 0, 0, zone), 3 * time.Hour}, {time.Date(2024, 11, 3, 1, 0, 0, 0, zone), 5 * time.Hour}} {
		_, start, end, grace := overnightWindow(tc.at)
		if start.Hour() != 0 || end.Hour() != 4 || end.Sub(start) != tc.elapsed || grace.Sub(end) != overnightClosingGrace {
			t.Fatal(start, end, grace)
		}
		if next := overnightNextNight(tc.at); next.Hour() != 0 || next.Day() != tc.at.AddDate(0, 0, 1).Day() {
			t.Fatal(next)
		}
	}
	at := overnightDubai(t, 15, 4, 0, 0)
	if at.UTC().Hour() != 0 {
		t.Fatal("test does not exercise UTC closure", at)
	}
	_, _, end, grace := overnightWindow(at)
	if !at.Equal(end) || !at.Add(overnightBoundaryDelay).Before(grace) {
		t.Fatal(end, grace)
	}
}

func TestOvernightPlanUsesOnlyPublishedDailyWeeklyFamiliesAndExactMarkets(t *testing.T) {
	m := hyperliquidDownloadManager(t)
	id := overnightStoredAsset(t, m)
	for _, name := range []string{"eurusd-d1-2024-01-01-2024-01-10.csv", "eurusd-w1-2024-01-01-2024-01-10.csv", "btcusd-h1-2024-01-01-2024-01-10.csv", ".xauusd-d1-2024-01-01-2024-01-10.csv"} {
		writeDataFile(t, m, name, "saved")
	}
	if err := os.Symlink(filepath.Join(m.directory, "eurusd-d1-2024-01-01-2024-01-10.csv"), filepath.Join(m.directory, "ethusd-d1-2024-01-01-2024-01-10.csv")); err != nil {
		t.Fatal(err)
	}
	requests, assets, order, err := planOvernightDownloads(m.directory, "2024-01-20", "ticks")
	if err != nil || !reflect.DeepEqual(order, []string{"dukascopy", "hyperliquid"}) || len(requests) != 2 {
		t.Fatal(requests, order, err)
	}
	for i, symbol := range []string{"eurusd", id} {
		r := requests[i]
		if !reflect.DeepEqual(r.Symbols, []string{symbol}) || r.Timeframe != "w1" || r.From != "2024-01-06" || r.To != "2024-01-20" || r.SyntheticSource != "ticks" {
			t.Fatal(r)
		}
	}
	if assets[id].NativeID != "BTC" || assets[id].Market != "perpetual" {
		t.Fatal(assets)
	}
	// A corrupt readable mapping is an explicit error, not an omitted asset.
	if err := os.WriteFile(filepath.Join(m.directory, "hyperliquid_broken-d1-2024-01-01-2024-01-10.csv"), []byte("saved"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := planOvernightDownloads(m.directory, "2024-01-20", "ticks"); err == nil {
		t.Fatal("silently omitted broken exact market mapping")
	}
}

func TestOvernightInitialAndFinalPassUseProductionDailyWeeklyPipelineAndDurableDedup(t *testing.T) {
	m, _, _ := weeklyTransportManager(t, false)
	adapter := installSequentialAdapter(m, false)
	id := overnightStoredAsset(t, m)
	original := weeklyDailyCSV(2, 7, true)
	writeDataFile(t, m, "eurusd-d1-2024-01-03-2024-01-08.csv", original)
	writeDataFile(t, m, "btcusd-h1-2024-01-01-2024-01-02.csv", "ignored")
	now := overnightDubai(t, 16, 1, 0, 0)
	setClock := overnightClock(m, now)
	viewBefore, _ := m.View()
	m.overnightTick(context.Background(), now)
	first := waitFinished(t, m)
	if first.Overnight == nil || first.Overnight.Status != "completed" || first.Overnight.Cutoff != "2024-01-15" || len(first.Jobs) != 4 || first.Overnight.Completed != 4 {
		t.Fatal(first)
	}
	if first.Jobs[0].Symbol != "eurusd" || first.Jobs[1].Timeframe != "w1" || first.Jobs[2].Symbol != id || first.Jobs[3].Timeframe != "w1" {
		t.Fatal(first.Jobs)
	}
	assertNoSourceOverlap(t, adapter)
	data, err := os.ReadFile(first.Jobs[0].OutputPath)
	if err != nil || !strings.Contains(string(data), "sma_2") || !strings.Contains(string(data), "1704240000000,12,13,11,12") {
		t.Fatal(string(data), err)
	}
	ids := batchIDs(first)
	m.overnightTick(context.Background(), now.Add(time.Minute))
	if !reflect.DeepEqual(ids, batchIDs(m.Info())) {
		t.Fatal("same-cutoff data downloaded twice")
	}
	final := overnightDubai(t, 16, 4, 0, 0)
	setClock(final)
	m.overnightTick(context.Background(), final)
	if !reflect.DeepEqual(ids, batchIDs(m.Info())) {
		t.Fatal("froze an unfinished just-closed UTC bar")
	}
	final = final.Add(overnightBoundaryDelay)
	setClock(final)
	m.overnightTick(context.Background(), final)
	last := waitFinished(t, m)
	if last.Overnight.Cutoff != "2024-01-16" || last.Overnight.Status != "completed" || reflect.DeepEqual(ids, batchIDs(last)) {
		t.Fatal(last)
	}
	if after, _ := m.View(); !reflect.DeepEqual(after, viewBefore) {
		t.Fatal("scheduler changed manual Downloader choices", after)
	}
	m.Close()
	reopened := newManager(m.profile, func() (workerRuntime, error) { return m.runtime, nil })
	defer reopened.Close()
	overnightClock(reopened, final.Add(time.Minute))
	reopened.overnightTick(context.Background(), final.Add(time.Minute))
	if got := reopened.Info(); got.Error != "" || got.Active || !reflect.DeepEqual(batchIDs(last), batchIDs(got)) || got.Overnight.Status != "completed" {
		t.Fatal("lost durable cutoff ownership", got)
	}
}

func TestOvernightBusyFailedManualAndOutOfWindowWorkArePreserved(t *testing.T) {
	for _, activity := range []string{"manualfailed", "manualqueued", "download", "alerts", "enrichment", "refresh", "analysis", "settings", "view", "queue", "afterwindow"} {
		t.Run(activity, func(t *testing.T) {
			m := testManager(t)
			if err := os.MkdirAll(m.directory, 0700); err != nil {
				t.Fatal(err)
			}
			writeDataFile(t, m, "eurusd-d1-2024-01-01-2024-01-10.csv", "saved")
			m.jobs = []Job{{ID: strings.Repeat("a", 32), Symbol: "eurusd", Timeframe: "d1", Status: "completed"}}
			m.batchDirectory = m.directory
			switch activity {
			case "manualfailed":
				m.jobs[0].Status = "failed"
			case "manualqueued":
				m.jobs[0].Status = "queued"
			case "download":
				m.active = true
			case "alerts":
				m.liveActive = true
			case "enrichment":
				m.enrichmentActive = true
			case "refresh":
				m.refreshActive = true
			case "analysis":
				m.analysis = &analysisState{active: true}
			case "settings":
				m.settingsError = "damaged settings"
			case "view":
				m.viewError = "damaged selection"
			case "queue":
				m.stateError = "saved queue failed"
			}
			before := append([]Job(nil), m.jobs...)
			at := overnightDubai(t, 15, 1, 0, 0)
			if activity == "afterwindow" {
				at = overnightDubai(t, 15, 5, 0, 0)
			}
			overnightClock(m, at)
			m.overnightTick(context.Background(), at)
			if !reflect.DeepEqual(before, m.jobs) || m.overnight != nil {
				t.Fatal("overnight stole prior work", m.Info())
			}
			if _, err := os.Stat(filepath.Join(m.profile, "screener-downloads.json")); !os.IsNotExist(err) {
				t.Fatal("blocked scheduler rewrote queue", err)
			}
			m.active, m.liveActive, m.enrichmentActive, m.refreshActive = false, false, false, false
			m.analysis = nil
			m.jobs = nil
		})
	}
}

func TestOvernightRetryIsBoundedAndOwned(t *testing.T) {
	m := testManager(t)
	if err := os.MkdirAll(m.directory, 0700); err != nil {
		t.Fatal(err)
	}
	at := overnightDubai(t, 15, 1, 0, 0)
	setClock := overnightClock(m, at)
	// Use the actual subprocess protocol while leaving the malformed source
	// unpublished. Failure and retry ownership are production queue transitions.
	writeDataFile(t, m, "eurusd-d1-2024-01-01-2024-01-02.csv", "saved")
	m.overnightTick(context.Background(), at)
	first := waitFinished(t, m)
	if first.Overnight.Status != "failed" || first.Overnight.Failed != 2 {
		t.Fatal(first)
	}
	ids := batchIDs(first)
	m.mu.Lock()
	run := m.ownedOvernightLocked()
	started := run.Started
	m.mu.Unlock()
	for attempt := 2; attempt <= 3; attempt++ {
		early := at.Add(overnightRetryDelay - time.Second)
		setClock(early)
		m.overnightTick(context.Background(), early)
		m.mu.Lock()
		tries := m.ownedOvernightLocked().Attempts
		m.mu.Unlock()
		if tries != attempt-1 {
			t.Fatal("early retry", tries)
		}
		at = at.Add(overnightRetryDelay)
		setClock(at)
		m.overnightTick(context.Background(), at)
		last := waitFinished(t, m)
		if !reflect.DeepEqual(ids, batchIDs(last)) || last.Overnight.LastStarted <= started {
			t.Fatal("retry replaced batch", last)
		}
		m.mu.Lock()
		tries = m.ownedOvernightLocked().Attempts
		started = m.ownedOvernightLocked().Started
		m.mu.Unlock()
		if tries != attempt {
			t.Fatal(tries)
		}
	}
	at = at.Add(overnightRetryDelay)
	setClock(at)
	m.overnightTick(context.Background(), at)
	if m.Info().Active || !reflect.DeepEqual(ids, batchIDs(m.Info())) {
		t.Fatal("retry exceeded three attempts")
	}
	m.Cancel()
	m.overnightTick(context.Background(), at.Add(time.Minute))
	if m.Info().Active || m.Info().Overnight.Status != "cancelled" {
		t.Fatal("cancel was undone", m.Info())
	}
}

func TestOvernightTogglePersistsAndDoesNotCancelManualDownloads(t *testing.T) {
	m := testManager(t)
	t.Setenv("CRYPTODESK_SCREENER_TEST_MODE", "hold")
	if _, err := m.Start(validRequest()); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, m)
	ids := batchIDs(m.Info())
	if info, err := m.ConfigureOvernightDownloads(false); err != nil || info.Overnight.Enabled || !info.Active || !reflect.DeepEqual(ids, batchIDs(info)) {
		t.Fatal(info, err)
	}
	m.Cancel()
	if _, err := m.ConfigureConcurrency(2); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "changed")
	if _, err := m.ConfigureDirectory(folder); err != nil {
		t.Fatal(err)
	}
	m.Close()
	reopened := newManager(m.profile, func() (workerRuntime, error) { return m.runtime, nil })
	defer reopened.Close()
	if info := reopened.Info(); info.Overnight.Enabled || info.Overnight.Status != "disabled" || info.Directory != folder || info.Concurrency != 2 {
		t.Fatal(info)
	}
}

func TestOvernightSchedulerStartIsIdempotentAndCloseDrainsIt(t *testing.T) {
	m := testManager(t)
	overnightClock(m, overnightDubai(t, 15, 5, 0, 0))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.StartOvernight(ctx)
	m.StartOvernight(ctx)
	done := make(chan struct{})
	go func() { m.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("scheduler did not cancel and drain")
	}
	m.StartOvernight(context.Background())
	if info := m.Info(); info.Active || len(info.Jobs) != 0 {
		t.Fatal("closed scheduler started work", info)
	}
}

func TestDisablingOwnedOvernightBatchPreservesPublishedHistoryAndSuppressesTonight(t *testing.T) {
	m := hyperliquidDownloadManager(t)
	id := overnightStoredAsset(t, m)
	name := id + "-d1-2024-01-03-2024-01-05.csv"
	original, err := os.ReadFile(filepath.Join(m.directory, name))
	if err != nil {
		t.Fatal(err)
	}
	adapter := m.hyperliquidAdapter.(*hyperliquidDownloadAdapter)
	adapter.hold, adapter.started = make(chan struct{}), make(chan struct{}, 1)
	at := overnightDubai(t, 15, 1, 0, 0)
	overnightClock(m, at)
	m.overnightTick(context.Background(), at)
	select {
	case <-adapter.started:
	case <-time.After(time.Second):
		t.Fatal("owned provider did not start")
	}
	ids := batchIDs(m.Info())
	if info, err := m.ConfigureOvernightDownloads(false); err != nil || info.Active || info.Overnight.Enabled || info.Overnight.Status != "disabled" {
		t.Fatal(info, err)
	}
	after, err := os.ReadFile(filepath.Join(m.directory, name))
	if err != nil || string(after) != string(original) {
		t.Fatal("disable changed published candles", err)
	}
	if _, err := m.ConfigureOvernightDownloads(true); err != nil {
		t.Fatal(err)
	}
	m.overnightTick(context.Background(), at.Add(time.Hour))
	if info := m.Info(); info.Active || info.Overnight.Status != "cancelled" || !reflect.DeepEqual(ids, batchIDs(info)) {
		t.Fatal("reenabling undid this night's cancellation", info)
	}
}

func TestOwnedOvernightQueueResumesExactCheckpointsAfterRestart(t *testing.T) {
	m := testManager(t)
	if err := os.MkdirAll(m.directory, 0700); err != nil {
		t.Fatal(err)
	}
	writeDataFile(t, m, "btcusd-d1-2024-01-01-2024-01-02.csv", "saved")
	t.Setenv("CRYPTODESK_SCREENER_TEST_MODE", "hold")
	at := overnightDubai(t, 15, 1, 0, 0)
	overnightClock(m, at)
	m.overnightTick(context.Background(), at)
	waitRunning(t, m)
	ids := batchIDs(m.Info())
	m.Close()
	reopened := newManager(m.profile, func() (workerRuntime, error) { return m.runtime, nil })
	defer reopened.Close()
	overnightClock(reopened, at.Add(time.Minute))
	info := reopened.Info()
	if info.Error != "" || !info.Active || info.Overnight.Status != "running" || !reflect.DeepEqual(ids, batchIDs(info)) {
		t.Fatal("owned checkpoints were lost or replaced at restart", info)
	}
	reopened.Cancel()
	reopened.overnightTick(context.Background(), at.Add(time.Hour))
	if info := reopened.Info(); info.Active || info.Overnight.Status != "cancelled" || !reflect.DeepEqual(ids, batchIDs(info)) {
		t.Fatal("cancellation resumed after restart", info)
	}
}

func TestCancelFailedManualQueueExplicitlyReleasesOvernightGuard(t *testing.T) {
	m := testManager(t)
	t.Setenv("CRYPTODESK_SCREENER_TEST_MODE", "hold")
	m.jobs = []Job{{ID: strings.Repeat("a", 32), Symbol: "eurusd", Timeframe: "d1", From: "2024-01-01", To: "2024-01-02", Status: "failed"}}
	m.batchDirectory = m.directory
	if err := os.MkdirAll(m.directory, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := m.prepareJob(m.jobs[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.jobDirectory(m.jobs[0]), "data.part"), []byte("checkpoint"), 0600); err != nil {
		t.Fatal(err)
	}
	if message := m.overnightBusyLocked(); !strings.Contains(message, "failed manual") {
		t.Fatal(message)
	}
	if info := m.Cancel(); len(info.Jobs) != 1 || info.Jobs[0].Status != "cancelled" {
		t.Fatal(info)
	}
	if message := m.overnightBusyLocked(); message != "" {
		t.Fatal("explicit cancel left overnight permanently blocked", message)
	}
	if _, err := os.Stat(m.jobDirectory(m.jobs[0])); !os.IsNotExist(err) {
		t.Fatal("explicit discard retained failed owned scratch", err)
	}
}

func TestOvernightNextCheckRespectsBusyPollingAndFinalGraceBoundary(t *testing.T) {
	m := testManager(t)
	at := overnightDubai(t, 15, 1, 0, 0)
	setClock := overnightClock(m, at)
	m.liveActive = true
	m.overnightTick(context.Background(), at)
	if got := m.Info().Overnight.NextRun; got != at.Add(30*time.Second).UnixMilli() {
		t.Fatal("busy work next check is not its actual poll", got)
	}
	at = overnightDubai(t, 15, 4, 4, 50)
	setClock(at)
	m.overnightTick(context.Background(), at)
	_, _, _, grace := overnightWindow(at)
	if got := m.Info().Overnight.NextRun; got != grace.UnixMilli() {
		t.Fatal("busy polling escaped the final grace", got)
	}
	m.liveActive = false
	m.jobs = []Job{{ID: strings.Repeat("a", 32), Symbol: "eurusd", Timeframe: "d1", To: "2024-01-15", Status: "failed"}}
	m.batchDirectory = m.directory
	fingerprint := downloadFingerprint(m.jobs)
	m.overnight = &overnightState{Owner: fingerprint, Runs: []overnightRun{{Night: "2024-01-15", Cutoff: "2024-01-15", Directory: m.directory, Fingerprint: fingerprint, Status: "failed", Attempts: 1, Started: at.Add(-time.Minute).UnixMilli(), RetryAt: grace.Add(time.Minute).UnixMilli(), Total: 1, Failed: 1}}}
	m.overnightTick(context.Background(), at)
	if got := m.Info().Overnight; got.NextRun != overnightNextNight(at).UnixMilli() || got.Status != "failed" || m.Info().Active {
		t.Fatal("retry outside the window was promised or started", got)
	}
	setClock(grace)
	m.overnightTick(context.Background(), grace)
	if got := m.Info().Overnight.NextRun; got != overnightNextNight(grace).UnixMilli() || m.Info().Active {
		t.Fatal("new work began at the closed grace boundary", got)
	}
}
