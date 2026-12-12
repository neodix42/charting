package comparison

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"cryptodesk/internal/domain"
)

func TestPercentageShiftUsesLaggedMonthlySignal(t *testing.T) {
	times := percentageShiftTimes(2026)
	end := times[11]
	if got := time.Unix(end, 0).UTC().Format("2006-01-02"); got != "2026-11-29" {
		t.Fatalf("December 1 uses November 29 candle, got %s", got)
	}
	start := end - 90*day
	bars := candles(start, end+day, 1.9252)
	for i := range bars {
		bars[i].Volume = 1
	}
	bars[len(bars)-1].Open = 2.961
	bars[len(bars)-1].High = 2.961
	bars[len(bars)-1].Low = 2.961
	bars[len(bars)-1].Close = 2.961
	bars = append(bars, domain.Candle{Time: end + day, Open: 3.1452, High: 3.1452, Low: 3.1452, Close: 3.1452, Volume: 1, Closed: true, Quality: "authoritative"})
	p := percentageShiftPoints(times, 90, end+2*day, bars)[11]
	if p.Close == nil || *p.Close != 2.961 || p.Pct == nil || math.Abs(*p.Pct-53.80220236858508) > 1e-10 {
		t.Fatalf("wrong signal: %+v", p)
	}
	if p := percentageShiftPoints(times, 90, end+day, bars)[11]; p.Pct != nil || p.Close != nil {
		t.Fatal("future review was shown")
	}
	for _, kind := range []string{"gap", "duplicate", "unfinished", "approximate", "zero-volume", "unknown-volume", "synthetic"} {
		t.Run(kind, func(t *testing.T) {
			altered := append([]domain.Candle(nil), bars...)
			switch kind {
			case "gap":
				altered = append(altered[:12], altered[13:]...)
			case "duplicate":
				altered = append(altered, altered[12])
			case "unfinished":
				altered[12].Closed = false
			case "approximate":
				altered[12].Approximate = true
			case "zero-volume":
				altered[12].Volume = 0
			case "unknown-volume":
				altered[12].VolumeUnavailable = true
			case "synthetic":
				altered[12].Synthetic = true
			}
			p := percentageShiftPoints(times, 90, end+2*day, altered)[11]
			if p.Pct != nil || p.Close == nil || *p.Close != 2.961 {
				t.Fatalf("missing history must not produce momentum or hide the verified signal close: %+v", p)
			}
		})
	}
}

func TestPercentageShiftExactMarketsAndVisibleHistoryErrors(t *testing.T) {
	f := source()
	f.items["hyperliquid"] = append(f.items["hyperliquid"], item("NEAR", "perpetual", "NEAR", "USDC"))
	f.items["binance"] = append(f.items["binance"], item("QNT", "spot", "QNTUSDT", "USDT"), item("NEAR", "spot", "NEARUSDT", "USDT"), item("XRP", "spot", "XRPUSDT", "USDT"), item("BTC", "spot", "BTCUSDT", "USDT"))
	f.items["coinbase"] = []domain.Instrument{item("TON", "spot", "TON-USD", "USD")}
	f.history = func(_ context.Context, key domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		if key.Instrument == "XRPUSDT" {
			return nil, errors.New("fixture history unavailable")
		}
		bars := candles(from, to, 100)
		for i := range bars {
			bars[i].Volume = 1
		}
		return bars, nil
	}
	m := fixture(t, f)
	rows, err := m.PercentageDailyShift(context.Background(), "shift-test", 2026, 90, 100)
	if err != nil || len(rows) != 4 || len(f.historyCalls) != 4 {
		t.Fatalf("wrong universe: %d rows, %v", len(rows), err)
	}
	for _, row := range rows {
		if len(row.Points) != 12 || row.Points[11].Pct != nil {
			t.Fatalf("missing months or future December data for %s", row.Asset.Symbol)
		}
		if row.Rank != slices.Index(percentageShiftSymbols, row.Asset.Symbol)+1 {
			t.Fatalf("wrong retained rank for %s: %d", row.Asset.Symbol, row.Rank)
		}
		switch row.Asset.Symbol {
		case "NEAR":
			if row.Asset.ID != MarketID("hyperliquid", "perpetual", "NEAR") || row.Points[0].Pct == nil {
				t.Fatalf("NEAR source/signal: %+v", row)
			}
		case "QNT":
			if row.Asset.ID != MarketID("binance", "spot", "QNTUSDT") || row.Points[0].Pct == nil {
				t.Fatalf("QNT source/signal: %+v", row)
			}
		case "TON":
			if row.Asset.ID != MarketID("coinbase", "spot", "TON-USD") || row.Points[0].Pct == nil {
				t.Fatalf("TON source/signal: %+v", row)
			}
		case "XRP":
			if row.Error != "fixture history unavailable" || row.Points[0].Pct != nil {
				t.Fatalf("history failure was hidden or produced a signal: %+v", row)
			}
		default:
			t.Fatalf("unresolved market was returned: %+v", row)
		}
	}
}

func TestPercentageShiftUniverseIncludesOnlyRequestedRankRange(t *testing.T) {
	if len(percentageShiftSymbols) != 100 {
		t.Fatalf("wrong preset size: %d", len(percentageShiftSymbols))
	}
	seen := map[string]bool{}
	for _, symbol := range percentageShiftSymbols {
		if !validBase(symbol) || seen[symbol] {
			t.Fatalf("invalid or duplicate universe symbol %q", symbol)
		}
		seen[symbol] = true
	}
	f := source()
	for _, rank := range []int{29, 30, 31, 49, 50, 51, 99, 100} {
		symbol := percentageShiftSymbols[rank-1]
		if symbol == "BEAM" {
			symbol = "BEAMX"
		}
		f.items["binance"] = append(f.items["binance"], item(symbol, "spot", symbol+"USDT", "USDT"))
	}
	m := fixture(t, f)
	for _, tc := range []struct {
		limit int
		want  []int
	}{
		{0, []int{29, 30}},
		{30, []int{29, 30}},
		{50, []int{29, 30, 31, 49, 50}},
		{100, []int{29, 30, 31, 49, 50, 51, 99, 100}},
	} {
		rows, err := m.PercentageDailyShift(context.Background(), fmt.Sprintf("shift-limit-%d", tc.limit), 2026, 90, tc.limit)
		var ranks []int
		for _, row := range rows {
			ranks = append(ranks, row.Rank)
		}
		if err != nil || !slices.Equal(ranks, tc.want) {
			t.Fatalf("limit %d returned ranks %v, error %v", tc.limit, ranks, err)
		}
	}
	if _, err := m.PercentageDailyShift(context.Background(), "invalid-shift-limit", 2026, 90, 40); err == nil {
		t.Fatal("unsupported preset was accepted")
	}
}

func TestPercentageShiftRejectsCollidingTickersAndKeepsVerifiedNativeQuotes(t *testing.T) {
	f := source()
	f.items["binance"] = []domain.Instrument{
		item("BEAM", "spot", "BEAMUSDT", "USDT"),
		item("BEAMX", "spot", "BEAMXUSDC", "USDC"),
		item("LIT", "spot", "LITUSDT", "USDT"),
		item("BTT", "spot", "BTTUSDT", "USDT"),
	}
	f.items["coinbase"] = []domain.Instrument{item("LIGHTER", "spot", "LIGHTER-USD", "USD")}
	m := fixture(t, f)
	rows, err := m.PercentageDailyShift(context.Background(), "shift-verified-aliases", 2026, 90, 100)
	if err != nil || len(rows) != 2 {
		t.Fatalf("colliding tickers added unsupported rows: %v, %v", rows, err)
	}
	for i, want := range []struct{ symbol, exchange, nativeID, quote string }{
		{"LIT", "coinbase", "LIGHTER-USD", "USD"},
		{"BEAM", "binance", "BEAMXUSDC", "USDC"},
	} {
		asset := rows[i].Asset
		if asset.Symbol != want.symbol || asset.Exchange != want.exchange || asset.NativeID != want.nativeID || asset.QuoteAsset != want.quote {
			t.Fatalf("expected verified shifted market %+v, got %+v", want, asset)
		}
	}
}

func TestPercentageShiftLatestUsesCompletedDayAndFixedLookback(t *testing.T) {
	f := source()
	f.items["coinbase"] = []domain.Instrument{item("BTC", "spot", "BTC-USD", "USD")}
	m := fixture(t, f)
	today := m.opts.Now().UTC().Truncate(24 * time.Hour).Unix()
	latest := today - day
	priceAt := func(at int64) float64 { return 1000 + float64((at-latest)/day) }
	f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		if to != today {
			t.Errorf("shared request end = %d, want exclusive UTC midnight %d", to, today)
		}
		bars := candles(from, to+day, 0)
		for i := range bars {
			v := priceAt(bars[i].Time)
			bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close, bars[i].Volume = v, v, v, v, 1
		}
		return bars, nil
	}
	for _, lookback := range []int{30, 7} {
		rows, err := m.PercentageDailyShift(context.Background(), fmt.Sprintf("latest-lookback-%d", lookback), 2026, lookback, 30)
		if err != nil || len(rows) != 1 || len(f.historyCalls) != 1 {
			t.Fatalf("expected one cached shared history read, rows = %d, calls = %d, error = %v", len(rows), len(f.historyCalls), err)
		}
		point := rows[0].Latest
		want := (priceAt(latest)/priceAt(latest-90*day) - 1) * 100
		if point == nil || point.Time != latest || point.Close == nil || *point.Close != priceAt(latest) || point.Pct == nil || math.Abs(*point.Pct-want) > 1e-10 {
			t.Fatalf("latest at month lookback %d = %+v, want close %g and percent %g", lookback, point, priceAt(latest), want)
		}
	}
}

func TestPercentageShiftLatestDoesNotReadGapOrHideIndependentFailures(t *testing.T) {
	for _, failed := range []string{"historical", "latest", "latest gap"} {
		t.Run(failed, func(t *testing.T) {
			f := source()
			f.items["coinbase"] = []domain.Instrument{item("BTC", "spot", "BTC-USD", "USD")}
			m := fixture(t, f)
			latest := m.opts.Now().UTC().Truncate(24*time.Hour).Unix() - day
			f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
				recent := from == latest-90*day
				if recent && to != latest+day || !recent && to != time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC).Unix() {
					t.Errorf("unexpected history window %d–%d", from, to)
				}
				if recent && failed == "latest" || !recent && failed == "historical" {
					return nil, errors.New(failed + " data unavailable")
				}
				bars := candles(from, to, 100)
				for i := range bars {
					bars[i].Volume = 1
				}
				if recent && failed == "latest gap" {
					bars[5].VolumeUnavailable = true
				}
				return bars, nil
			}
			rows, err := m.PercentageDailyShift(context.Background(), "latest-with-older-year", 2022, 90, 30)
			if err != nil || len(rows) != 1 || len(f.historyCalls) != 2 {
				t.Fatalf("expected two bounded independent reads, rows = %d, calls = %d, error = %v", len(rows), len(f.historyCalls), err)
			}
			row := rows[0]
			if failed != "historical" {
				yearEnd := time.Date(2022, 12, 31, 0, 0, 0, 0, time.UTC).Unix()
				first := percentageShiftTimes(2022)[0] - 90*day
				wantClose := 100 + float64((yearEnd-first)/day)*10
				if !slices.ContainsFunc(row.StrategyCloses, func(close StrategyClose) bool { return close.Time == yearEnd && close.Close == wantClose }) {
					t.Fatal("missing authoritative year-end execution/valuation close")
				}
			}
			if (row.Error != "") != (failed == "historical") || (row.Points[11].Pct == nil) != (failed == "historical") {
				t.Fatalf("monthly data status = %q, %+v", row.Error, row.Points[11])
			}
			if (row.LatestError != "") != (failed == "latest") || row.Latest == nil || row.Latest.Time != latest || (row.Latest.Close == nil) != (failed == "latest") || (row.Latest.Pct != nil) != (failed == "historical") {
				t.Fatalf("latest data status = %q, %+v", row.LatestError, row.Latest)
			}
		})
	}
}
