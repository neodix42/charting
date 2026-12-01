package comparison

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"cryptodesk/internal/domain"
)

func TestCompletedDailyPagesSurviveMinuteExpiryWhileFailedPeersRetry(t *testing.T) {
	f := source()
	now := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	counts := map[string]int{}
	var mu sync.Mutex
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		mu.Lock()
		counts[key.Instrument]++
		mu.Unlock()
		if key.Instrument == "ETH" {
			return nil, errors.New("Explicit temporary history outage")
		}
		return candles(from, to, 100), ctx.Err()
	}
	m := NewWithOptions(Options{Profile: t.TempDir(), Source: f, Now: func() time.Time { return now }})
	defer m.Close()
	view := View{Weeks: 4, Assets: []string{"BTC", "ETH"}}
	first, err := m.DailyChanges(context.Background(), "first", view)
	if err != nil || first.Series[0].Error != "" || first.Series[1].Error == "" {
		t.Fatal(first, err)
	}
	now = now.Add(2 * time.Hour)
	second, err := m.DailyChanges(context.Background(), "second", view)
	if err != nil || second.Series[0].Error != "" || second.Series[1].Error == "" {
		t.Fatal(second, err)
	}
	if counts["BTC"] != 1 || counts["ETH"] != 2 {
		t.Fatal("complete pages expired or a failed source was memoized", counts)
	}
	if first.BaselineTime != second.BaselineTime || first.Series[0].Points[0].Close == second.Series[0].Points[0].Close {
		t.Fatal("cached snapshot lost date or independent value ownership")
	}
	// A new UTC daily endpoint is a different query and must fill the new day.
	now = now.Add(24 * time.Hour)
	third, err := m.DailyChanges(context.Background(), "next-day", view)
	if err != nil || third.LastClosedTime != second.LastClosedTime+day || counts["BTC"] != 2 || counts["ETH"] != 3 {
		t.Fatal("new completed day was not read", third, err, counts)
	}
}

func TestSnapshotHistoryReusesCompletedSupersetAfterHoursButNotMissingDays(t *testing.T) {
	f := source()
	now := time.Date(2026, 11, 25, 1, 0, 0, 0, time.UTC)
	m := NewWithOptions(Options{Profile: t.TempDir(), Source: f, Now: func() time.Time { return now }})
	defer m.Close()
	view := View{Weeks: 12, Assets: []string{"BTC"}}
	result, err := m.DailyChanges(context.Background(), "wide", view)
	if err != nil {
		t.Fatal(err)
	}
	asset := result.Series[0].Asset
	now = now.Add(2 * time.Hour)
	bars, err := m.snapshotHistory(context.Background(), "reuse-subset", asset, result.LastClosedTime-14*day, result.LastClosedTime)
	if err != nil || len(bars) != 15 || len(f.historyCalls) != 1 {
		t.Fatal("closed daily superset was downloaded again", len(bars), err, f.historyCalls)
	}
	// Incomplete responses never entered the page map and must remain retryable.
	read := f.history
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, n int) ([]domain.Candle, error) {
		rows, e := read(ctx, key, from, to, n)
		if len(rows) > 2 {
			rows = rows[1:]
		}
		return rows, e
	}
	missingFrom := result.BaselineTime - 10*day
	for i := 0; i < 2; i++ {
		if _, err := m.snapshotHistory(context.Background(), "missing", asset, missingFrom, result.BaselineTime-day); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.historyCalls) != 3 {
		t.Fatal("missing daily ranges were cached as complete", f.historyCalls)
	}
}
