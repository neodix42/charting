package comparison

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"cryptodesk/internal/domain"
)

func readSnapshot(t *testing.T, path string) [][]string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader := csv.NewReader(strings.NewReader(string(data)))
	reader.Comma = '\t'
	rows, err := reader.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}
func TestSnapshotPeriodReadsOneUnionAndExportsShiftedRebasedTables(t *testing.T) {
	f := source()
	m := fixture(t, f)
	last := m.opts.Now().UTC().Unix()/day*day - day
	r, err := m.ExportSnapshotPeriod(context.Background(), "batch", View{Weeks: 26, Assets: []string{"BTC", "ETH"}}, []int{2, 4, 8, 12}, 0, 3)
	if err != nil || r.RequestedDays != 3 || r.ExportedDays != 3 || r.FileCount != 12 || r.CommonStartTime != last-86*day || r.FirstEndTime != last-2*day || r.LastEndTime != last {
		t.Fatal(r, err)
	}
	if r.Directory != filepath.Join(m.opts.Profile, "snapshots") {
		t.Fatal("completion omitted actual destination", r.Directory)
	}
	if len(f.historyCalls) != 2 {
		t.Fatal("refetched per day", len(f.historyCalls))
	}
	for offset := 0; offset < 3; offset++ {
		for _, weeks := range []int{2, 4, 8, 12} {
			base := last - int64(offset+weeks*7)*day
			path := filepath.Join(m.opts.Profile, "snapshots", time.Unix(base, 0).UTC().Format("2006-01-02")+fmt.Sprintf("_w%d.txt", weeks))
			rows := readSnapshot(t, path)
			if len(rows) != weeks*7+2 || strings.Join(rows[0], ",") != "Date,BTC,ETH" || rows[1][1] != "0" {
				t.Fatal(rows[:2])
			}
			// Source price increases from 100 at union start. Every shifted chart must
			// use its own actual baseline; it cannot copy the latest window percentages.
			baseline := 100 + float64((base-(last-86*day))/day)*10
			expected := fmt.Sprintf("%g", ((baseline+10)/baseline-1)*100)
			if rows[2][1] != expected {
				t.Fatal(rows[2][1], expected)
			}
		}
	}
	if _, err = m.ExportSnapshotPeriod(context.Background(), "reuse", View{Weeks: 26, Assets: []string{"BTC", "ETH"}}, []int{2, 4, 8, 12}, 0, 3); err != nil || len(f.historyCalls) != 2 {
		t.Fatal("union cache not reused", err, len(f.historyCalls))
	}
	entries, _ := os.ReadDir(filepath.Join(m.opts.Profile, "snapshots"))
	if len(entries) != 24 {
		t.Fatal("overwrote repeated files", len(entries))
	}
}

func TestSnapshotPeriodReportsCapturedCustomDestination(t *testing.T) {
	f := source()
	m := fixture(t, f)
	directory := filepath.Join(t.TempDir(), "exported snapshots")
	nextDirectory := filepath.Join(t.TempDir(), "next snapshots")
	if _, err := m.ConfigureSnapshotDirectory(directory); err != nil {
		t.Fatal(err)
	}
	var changed sync.Once
	f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		changed.Do(func() {
			if _, err := m.ConfigureSnapshotDirectory(nextDirectory); err != nil {
				t.Error(err)
			}
		})
		return candles(from, to, 100), nil
	}
	r, err := m.ExportSnapshotPeriod(context.Background(), "captured-directory", View{Weeks: 2, Assets: []string{"BTC"}}, []int{2}, 0, 2)
	if err != nil || r.Directory != directory {
		t.Fatal("completion must identify the exported batch, not later settings", r, err)
	}
	files, err := os.ReadDir(r.Directory)
	if err != nil || len(files) != r.FileCount || len(files) != 2 {
		t.Fatal(files, err)
	}
	if current, err := m.SnapshotDirectory(); err != nil || current != nextDirectory {
		t.Fatal(current, err)
	}
}
func TestSnapshotPeriodSharedListingGapsAndPinnedDate(t *testing.T) {
	f := source()
	m := fixture(t, f)
	last := m.opts.Now().UTC().Unix()/day*day - day
	listed := last - 16*day
	f.history = func(_ context.Context, key domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		if key.Instrument == "ETH" && from < listed {
			from = listed
		}
		bars := candles(from, to, 100)
		out := bars[:0]
		for _, bar := range bars {
			if bar.Time != last-5*day {
				out = append(out, bar)
			}
		}
		return out, nil
	}
	r, err := m.ExportSnapshotPeriod(context.Background(), "listed", View{Weeks: 2, Assets: []string{"BTC", "ETH"}}, []int{2}, last-day, 6)
	// Requested endpoints last-1..last-6: only last-1,last-2 have shared 2w baselines.
	if err != nil || r.ExportedDays != 2 || r.CommonStartTime != listed || r.FirstEndTime != last-2*day || r.LastEndTime != last-day {
		t.Fatal(r, err)
	}
	rows := readSnapshot(t, filepath.Join(m.opts.Profile, "snapshots", time.Unix(listed, 0).UTC().Format("2006-01-02")+"_w2.txt"))
	for _, row := range rows[1:] {
		if row[0] == time.Unix(last-5*day, 0).UTC().Format("2006-01-02") && (row[1] != "NA" || row[2] != "NA") {
			t.Fatal("filled interior gap", row)
		}
	}
	// A gap at a baseline or endpoint excludes that date even if other periods
	// could be rebased. It cannot silently shorten a requested chart window.
	f2 := source()
	m2 := fixture(t, f2)
	missing := last - 14*day
	f2.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		var out []domain.Candle
		for _, bar := range candles(from, to, 100) {
			if bar.Time != missing {
				out = append(out, bar)
			}
		}
		return out, nil
	}
	r, err = m2.ExportSnapshotPeriod(context.Background(), "baseline-gap", View{Weeks: 2, Assets: []string{"BTC"}}, []int{2}, 0, 2)
	if err != nil || r.ExportedDays != 1 || r.LastEndTime != last-day {
		t.Fatal(r, err)
	}
}
func TestSnapshotPeriodPaginatesMaximumRangeWithoutPerDayReads(t *testing.T) {
	f := source()
	m := fixture(t, f)
	var mu sync.Mutex
	sizes := []int{}
	f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
		mu.Lock()
		sizes = append(sizes, limit)
		mu.Unlock()
		if limit > 1000 || to-from != int64(limit)*day {
			t.Errorf("unbounded read %d", limit)
		}
		return candles(from, to, 100), nil
	}
	r, err := m.ExportSnapshotPeriod(context.Background(), "maximum", View{Weeks: 104, Assets: []string{"BTC"}}, []int{104}, 0, 366)
	if err != nil || r.FileCount != 366 || len(sizes) != 2 || sizes[0] != 1000 || sizes[1] != 94 {
		t.Fatal(r, err, sizes)
	}
}
func TestSnapshotPeriodErrorsDoNotPublishPartialOrFabricatedData(t *testing.T) {
	for _, kind := range []string{"provider", "duplicate", "invalid", "unclosed", "missing", "nonfinite-ratio"} {
		t.Run(kind, func(t *testing.T) {
			f := source()
			m := fixture(t, f)
			f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
				bars := candles(from, to, 100)
				switch kind {
				case "provider":
					return nil, errors.New("provider refused")
				case "duplicate":
					return append(bars, bars[0]), nil
				case "invalid":
					bars[0].Close = 0
				case "unclosed":
					for i := range bars {
						bars[i].Closed = false
					}
				case "missing":
					return nil, nil
				case "nonfinite-ratio":
					bars[0].Open = 1e-320
					bars[0].High = 1e-320
					bars[0].Low = 1e-320
					bars[0].Close = 1e-320
				}
				return bars, nil
			}
			if _, err := m.ExportSnapshotPeriod(context.Background(), "error", View{Weeks: 2, Assets: []string{"BTC"}}, []int{2}, 0, 1); err == nil {
				t.Fatal("accepted bad source")
			}
			entries, err := os.ReadDir(filepath.Join(m.opts.Profile, "snapshots"))
			if !os.IsNotExist(err) && len(entries) != 0 {
				t.Fatal("partial files", entries, err)
			}
		})
	}
}
func TestSnapshotPeriodValidatesBeforeProviderCalls(t *testing.T) {
	f := source()
	m := fixture(t, f)
	view := View{Weeks: 2, Assets: []string{"BTC"}}
	for _, days := range []int{-1, 0, 367} {
		if _, err := m.ExportSnapshotPeriod(context.Background(), "invalid", view, []int{2}, 0, days); err == nil {
			t.Fatal(days)
		}
	}
	for _, periods := range [][]int{nil, {0}, {105}, {2, 4}, {2, 4, 8, 11}, {12, 8, 4, 2}} {
		if _, err := m.ExportSnapshotPeriod(context.Background(), "invalid", view, periods, 0, 1); err == nil {
			t.Fatal(periods)
		}
	}
	for _, end := range []int64{-1, 1, m.opts.Now().Unix() / day * day} {
		if _, err := m.ExportSnapshotPeriod(context.Background(), "invalid", view, []int{2}, end, 1); err == nil {
			t.Fatal(end)
		}
	}
	if len(f.historyCalls) != 0 || len(f.catalogCalls) != 0 {
		t.Fatal("invalid input reached providers")
	}
}
func TestSnapshotPeriodCancellationBeforeRegistrationAndDuringHistory(t *testing.T) {
	f := source()
	m := fixture(t, f)
	view := View{Weeks: 2, Assets: []string{"BTC"}}
	m.Cancel("pre-cancelled")
	if _, err := m.ExportSnapshotPeriod(context.Background(), "pre-cancelled", view, []int{2}, 0, 2); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(f.catalogCalls) != 0 {
		t.Fatal("pre-cancel started source work")
	}
	entered := make(chan struct{})
	done := make(chan error, 1)
	f.history = func(ctx context.Context, _ domain.FeedKey, _, _ int64, _ int) ([]domain.Candle, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	go func() {
		_, err := m.ExportSnapshotPeriod(context.Background(), "cancel", view, []int{2}, 0, 2)
		done <- err
	}()
	<-entered
	m.Cancel("cancel")
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.opts.Profile, "snapshots")); !os.IsNotExist(err) {
		t.Fatal("cancelled history wrote files", err)
	}
	for i := 0; i < 400; i++ {
		m.Cancel(fmt.Sprintf("id-%d", i))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.snapshotCancelled) > 256 {
		t.Fatal("unbounded tombstones")
	}
}
func TestSnapshotPeriodChartRefreshDoesNotCancelExport(t *testing.T) {
	f := source()
	m := fixture(t, f)
	view := View{Weeks: 2, Assets: []string{"BTC"}}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	f.history = func(ctx context.Context, _ domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
		if limit == 16 {
			once.Do(func() { close(entered) })
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return candles(from, to, 100), nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.ExportSnapshotPeriod(context.Background(), "bulk", view, []int{2}, 0, 2)
		done <- err
	}()
	<-entered
	if _, err := m.Overview(context.Background(), "chart-refresh", view); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal("chart refresh cancelled export", err)
	}
}
func TestSnapshotPublisherCancellationRollsBackPublishedLinks(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprint("replacement=", replace), func(t *testing.T) {
			dir := t.TempDir()
			original := filepath.Join(dir, "1970-01-01_w2.txt")
			if err := os.WriteFile(original, []byte("preserved"), 0600); err != nil {
				t.Fatal(err)
			}
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			// Observe actual filesystem publication before cancelling. This proves that
			// rollback removes real links, regardless of context-check implementation or
			// scheduler timing. A user replacement must remain outside batch ownership.
			ctx := &publicationContext{Context: parent, cancel: cancel, directory: dir, original: original, replace: replace}
			_, err := publishSnapshotTables(ctx, dir, 2, func(i int) (Result, []byte, error) {
				return Result{Weeks: 2, BaselineTime: int64(i) * day}, []byte("table"), nil
			})
			if !errors.Is(err, context.Canceled) || !ctx.observedPublication || ctx.replacementError != nil {
				t.Fatal(err, ctx.observedPublication, ctx.replacementError)
			}
			entries, _ := os.ReadDir(dir)
			want := 1
			if replace {
				want = 2
				data, e := os.ReadFile(ctx.publishedPath)
				if e != nil || string(data) != "user replacement" {
					t.Fatal(string(data), e)
				}
			}
			if len(entries) != want {
				t.Fatal("partial publication retained", entries)
			}
			for _, entry := range entries {
				if strings.HasPrefix(entry.Name(), ".") {
					t.Fatal("temporary staging retained", entry.Name())
				}
			}
			data, _ := os.ReadFile(original)
			if string(data) != "preserved" {
				t.Fatal("overwrote user file")
			}
		})
	}
}

type publicationContext struct {
	context.Context
	cancel                             context.CancelFunc
	directory, original, publishedPath string
	replace, observedPublication       bool
	replacementError                   error
}

func (c *publicationContext) Err() error {
	if !c.observedPublication {
		entries, _ := os.ReadDir(c.directory)
		for _, entry := range entries {
			path := filepath.Join(c.directory, entry.Name())
			if path != c.original && filepath.Ext(path) == ".txt" {
				c.observedPublication = true
				c.publishedPath = path
				if c.replace {
					c.replacementError = os.Remove(path)
					if c.replacementError == nil {
						c.replacementError = os.WriteFile(path, []byte("user replacement"), 0600)
					}
				}
				c.cancel()
				break
			}
		}
	}
	return c.Context.Err()
}
