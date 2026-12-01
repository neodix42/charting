package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"cryptodesk/internal/candlestorage"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
	"cryptodesk/internal/market"
)

type chartRetentionAdapter struct {
	bars    []domain.Candle
	updates chan []domain.Candle
	reads   atomic.Int32
}

func (a *chartRetentionAdapter) Instruments(context.Context) ([]domain.Instrument, error) {
	return nil, nil
}
func (a *chartRetentionAdapter) History(context.Context, domain.FeedKey, int64, int64, int) ([]domain.Candle, error) {
	a.reads.Add(1)
	return append([]domain.Candle(nil), a.bars...), nil
}
func (a *chartRetentionAdapter) Stream(ctx context.Context, _ domain.FeedKey, emit func([]domain.Candle, domain.Health)) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case bars := <-a.updates:
			emit(bars, domain.Health{State: "live"})
		}
	}
}

func TestChartLatestDownloadedAndDevelopingCandlesSurviveNormalAppRestartWithArchiveDisabled(t *testing.T) {
	profile := t.TempDir()
	key := domain.FeedKey{Exchange: "binance", Market: "spot", Instrument: "BTCUSDT", Timeframe: "1m"}
	now := time.Now().Unix() / 60 * 60
	closed := domain.Candle{Time: now - 60, Open: 100, High: 105, Low: 99, Close: 104, Volume: 2, Closed: true, Quality: "authoritative"}
	partial := domain.Candle{Time: now, Open: 104, High: 107, Low: 102, Close: 106, Volume: 1, Closed: false, Quality: "provisional"}
	adapter := &chartRetentionAdapter{bars: []domain.Candle{closed, partial}, updates: make(chan []domain.Candle, 1)}
	optional := candlestorage.New(profile, nil)
	retained := candlestorage.NewRetention(profile, nil, false)
	cache := chartCandleCache{manager: optional, retained: retained}
	feeds := market.New(market.Options{Cache: cache, Factory: func(string) (exchange.Adapter, error) { return adapter, nil }})
	a := &App{market: feeds, candles: optional, retainedCandles: retained}
	t.Cleanup(func() { a.shutdown(context.Background()) })
	if _, err := feeds.HistorySnapshot(context.Background(), "download", key, now-60, now+60, 2); err != nil {
		t.Fatal(err)
	}
	lease, err := feeds.Attach("chart", 1, key, 0, 0)
	if err != nil || !reflect.DeepEqual(lease.Bars, adapter.bars) {
		t.Fatal("downloaded rows not retained with archive disabled", lease, err)
	}
	partial.Close = 106.987654321
	adapter.updates <- []domain.Candle{partial}
	deadline := time.Now().Add(time.Second)
	for {
		snapshot, e := feeds.Snapshot(lease.LeaseID)
		if e != nil {
			t.Fatal(e)
		}
		if len(snapshot.Bars) == 2 && snapshot.Bars[1].Close == partial.Close {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("latest update not accepted")
		}
		time.Sleep(time.Millisecond)
	}
	a.shutdown(context.Background())
	if _, err := os.Stat(filepath.Join(profile, "candle-storage.json")); !os.IsNotExist(err) {
		t.Fatal("automatic history modified archive preference", err)
	}
	optional = candlestorage.New(profile, nil)
	retained = candlestorage.NewRetention(profile, nil, true)
	cache = chartCandleCache{manager: optional, retained: retained}
	adapter = &chartRetentionAdapter{updates: make(chan []domain.Candle)}
	feeds = market.New(market.Options{Cache: cache, Factory: func(string) (exchange.Adapter, error) { return adapter, nil }})
	a = &App{market: feeds, candles: optional, retainedCandles: retained}
	lease, err = feeds.Attach("chart-restored", 1, key, 0, 0)
	if err != nil || !reflect.DeepEqual(lease.Bars, []domain.Candle{closed, partial}) {
		t.Fatal("restart lost latest data or changed historical OHLCV", lease, err)
	}
	if adapter.reads.Load() != 0 || lease.Bars[1].Closed || lease.Bars[1].Quality != "provisional" {
		t.Fatal("restoration downloaded or fabricated a closed candle", lease)
	}
	other := key
	other.Exchange = "bybit"
	if bars, e := cache.Range(other, 0, 0, 100); e != nil || len(bars) != 0 {
		t.Fatal("mixed provider snapshots", bars, e)
	}
	info, e := optional.Info()
	if e != nil || info.Enabled {
		t.Fatal("optional archive preference changed", info, e)
	}
}

func TestChartRetentionFailureIsVisibleAndDoesNotReplaceUnrecognizedData(t *testing.T) {
	profile := t.TempDir()
	directory := filepath.Join(profile, "chart-history")
	if err := os.Mkdir(directory, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "candles.sqlite3")
	original := []byte("unrecognized existing file")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	retained := candlestorage.NewRetention(profile, nil, true)
	defer retained.Close()
	cache := chartCandleCache{retained: retained}
	_, err := cache.Range(domain.FeedKey{Exchange: "coinbase", Market: "spot", Instrument: "BTC-USD", Timeframe: "1d"}, 0, 0, 10)
	if err == nil {
		t.Fatal("failed cache silently became an empty cache")
	}
	after, e := os.ReadFile(path)
	if e != nil || !reflect.DeepEqual(after, original) {
		t.Fatal("unrecognized cache replaced", e)
	}
}

func TestChartRetentionWaitCanBeCancelledDuringStartup(t *testing.T) {
	profile := t.TempDir()
	retained := candlestorage.NewRetention(profile, nil, true)
	defer retained.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	cache := chartCandleCache{retained: retained, ctx: ctx}
	// Even an already-complete restore cannot start work after cancellation.
	done := make(chan error, 1)
	go func() {
		_, err := cache.Range(domain.FeedKey{Exchange: "binance", Market: "spot", Instrument: "BTCUSDT", Timeframe: "1m"}, 0, 0, 100)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cache startup ignored cancellation")
	}
}

func TestAutomaticLatestCandleBeatsStaleArchiveWithoutReopeningClosedBars(t *testing.T) {
	base := domain.Candle{Time: 1700000040, Open: 100, High: 110, Low: 90, Close: 101, Volume: 2, Quality: "authoritative"}
	for _, kind := range []string{"native-close", "latest-partial", "stale-partial", "closed-correction"} {
		t.Run(kind, func(t *testing.T) {
			old, newer := base, base
			newer.Close = 105
			wantNew := true
			switch kind {
			case "native-close":
				newer.Closed = true
				newer.Quality = "live"
			case "latest-partial":
				newer.Quality = "provisional"
			case "stale-partial":
				old.Closed = true
				wantNew = false
			case "closed-correction":
				old.Closed = true
				newer.Closed = true
			}
			got := mergeChartCandles([]domain.Candle{old}, []domain.Candle{newer}, 100)
			want := old
			if wantNew {
				want = newer
			}
			if !reflect.DeepEqual(got, []domain.Candle{want}) {
				t.Fatal("archive masked the latest accepted candle", got, want)
			}
		})
	}
}
