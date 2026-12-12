package comparison

import (
	"context"
	"math"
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

func TestPercentageShiftTop30AndExactMarkets(t *testing.T) {
	f := source()
	f.items["hyperliquid"] = append(f.items["hyperliquid"], item("NEAR", "perpetual", "NEAR", "USDC"))
	f.items["binance"] = append(f.items["binance"], item("QNT", "spot", "QNTUSDT", "USDT"), item("NEAR", "spot", "NEARUSDT", "USDT"))
	f.history = func(_ context.Context, _ domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		bars := candles(from, to, 100)
		for i := range bars {
			bars[i].Volume = 1
		}
		return bars, nil
	}
	m := fixture(t, f)
	rows, err := m.PercentageDailyShift(context.Background(), "shift-test", 2026, 90)
	if err != nil || len(rows) != 30 {
		t.Fatalf("wrong universe: %d rows, %v", len(rows), err)
	}
	for _, row := range rows {
		if len(row.Points) != 12 || row.Points[11].Pct != nil {
			t.Fatalf("missing months or future December data for %s", row.Asset.Symbol)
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
		case "WBT":
			if row.Error == "" || row.Points[0].Pct != nil {
				t.Fatal("missing market must stay unresolved")
			}
		case "USDT", "USDC", "DAI":
			t.Fatal("stablecoin in the preset")
		}
	}
}
