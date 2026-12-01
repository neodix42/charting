package comparison

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/rotation"
)

func TestRotationReportsBadVolumeDatesAndMonthlyWaitThroughProductionRetrieval(t *testing.T) {
	f := source()
	f.items["hyperliquid"] = nil
	ids := []string{}
	for i, name := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "SLV"} {
		native := fmt.Sprintf("@%d", 100+i)
		if name == "SLV" {
			native = "@265"
		}
		f.items["hyperliquid"] = append(f.items["hyperliquid"], item(name, "spot", native, "USDC"))
		ids = append(ids, MarketID("hyperliquid", "spot", native))
	}
	f.items["binance"] = []domain.Instrument{item("USDC", "spot", "USDCUSD", "USD")}
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	m := NewWithOptions(Options{Profile: t.TempDir(), Source: f, Now: func() time.Time { return now }})
	defer m.Close()
	bad1 := time.Date(2026, 9, 14, 0, 0, 0, 0, time.UTC).Unix()
	bad2 := time.Date(2026, 10, 7, 0, 0, 0, 0, time.UTC).Unix()
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		bars := candles(from, to, 100)
		for i := range bars {
			bars[i].Volume = 3
			if key.Instrument == "USDCUSD" {
				bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 1, 1, 1, 1
			}
			if key.Instrument == "@265" && bars[i].Time == bad1 {
				bars[i].Volume = 0
			}
			if key.Instrument == "@265" && bars[i].Time == bad2 {
				bars[i].VolumeUnavailable = true
			}
		}
		return bars, ctx.Err()
	}
	config := rotation.DefaultConfig()
	config.Mode = "monthly"
	result, err := m.AnalyzeRotation(context.Background(), "diagnostics-volumes", ids, config)
	if err != nil {
		t.Fatal(err)
	}
	if result.Recommendation.Action != "ANALYSIS PENDING" || result.SignalReady || result.ReadyAssets != 12 || result.PendingAssets != 1 {
		t.Fatal("unclear or incorrect readiness", result)
	}
	var slv rotation.AssetMomentumResult
	for _, row := range result.Assets {
		if row.Asset.Symbol == "SLV" {
			slv = row
		}
	}
	if slv.ExpectedCloses != 91 || slv.ValidCloses != 89 || slv.Return90d != nil || slv.HistoricalPrice == nil || slv.LatestPrice == nil {
		t.Fatal("lost observed prices or exact coverage", slv)
	}
	badDates := map[int64]bool{}
	for _, issue := range slv.Issues {
		if issue.Stage == "signal" && issue.Blocking {
			for _, at := range issue.Dates {
				badDates[at] = true
			}
		}
	}
	if !badDates[bad1] || !badDates[bad2] {
		t.Fatal("unusable volumes lack exact dates", slv.Issues)
	}
	wait := false
	for _, issue := range result.Issues {
		if issue.Stage == "execution" && issue.AvailableAt == time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC).Unix() {
			wait = true
		}
	}
	if !wait {
		t.Fatal("unfinished monthly execution was hidden by another signal failure", result.Issues)
	}
}

func TestRotationDiagnosticsRetainObservationsButSnapshotValidationStaysStrict(t *testing.T) {
	for _, kind := range []string{"invalid", "duplicate", "provisional"} {
		t.Run(kind, func(t *testing.T) {
			m, f, ids := rotationFixture(t)
			read := f.history
			last := m.opts.Now().Unix()/day*day - day
			bad := last - 5*day
			f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, n int) ([]domain.Candle, error) {
				bars, e := read(ctx, key, from, to, n)
				for i := range bars {
					if bars[i].Time == bad {
						switch kind {
						case "invalid":
							bars[i].Close = 0
						case "duplicate":
							bars = append(bars, bars[i])
						case "provisional":
							bars[i].Closed = false
						}
					}
				}
				return bars, e
			}
			result, err := m.AnalyzeRotation(context.Background(), "diagnostics-"+kind, ids[:1], rotation.DefaultConfig())
			if err != nil {
				t.Fatal(err)
			}
			row := result.Assets[0]
			if row.Eligibility != "pending" || row.HistoricalPrice == nil || row.LatestPrice == nil {
				t.Fatal("valid endpoints erased by a bad interior candle", row)
			}
			found := false
			for _, issue := range row.Issues {
				for _, at := range issue.Dates {
					found = found || at == bad
				}
			}
			if !found {
				t.Fatal("bad candle date lost in shared retrieval", row.Issues)
			}
			asset := Asset{FeedKey: &domain.FeedKey{Exchange: "binance", Market: "spot", Instrument: "ONEUSD", Timeframe: "1d"}}
			closed, e := m.snapshotHistory(context.Background(), "strict", asset, last-90*day, last)
			if kind == "provisional" {
				if e != nil || len(closed) != 90 {
					t.Fatal("strict snapshot promoted provisional data", len(closed), e)
				}
			} else if e == nil {
				t.Fatal("snapshot/export validation was relaxed")
			}
		})
	}
}

func TestRotationFXFailureNamesSourceWithoutErasingAssetPriceHistory(t *testing.T) {
	m, f, ids := rotationFixture(t)
	f.items["binance"][0].QuoteAsset = "USDT"
	f.items["coinbase"] = []domain.Instrument{item("USDT", "spot", "USDT-USD", "USD")}
	read := f.history
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, n int) ([]domain.Candle, error) {
		if key.Instrument == "USDT-USD" {
			return nil, errors.New("explicit FX API outage")
		}
		return read(ctx, key, from, to, n)
	}
	result, err := m.AnalyzeRotation(context.Background(), "fx-diagnostics", ids[:1], rotation.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	row := result.Assets[0]
	if row.HistoricalPrice == nil || row.LatestPrice == nil || row.ValidCloses != 91 {
		t.Fatal("FX failure erased genuine asset closes", row)
	}
	matched := false
	for _, issue := range row.Issues {
		if issue.Code == "currency_conversion_failed" && strings.Contains(issue.Message, "coinbase USDT-USD") && issue.FromTime == result.SignalStart && issue.ToTime == result.SignalEnd {
			matched = true
		}
	}
	if !matched {
		t.Fatal("FX source/range lost", row.Issues)
	}
}
