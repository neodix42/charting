package comparison

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"cryptodesk/internal/domain"
)

func TestSnapshotPeriodCheckReportsEveryAssetFor500DaysWithChartLookback(t *testing.T) {
	f := source()
	for _, symbol := range []string{"HYPE", "ZEN", "APT"} {
		f.items["hyperliquid"] = append(f.items["hyperliquid"], item(symbol, "perpetual", symbol, "USDC"))
	}
	m := fixture(t, f)
	last := m.opts.Now().Unix()/day*day - 2*day // Pinned end, rather than latest.
	from := last - 583*day                      // 500 snapshot cutoffs plus the 12-week baseline.
	f.history = func(_ context.Context, key domain.FeedKey, start, end int64, limit int) ([]domain.Candle, error) {
		if start != from || end != last+day || limit != 584 {
			t.Errorf("wrong union: %d..%d, limit %d", start, end, limit)
		}
		switch key.Instrument {
		case "ETH":
			start = last - 300*day
		case "HYPE":
			return nil, nil
		case "APT":
			return nil, errors.New("provider refused the historical read")
		}
		var bars []domain.Candle
		for _, bar := range candles(start, end, 100) {
			if key.Instrument != "ZEN" || bar.Time != last-400*day {
				bars = append(bars, bar)
			}
		}
		return bars, nil
	}
	unavailable := MarketID("coinbase", "spot", "NEAR-USD")
	view := View{Weeks: 4, Assets: []string{"BTC", "ETH", "HYPE", "ZEN", "APT", unavailable}}
	// Invalid destination settings must not prevent a read-only coverage check.
	settings := filepath.Join(m.opts.Profile, "comparison-snapshots.json")
	original := []byte("preserve these invalid settings")
	if err := os.WriteFile(settings, original, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := m.CheckSnapshotPeriod(context.Background(), "500-day-coverage", view, []int{2, 4, 8, 12}, last, 500)
	if err != nil || r.RequestedDays != 500 || r.ChartWeeks != 12 || r.RequiredStartTime != from || r.LastEndTime != last || r.EligibleDays != 0 || len(r.Assets) != 6 {
		t.Fatal(r, err)
	}
	btc, eth, hype, zen, apt, near := r.Assets[0], r.Assets[1], r.Assets[2], r.Assets[3], r.Assets[4], r.Assets[5]
	if btc.Asset.ID != "BTC" || btc.AvailableDays != 584 || btc.MissingDays != 0 || btc.ExcludedDays != 0 || btc.FirstAvailableTime != from || btc.LastAvailableTime != last || btc.Error != "" {
		t.Fatal("complete source", btc)
	}
	if eth.Asset.ID != "ETH" || eth.AvailableDays != 301 || eth.MissingDays != 283 || eth.ExcludedDays != 283 || eth.FirstAvailableTime != last-300*day || eth.LastAvailableTime != last || eth.Error != "" {
		t.Fatal("short source", eth)
	}
	if hype.AvailableDays != 0 || hype.MissingDays != 584 || hype.ExcludedDays != 500 || hype.FirstAvailableTime != 0 || hype.LastAvailableTime != 0 || hype.Error != "" {
		t.Fatal("empty source", hype)
	}
	if zen.AvailableDays != 583 || zen.MissingDays != 1 || zen.ExcludedDays != 5 || zen.Error != "" {
		t.Fatal("interior gap must affect its endpoint and each baseline", zen)
	}
	if !strings.Contains(apt.Error, "provider refused") || apt.AvailableDays != 0 || apt.MissingDays != 0 || apt.ExcludedDays != 0 {
		t.Fatal("provider failure must retain unknown counts", apt)
	}
	if near.Asset.ID != unavailable || near.Asset.Symbol != "NEAR-USD" || near.Asset.Exchange != "coinbase" || near.Error == "" || near.MissingDays != 0 {
		t.Fatal("unavailable exact market must remain readable and unknown", near)
	}
	if len(f.historyCalls) != 5 {
		t.Fatal("failed source hid another selected source", len(f.historyCalls))
	}
	entries, err := os.ReadDir(m.opts.Profile)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(settings) {
		t.Fatal("check wrote files", entries, err)
	}
	data, err := os.ReadFile(settings)
	if err != nil || !reflect.DeepEqual(data, original) {
		t.Fatal("check changed settings", string(data), err)
	}
}

func TestSnapshotPeriodCheckUsesSameEligibilityAsExportAndKeepsInteriorGaps(t *testing.T) {
	f := source()
	m := fixture(t, f)
	last := m.opts.Now().Unix()/day*day - day
	f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		var bars []domain.Candle
		for _, bar := range candles(from, to, 100) {
			if bar.Time != last-14*day {
				bars = append(bars, bar)
			}
		}
		return bars, nil
	}
	view := View{Weeks: 2, Assets: []string{"BTC", "ETH"}}
	check, err := m.CheckSnapshotPeriod(context.Background(), "check-before-export", view, []int{2}, last, 2)
	if err != nil || check.EligibleDays != 1 || check.Assets[0].ExcludedDays != 1 || check.Assets[1].ExcludedDays != 1 {
		t.Fatal(check, err)
	}
	exported, err := m.ExportSnapshotPeriod(context.Background(), "export-after-check", view, []int{2}, last, 2)
	if err != nil || exported.ExportedDays != check.EligibleDays {
		t.Fatal(exported, err)
	}
}

func TestSnapshotPeriodCheckPaginatesBoundedMaximumRange(t *testing.T) {
	f := source()
	m := fixture(t, f)
	var sizes []int
	f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
		sizes = append(sizes, limit)
		if limit > 1000 || to-from != int64(limit)*day {
			t.Errorf("unbounded page: %d", limit)
		}
		return candles(from, to, 100), nil
	}
	r, err := m.CheckSnapshotPeriod(context.Background(), "maximum-check", View{Weeks: 104, Assets: []string{"BTC"}}, []int{104}, 0, MaxSnapshotHistoryDays)
	if err != nil || r.EligibleDays != MaxSnapshotHistoryDays || r.Assets[0].AvailableDays != 4378 || !reflect.DeepEqual(sizes, []int{1000, 1000, 1000, 1000, 378}) {
		t.Fatal(r, sizes, err)
	}
	if entries, err := os.ReadDir(m.opts.Profile); err != nil || len(entries) != 0 {
		t.Fatal("check published files", entries, err)
	}
}

func TestSnapshotPeriodCheckRejectsInvalidRequestsBeforeProviders(t *testing.T) {
	f := source()
	m := fixture(t, f)
	view := View{Weeks: 2, Assets: []string{"BTC"}}
	for _, count := range []int{-1, 0, MaxSnapshotHistoryDays + 1} {
		if _, err := m.CheckSnapshotPeriod(context.Background(), "invalid", view, []int{2}, 0, count); err == nil {
			t.Fatal("accepted count", count)
		}
	}
	for _, periods := range [][]int{nil, {0}, {105}, {2, 4}, {12, 8, 4, 2}} {
		if _, err := m.CheckSnapshotPeriod(context.Background(), "invalid", view, periods, 0, 500); err == nil {
			t.Fatal("accepted periods", periods)
		}
	}
	for _, end := range []int64{-1, 1, m.opts.Now().Unix() / day * day, 2 * day} {
		if _, err := m.CheckSnapshotPeriod(context.Background(), "invalid", view, []int{2}, end, 500); err == nil {
			t.Fatal("accepted end", end)
		}
	}
	if len(f.catalogCalls) != 0 || len(f.historyCalls) != 0 {
		t.Fatal("invalid check reached providers")
	}
}

func TestSnapshotPeriodCheckKeepsInvalidAndProvisionalCandlesDistinctFromMissing(t *testing.T) {
	for _, kind := range []string{"invalid", "duplicate", "unclosed", "provisional"} {
		t.Run(kind, func(t *testing.T) {
			f := source()
			m := fixture(t, f)
			f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
				bars := candles(from, to, 100)
				switch kind {
				case "invalid":
					bars[0].Close = 0
				case "duplicate":
					bars = append(bars, bars[0])
				case "unclosed":
					bars[0].Closed = false
				case "provisional":
					bars[0].Quality = "provisional"
				}
				return bars, nil
			}
			r, err := m.CheckSnapshotPeriod(context.Background(), kind, View{Weeks: 2, Assets: []string{"BTC"}}, []int{2}, 0, 1)
			if err != nil || len(r.Assets) != 1 || r.EligibleDays != 0 {
				t.Fatal(r, err)
			}
			asset := r.Assets[0]
			if kind == "invalid" || kind == "duplicate" {
				if asset.Error == "" || asset.MissingDays != 0 {
					t.Fatal("invalid history claimed known coverage", asset)
				}
			} else if asset.Error != "" || asset.MissingDays != 1 || asset.ExcludedDays != 1 {
				t.Fatal("provisional candle counted as authoritative", asset)
			}
		})
	}
}

func TestSnapshotPeriodCheckCancellationAndIndependentOwnership(t *testing.T) {
	f := source()
	m := fixture(t, f)
	view := View{Weeks: 2, Assets: []string{"BTC"}}
	m.Cancel("before-check")
	if _, err := m.CheckSnapshotPeriod(context.Background(), "before-check", view, []int{2}, 0, 500); !errors.Is(err, context.Canceled) || len(f.catalogCalls) != 0 {
		t.Fatal("early cancellation lost", err)
	}
	entered := make(chan struct{})
	f.history = func(ctx context.Context, _ domain.FeedKey, _, _ int64, _ int) ([]domain.Candle, error) {
		close(entered)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.CheckSnapshotPeriod(context.Background(), "checking", view, []int{2}, 0, 500)
		done <- err
	}()
	<-entered
	if _, err := m.ExportSnapshotPeriod(context.Background(), "concurrent-export", view, []int{2}, 0, 1); err == nil {
		t.Fatal("export overlapped an active coverage owner")
	}
	m.Cancel("checking")
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation became a per-asset failure", err)
	}
	f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		return candles(from, to, 100), nil
	}
	if r, err := m.CheckSnapshotPeriod(context.Background(), "after-cancel", view, []int{2}, 0, 500); err != nil || r.EligibleDays != 500 {
		t.Fatal("cancelled owner was not released", r, err)
	}
}
