package comparison

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/rotation"
)

func TestRotationIgnoresVolumeAndReportsOnlyMissingPricesAndMonthlyWait(t *testing.T) {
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
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).Unix()
	missingFrom := time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC).Unix()
	recovered := false
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		bars := candles(from, to, 100)
		observed := bars[:0]
		for i := range bars {
			bars[i].Volume = 3
			if key.Instrument == "USDCUSD" {
				bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 1, 1, 1, 1
			}
			if key.Instrument == "@265" {
				if !recovered && bars[i].Time >= missingFrom {
					continue
				}
				if bars[i].Time > start && bars[i].Time <= start+58*day {
					bars[i].Volume = 0
				} else {
					bars[i].VolumeUnavailable = true
				}
			}
			observed = append(observed, bars[i])
		}
		return observed, ctx.Err()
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
	if slv.ExpectedCloses != 91 || slv.ValidCloses != 74 || slv.Return90d != nil || slv.HistoricalPrice == nil || slv.LatestPrice != nil {
		t.Fatal("lost observed prices or exact coverage", slv)
	}
	badDates := map[int64]bool{}
	for _, issue := range slv.Issues {
		if issue.Stage == "signal" && issue.Blocking {
			if issue.Code != "missing_candle" {
				t.Fatal("volume blocked otherwise usable prices", issue)
			}
			for _, at := range issue.Dates {
				badDates[at] = true
			}
		}
	}
	if len(badDates) != 17 || !badDates[missingFrom] || !badDates[start+90*day] {
		t.Fatal("missing prices lack exact dates", slv.Issues)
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
	// A retry can retrieve newly available prices without requiring volume.
	recovered = true
	config.Mode = "latest"
	result, err = m.AnalyzeRotation(context.Background(), "price-recovery", ids, config)
	if err != nil || !result.SignalReady || result.ReadyAssets != 13 || result.PendingAssets != 0 || result.Recommendation.Action != "BUY" {
		t.Fatal("complete zero/unavailable-volume price history did not recover", result, err)
	}
	for _, asset := range result.Assets {
		if asset.Asset.NativeID == "@265" && (asset.ValidCloses != 91 || asset.Eligibility != "eligible" || asset.Return90d == nil || len(asset.Issues) != 0) {
			t.Fatal(asset)
		}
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

func TestRotationConversionUsesPricesWithoutVolumeAndRejectsBadCloses(t *testing.T) {
	for _, kind := range []string{"zero", "unavailable", "negative", "nonfinite", "invalid-price", "unfinished", "duplicate", "missing"} {
		t.Run(kind, func(t *testing.T) {
			m, f, ids := rotationFixture(t)
			f.items["binance"][0].QuoteAsset = "USDT"
			f.items["coinbase"] = []domain.Instrument{item("USDT", "spot", "USDT-USD", "USD")}
			last := m.opts.Now().Unix()/day*day - day
			base := last - 90*day
			f.history = func(_ context.Context, key domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
				bars := candles(from, to, 100)
				for i := range bars {
					price := 100.0
					if key.Instrument == "USDT-USD" {
						price = 1
						if bars[i].Time == last {
							price = .8
						}
					} else if bars[i].Time >= base {
						price += float64(bars[i].Time-base) / float64(day) / 9
					}
					bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = price, price, price, price
					bars[i].Volume = 0
					bars[i].VolumeUnavailable = kind == "unavailable"
					if kind == "negative" {
						bars[i].Volume = -1
					}
					if kind == "nonfinite" {
						bars[i].Volume = math.NaN()
					}
				}
				if key.Instrument == "USDT-USD" {
					switch kind {
					case "invalid-price":
						bars[len(bars)-1].Close = 0
					case "unfinished":
						bars[len(bars)-1].Closed = false
					case "duplicate":
						bars = append(bars, bars[len(bars)-1])
					case "missing":
						bars = bars[:len(bars)-1]
					}
				}
				return bars, nil
			}
			result, err := m.AnalyzeRotation(context.Background(), "price-fx-"+kind, ids[:1], rotation.DefaultConfig())
			if err != nil {
				t.Fatal(err)
			}
			asset := result.Assets[0]
			if asset.ValidCloses != 91 || asset.HistoricalPrice == nil || asset.LatestPrice == nil {
				t.Fatal("conversion erased usable asset prices", asset)
			}
			if kind == "invalid-price" || kind == "unfinished" || kind == "duplicate" || kind == "missing" {
				if result.SignalReady || result.Recommendation.Action != "ANALYSIS PENDING" || asset.Return90d != nil {
					t.Fatal("invalid conversion prices produced an allocation", result)
				}
				return
			}
			if !result.SignalReady || result.Recommendation.Action != "STAY IN CASH" || asset.Return90d == nil || math.Abs(*asset.Return90d+12) > 1e-9 {
				t.Fatal("volume changed the dated USD-normalized return", result)
			}
			if kind == "negative" || kind == "nonfinite" {
				asset := Asset{FeedKey: &domain.FeedKey{Exchange: "coinbase", Market: "spot", Instrument: "USDT-USD", Timeframe: "1d"}}
				if _, err := m.snapshotHistory(context.Background(), "strict-volume", asset, base, last); err == nil {
					t.Fatal("Rotation relaxed shared Snapshot OHLCV validation")
				}
			}
		})
	}
}
