package screener

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func overnightAuditQueue(t *testing.T) savedDownloads {
	t.Helper()
	jobs := weeklyQueueJobs()
	for i := range jobs {
		jobs[i].DataSource = "dukascopy"
		jobs[i].AsOf += 5000
	}
	fingerprint := downloadFingerprint(jobs)
	directory := t.TempDir()
	return savedDownloads{
		Version: 3, Directory: directory, Concurrency: 1, Jobs: jobs, SourceOrder: []string{"dukascopy"},
		Overnight: &overnightState{Owner: fingerprint, Runs: []overnightRun{{
			Night: "2024-01-15", Cutoff: "2024-01-15", Directory: directory, Fingerprint: fingerprint,
			Status: "paused", Attempts: 1, Started: jobs[0].AsOf, Total: len(jobs),
		}}},
	}
}

func TestOvernightQueueVersionMarkersRemainStrict(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*savedDownloads)
	}{
		{"legacy with nightly owner", func(saved *savedDownloads) { saved.Version = 1; saved.SourceOrder = nil }},
		{"sequential with nightly owner", func(saved *savedDownloads) { saved.Version = 2 }},
		{"sequential without source order", func(saved *savedDownloads) { saved.Version = 2; saved.Overnight = nil; saved.SourceOrder = nil }},
		{"nightly without state", func(saved *savedDownloads) { saved.Overnight = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := overnightAuditQueue(t)
			tc.mutate(&saved)
			profile := t.TempDir()
			path := filepath.Join(profile, "screener-downloads.json")
			if err := writeState(path, saved); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			m := &Manager{profile: profile}
			if err = m.loadDownloads(); err == nil {
				t.Fatal("an invalid version marker was accepted", saved)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("invalid saved queue was rewritten", err)
			}
		})
	}
}

func TestOvernightLedgerRejectsWrongOwnerAndImpossibleTimes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*savedDownloads)
	}{
		{"owner from another queue", func(saved *savedDownloads) { saved.Overnight.Owner = strings.Repeat("f", 64) }},
		{"owner from another folder", func(saved *savedDownloads) {
			saved.Overnight.Runs[0].Directory = filepath.Join(saved.Directory, "other")
		}},
		{"owner from another cutoff", func(saved *savedDownloads) { saved.Overnight.Runs[0].Cutoff = "2024-01-16" }},
		{"owner has missing jobs", func(saved *savedDownloads) { saved.Overnight.Runs[0].Total-- }},
		{"future started time", func(saved *savedDownloads) { saved.Overnight.Runs[0].Started = time.Now().AddDate(1, 0, 0).UnixMilli() }},
		{"completion before start", func(saved *savedDownloads) { saved.Overnight.Runs[0].Finished = saved.Overnight.Runs[0].Started - 1 }},
		{"retry before start", func(saved *savedDownloads) { saved.Overnight.Runs[0].RetryAt = saved.Overnight.Runs[0].Started - 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			saved := overnightAuditQueue(t)
			tc.mutate(&saved)
			if err := validateOvernightState(saved.Overnight, saved.Jobs, saved.Directory); err == nil {
				t.Fatal("invalid nightly owner or chronology was accepted", saved.Overnight)
			}
		})
	}
}

func TestOvernightCommitRechecksItsCapturedPlanWithoutChangingManualWork(t *testing.T) {
	for _, tc := range []struct {
		name, message string
		change        func(*Manager, *overnightPlan)
	}{
		{"folder changed", "plan changed", func(m *Manager, _ *overnightPlan) { m.directory = filepath.Join(m.profile, "other folder") }},
		{"mode changed", "plan changed", func(m *Manager, _ *overnightPlan) { m.view.SyntheticSource = "ticks" }},
		{"queue replaced", "plan changed", func(m *Manager, _ *overnightPlan) { m.jobs[0].ID = strings.Repeat("b", 32) }},
		{"disabled", "plan changed", func(m *Manager, _ *overnightPlan) { m.overnightEnabled = false }},
		{"request cancelled", "plan changed", func(_ *Manager, plan *overnightPlan) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			plan.ctx = ctx
		}},
		{"settings invalid", "saved Screener", func(m *Manager, _ *overnightPlan) { m.settingsError = "invalid saved settings" }},
		{"queue save failed", "saved Screener", func(m *Manager, _ *overnightPlan) { m.stateError = "pending queue save failed" }},
		{"failed manual work", "failed manual", func(m *Manager, _ *overnightPlan) { m.jobs[0].Status = "failed" }},
		{"paused manual work", "current Screener", func(m *Manager, _ *overnightPlan) { m.downloadsPaused = true }},
		{"night cancelled", "cancelled for this night", func(m *Manager, plan *overnightPlan) { m.overnight = &overnightState{SuppressedNight: plan.night} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newManager(t.TempDir(), func() (workerRuntime, error) {
				return workerRuntime{}, errors.New("no provider runtime in plan-guard test")
			})
			defer m.Close()
			m.jobs = []Job{{ID: strings.Repeat("a", 32), Symbol: "btcusd", DataSource: "dukascopy", Timeframe: "d1", From: "2024-01-01", To: "2024-01-15", AsOf: 1705276805000, Status: "completed"}}
			m.batchDirectory = m.directory
			plan := &overnightPlan{ctx: context.Background(), night: "2024-01-15", cutoff: "2024-01-15", directory: m.directory, previousFingerprint: downloadFingerprint(m.jobs), syntheticSource: m.view.SyntheticSource, now: time.UnixMilli(1705276805000)}
			tc.change(m, plan)
			before := append([]Job(nil), m.jobs...)
			queuePath := filepath.Join(m.profile, "screener-downloads.json")
			original := []byte("existing manual queue bytes")
			if err := os.WriteFile(queuePath, original, 0600); err != nil {
				t.Fatal(err)
			}
			requests := []Request{{DataSource: "dukascopy", Symbols: []string{"btcusd"}, Timeframe: "w1", From: "2024-01-01", To: "2024-01-15"}}
			_, err := m.commitDownloadBatchOwned(requests, nil, []string{"dukascopy"}, false, plan)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatal("captured plan guard did not reject work for its actual reason", err)
			}
			if m.active || !reflect.DeepEqual(before, m.jobs) {
				t.Fatal("rejected automatic work changed manual jobs", m.jobs)
			}
			after, err := os.ReadFile(queuePath)
			if err != nil || !bytes.Equal(original, after) {
				t.Fatal("rejected automatic work replaced manual queue bytes", err)
			}
		})
	}
}

func TestDisabledPreferenceFencesOwnedPendingQueueAfterInterruptedDisable(t *testing.T) {
	t.Setenv("CRYPTODESK_SCREENER_TEST_HELPER", "1")
	t.Setenv("CRYPTODESK_SCREENER_TEST_MODE", "hold")
	saved := overnightAuditQueue(t)
	profile := t.TempDir()
	if err := writeState(filepath.Join(profile, "screener.json"), map[string]any{"directory": saved.Directory, "concurrency": 1, "overnightDownloads": false}); err != nil {
		t.Fatal(err)
	}
	if err := writeState(filepath.Join(profile, "screener-downloads.json"), saved); err != nil {
		t.Fatal(err)
	}
	m := newManager(profile, func() (workerRuntime, error) {
		return workerRuntime{node: os.Args[0], worker: filepath.Join(t.TempDir(), "worker")}, nil
	})
	defer m.Close()
	info := m.Info()
	if info.Active || info.Overnight == nil || info.Overnight.Enabled || len(info.Jobs) != len(saved.Jobs) {
		t.Fatal("disabled overnight work auto-resumed during restart", info)
	}
	for i, job := range info.Jobs {
		if job.ID != saved.Jobs[i].ID || job.Status != "cancelled" {
			t.Fatal("an interrupted disable did not cancel only its owned pending jobs", job)
		}
	}
}

func TestOvernightRetryKeepsSuccessfulSourceFilesAndSkipsItsProvider(t *testing.T) {
	m, _, gates := weeklyTransportManager(t, false)
	adapter := installSequentialAdapter(m, false)
	adapter.acceptFailures = true
	if err := os.WriteFile(filepath.Join(gates, "fail"), []byte("fail only the Dukascopy transport"), 0600); err != nil {
		t.Fatal(err)
	}
	id := overnightStoredAsset(t, m)
	writeDataFile(t, m, "eurusd-d1-2024-01-03-2024-01-08.csv", weeklyDailyCSV(2, 7, true))
	// The mocked Dukascopy archive covers January 2024. At this local date,
	// the complete 14-day requested suffix stays inside that archive; using
	// January 15 would also request December data the fixture does not model.
	at := overnightDubai(t, 16, 1, 0, 0)
	setClock := overnightClock(m, at)
	m.overnightTick(context.Background(), at)
	first := waitFinished(t, m)
	if first.Overnight.Failed != 2 || first.Overnight.Completed != 2 || len(first.Jobs) != 4 {
		t.Fatal("the independent healthy source must finish despite its peer's failure", first)
	}
	if first.Jobs[0].From != "2024-01-01" || first.Jobs[0].To != "2024-01-15" {
		t.Fatal("provider fixture must cover the entire requested suffix", first.Jobs[0])
	}
	type retained struct {
		job  Job
		data []byte
		stat os.FileInfo
	}
	completed := []retained{}
	for _, job := range first.Jobs {
		if job.Symbol != id {
			continue
		}
		data, err := os.ReadFile(job.OutputPath)
		if err != nil {
			t.Fatal(err)
		}
		stat, err := os.Stat(job.OutputPath)
		if err != nil || job.Status != "completed" {
			t.Fatal(job, err)
		}
		completed = append(completed, retained{job, data, stat})
	}
	adapter.hyperliquidDownloadAdapter.mu.Lock()
	calls := adapter.calls
	adapter.hyperliquidDownloadAdapter.mu.Unlock()
	if err := os.Remove(filepath.Join(gates, "fail")); err != nil {
		t.Fatal(err)
	}
	at = at.Add(overnightRetryDelay)
	setClock(at)
	m.overnightTick(context.Background(), at)
	last := waitFinished(t, m)
	if last.Overnight.Status != "completed" || last.Overnight.Completed != 4 || last.Overnight.Failed != 0 || !reflect.DeepEqual(batchIDs(first), batchIDs(last)) {
		t.Fatal("retry did not finish the same owned batch", last)
	}
	adapter.hyperliquidDownloadAdapter.mu.Lock()
	afterCalls := adapter.calls
	adapter.hyperliquidDownloadAdapter.mu.Unlock()
	if afterCalls != calls {
		t.Fatal("successful Hyperliquid source was downloaded again", calls, afterCalls)
	}
	for _, saved := range completed {
		data, err := os.ReadFile(saved.job.OutputPath)
		stat, statErr := os.Stat(saved.job.OutputPath)
		if err != nil || statErr != nil || !bytes.Equal(saved.data, data) || !os.SameFile(saved.stat, stat) || !saved.stat.ModTime().Equal(stat.ModTime()) {
			t.Fatal("successful D1/W1 publication was rewritten on a peer retry", saved.job, err, statErr)
		}
	}
	assertNoSourceOverlap(t, adapter)
}

func TestOvernightRetryRecoversCommittedPublicationsWithoutStartingAnotherWorker(t *testing.T) {
	t.Setenv("CRYPTODESK_SCREENER_TEST_HELPER", "1")
	t.Setenv("CRYPTODESK_SCREENER_TEST_MODE", "hold")
	saved := overnightAuditQueue(t)
	saved.Jobs = []Job{saved.Jobs[0], saved.Jobs[2]}
	for i := range saved.Jobs {
		saved.Jobs[i].Status = "failed"
	}
	fingerprint := downloadFingerprint(saved.Jobs)
	saved.Overnight.Owner = fingerprint
	run := &saved.Overnight.Runs[0]
	run.Fingerprint, run.Status, run.Total, run.Failed = fingerprint, "failed", len(saved.Jobs), len(saved.Jobs)
	run.Finished = run.Started
	run.RetryAt = run.Started + overnightRetryDelay.Milliseconds()
	m := newManager(t.TempDir(), func() (workerRuntime, error) {
		return workerRuntime{node: os.Args[0], worker: filepath.Join(t.TempDir(), "worker")}, nil
	})
	defer m.Close()
	m.jobs, m.batchDirectory, m.sourceOrder, m.overnight = saved.Jobs, saved.Directory, saved.SourceOrder, saved.Overnight
	m.publication = map[string]string{}
	for _, job := range m.jobs {
		work := m.jobDirectory(job)
		if err := os.MkdirAll(work, 0700); err != nil {
			t.Fatal(err)
		}
		partial := filepath.Join(work, "data.part")
		if err := os.WriteFile(partial, []byte("timestamp,open,high,low,close,volume\n1704067200000,1,2,1,2,3\n"), 0600); err != nil {
			t.Fatal(err)
		}
		name := job.Symbol + "-" + job.Timeframe + "-" + job.From + "-" + job.To + ".csv"
		if err := os.Link(partial, filepath.Join(m.batchDirectory, name)); err != nil {
			t.Fatal(err)
		}
		m.publication[job.ID] = name
	}
	at := time.UnixMilli(run.RetryAt)
	overnightClock(m, at)
	m.mu.Lock()
	m.retryOvernightLocked(m.ownedOvernightLocked(), at)
	info := m.infoLocked()
	m.mu.Unlock()
	if info.Active || info.Overnight.Status != "completed" || info.Overnight.Completed != 2 || info.Overnight.Failed != 0 {
		t.Fatal("a committed publication was retried or left permanently running", info)
	}
	for _, job := range info.Jobs {
		if job.Status != "completed" || job.OutputPath == "" {
			t.Fatal("recovered publication did not repair the exact queue entry", job)
		}
	}
}
