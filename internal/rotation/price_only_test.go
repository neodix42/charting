package rotation

import (
	"math"
	"reflect"
	"testing"

	"cryptodesk/internal/domain"
)

// Volume is deliberately irrelevant to Rotation, including malformed volume
// values in supplied observations. Shared chart validation remains stricter.
var priceOnlyVolumes = []struct {
	name        string
	value       float64
	unavailable bool
}{
	{"zero", 0, false},
	{"unavailable", 0, true},
	{"negative", -1, false},
	{"non-finite", math.NaN(), true},
	{"infinite", math.Inf(1), false},
}

func TestPriceOnlyCandleValidationIgnoresOnlyVolume(t *testing.T) {
	base := domain.Candle{Time: epoch("2026-11-30T00:00:00Z"), Open: 100, High: 120, Low: 90, Close: 110, Volume: 1, Closed: true, Quality: "authoritative"}
	for _, volume := range priceOnlyVolumes {
		t.Run(volume.name, func(t *testing.T) {
			bar := base
			bar.Volume, bar.VolumeUnavailable = volume.value, volume.unavailable
			if err := ValidatePriceCandle(bar); err != nil {
				t.Fatal("valid prices were rejected because of an unused volume field", err)
			}
			if !(bar.Volume == volume.value || math.IsNaN(bar.Volume) && math.IsNaN(volume.value)) || bar.VolumeUnavailable != volume.unavailable {
				t.Fatal("price validation changed the original observation", bar)
			}
			if volume.value < 0 || math.IsNaN(volume.value) || math.IsInf(volume.value, 0) {
				if err := bar.Validate(); err == nil {
					t.Fatal("Rotation must not relax shared chart candle validation")
				}
			}
		})
	}
	for _, invalid := range []struct {
		name string
		edit func(*domain.Candle)
	}{
		{"negative timestamp", func(bar *domain.Candle) { bar.Time = -1 }},
		{"timestamp outside seconds range", func(bar *domain.Candle) { bar.Time = 32503680001 }},
		{"zero opening price", func(bar *domain.Candle) { bar.Open = 0 }},
		{"non-finite close", func(bar *domain.Candle) { bar.Close = math.NaN() }},
		{"infinite high", func(bar *domain.Candle) { bar.High = math.Inf(1) }},
		{"high below close", func(bar *domain.Candle) { bar.High = 105 }},
		{"low above opening price", func(bar *domain.Candle) { bar.Low = 105 }},
	} {
		t.Run(invalid.name, func(t *testing.T) {
			bar := base
			bar.Volume = 0
			bar.VolumeUnavailable = true
			invalid.edit(&bar)
			if err := ValidatePriceCandle(bar); err == nil {
				t.Fatal("ignoring volume also accepted invalid timestamp or price data", bar)
			}
		})
	}
}

func TestVolumeIndependentLatestReturnRankingAndHold(t *testing.T) {
	now := testNow()
	for _, volume := range priceOnlyVolumes {
		for _, holding := range []string{"CASH", "leader"} {
			t.Run(volume.name+"/"+holding, func(t *testing.T) {
				config := DefaultConfig()
				config.CurrentHolding = holding
				leader := testAsset("leader", now, config.Mode, 100, 180)
				for i := range leader.Bars {
					leader.Bars[i].Volume, leader.Bars[i].VolumeUnavailable = volume.value, volume.unavailable
				}
				result := run(t, []AssetInput{testAsset("other", now, config.Mode, 100, 120), leader}, config, now)
				got := row(result, leader.Asset.ID)
				if !result.SignalReady || result.PendingAssets != 0 || result.ReadyAssets != 2 || got.Eligibility != "eligible" || got.ValidCloses != 91 || got.ExpectedCloses != 91 || got.Rank != 1 || got.Return90d == nil || got.HistoricalPrice == nil || got.LatestPrice == nil {
					t.Fatal("complete price history was not fully eligible", result)
				}
				near(t, *got.Return90d, 80)
				near(t, *got.HistoricalPrice, 100)
				near(t, *got.LatestPrice, 180)
				if result.Recommendation.Instrument == nil || result.Recommendation.Instrument.ID != leader.Asset.ID || result.Recommendation.AllocationPercent != 100 || !result.Portfolio.Available {
					t.Fatal("volume changed the winning allocation", result)
				}
				wantAction := "BUY"
				if holding == leader.Asset.ID {
					wantAction = "HOLD"
					if result.Portfolio.SellingFee != 0 || result.Portfolio.BuyingFee != 0 || result.Portfolio.ValueAfterFees != config.PortfolioValue {
						t.Fatal("holding the price leader introduced fees", result.Portfolio)
					}
				}
				if result.Recommendation.Action != wantAction || findIssue(result.Issues, "signal", "zero_volume") != nil || findIssue(result.Issues, "signal", "unavailable_volume") != nil {
					t.Fatal(result.Recommendation, result.Issues)
				}
			})
		}
	}
}

func TestPriceOnlyMissingClosesRemainPendingWithoutVolumeDiagnostics(t *testing.T) {
	now := epoch("2026-12-01T12:00:00Z")
	config := DefaultConfig()
	bounds, _ := SignalBounds(now, config.Mode)
	asset := testAsset("SLV", now, config.Mode, 100, 180)
	missingDates := []int64{}
	retained := []domain.Candle{}
	zeroCount := 0
	for _, bar := range asset.Bars {
		if bar.Time >= bounds.SignalEnd-16*Day && bar.Time <= bounds.SignalEnd {
			missingDates = append(missingDates, bar.Time)
			continue
		}
		if bar.Time >= bounds.SignalStart && bar.Time <= bounds.SignalEnd && zeroCount < 58 {
			bar.Volume = 0
			bar.VolumeUnavailable = zeroCount%2 == 0
			zeroCount++
		}
		retained = append(retained, bar)
	}
	asset.Bars = retained
	result := run(t, []AssetInput{asset}, config, now)
	got := row(result, asset.Asset.ID)
	if len(missingDates) != 17 || zeroCount != 58 || got.ExpectedCloses != 91 || got.ValidCloses != 74 || got.Eligibility != "pending" || got.Return90d != nil || result.Recommendation.Action != "ANALYSIS PENDING" {
		t.Fatal("missing prices and unused volume were not distinguished", got, result.Recommendation)
	}
	missing := findIssue(got.Issues, "signal", "missing_candle")
	if missing == nil || missing.Count != 17 || !reflect.DeepEqual(missing.Dates, missingDates) || findIssue(got.Issues, "signal", "zero_volume") != nil || findIssue(got.Issues, "signal", "unavailable_volume") != nil {
		t.Fatal("volume produced a blocker or genuine missing closes disappeared", got.Issues)
	}
}

func TestVolumeIndependentMonthlyExecutionAndEstimate(t *testing.T) {
	now := testNow()
	config := DefaultConfig()
	config.Mode = "monthly"
	bounds, _ := SignalBounds(now, config.Mode)
	for _, volume := range priceOnlyVolumes {
		t.Run(volume.name, func(t *testing.T) {
			asset := testAsset("leader", now, config.Mode, 100, 120)
			editBar(&asset, bounds.ExecutionTime, func(bar *domain.Candle) {
				bar.Open, bar.High, bar.Low, bar.Close = 300, 300, 300, 300
				bar.Volume, bar.VolumeUnavailable = volume.value, volume.unavailable
			})
			result := run(t, []AssetInput{asset}, config, now)
			got := result.Assets[0]
			if !result.SignalReady || !result.ExecutionReady || result.Recommendation.Action != "BUY" || got.ExecutionPrice == nil || got.EstimatedUSDPrice == nil || !result.Portfolio.Available || result.Portfolio.PurchasePrice == nil {
				t.Fatal("monthly execution required unused volume", result)
			}
			near(t, *got.Return90d, 20)
			near(t, *got.ExecutionPrice, 300)
			near(t, *result.Portfolio.PurchasePrice, 300)
			if result.Portfolio.PurchasedUnits <= 0 {
				t.Fatal(result.Portfolio)
			}
		})
	}
	asset := testAsset("leader", now, config.Mode, 100, 120)
	editBar(&asset, bounds.ExecutionTime, func(bar *domain.Candle) { bar.Close = 0; bar.Volume = 0; bar.VolumeUnavailable = true })
	result := run(t, []AssetInput{asset}, config, now)
	if !result.SignalReady || result.Recommendation.Action != "ANALYSIS PENDING" || result.Assets[0].ExecutionPrice != nil || result.Portfolio.Available {
		t.Fatal("ignoring volume allowed an invalid monthly execution price", result)
	}
}

func TestVolumeIndependentCompletedStopExit(t *testing.T) {
	now := testNow()
	for _, volume := range priceOnlyVolumes {
		t.Run(volume.name, func(t *testing.T) {
			config := stopConfig(now)
			config.StopTriggeredTime = config.EquityTime - Day
			held := testAsset("held", now, config.Mode, 100, 120)
			editBar(&held, config.EquityTime, func(bar *domain.Candle) { bar.Volume, bar.VolumeUnavailable = volume.value, volume.unavailable })
			result := run(t, []AssetInput{held, testAsset("leader", now, config.Mode, 100, 200)}, config, now)
			if !result.Stop.Evaluated || !result.Stop.Triggered || !result.Stop.ExitReady || !result.ExecutionReady || result.Stop.ExitTime != config.EquityTime || result.Recommendation.Action != "SELL TO CASH" || result.Recommendation.Instrument != nil || !result.Portfolio.Available {
				t.Fatal("a completed stop exit incorrectly required volume", result)
			}
			near(t, result.Portfolio.GrossSaleProceeds, 7000)
			near(t, result.Portfolio.SellingFee, 7)
			near(t, result.Portfolio.ValueAfterFees, 6993)
		})
	}
	config := stopConfig(now)
	config.StopTriggeredTime = config.EquityTime - Day
	held := testAsset("held", now, config.Mode, 100, 120)
	editBar(&held, config.EquityTime, func(bar *domain.Candle) { bar.Close = 0; bar.Volume = 0; bar.VolumeUnavailable = true })
	result := run(t, []AssetInput{held}, config, now)
	if !result.Stop.Triggered || result.Stop.ExitReady || result.ExecutionReady || result.Recommendation.Action != "SELL TO CASH" || result.Portfolio.Available {
		t.Fatal("ignoring volume made an invalid stop exit executable", result)
	}
}
