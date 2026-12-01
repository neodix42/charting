package comparison

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/rotation"
)

func rotationFixture(t *testing.T) (*Manager, *fakeSource, []string) {
	t.Helper()
	f := source()
	f.items["hyperliquid"] = nil
	f.items["binance"] = []domain.Instrument{item("ONE", "spot", "ONEUSD", "USD"), item("TWO", "spot", "TWOUSD", "USD")}
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
		bars := candles(from, to, 100)
		for i := range bars {
			bars[i].Volume = 5
		}
		return bars, ctx.Err()
	}
	return fixture(t, f), f, []string{MarketID("binance", "spot", "ONEUSD"), MarketID("binance", "spot", "TWOUSD")}
}

func TestRotationUsesExactDailySourcesAndReusesExistingCache(t *testing.T) {
	m, f, ids := rotationFixture(t)
	config := rotation.DefaultConfig()
	result, err := m.AnalyzeRotation(context.Background(), "rotation-a", ids, config)
	if err != nil || result.Recommendation.Action != "BUY" || len(result.Assets) != 2 {
		t.Fatal(result, err)
	}
	if result.Assets[0].Asset.ID != ids[0] || result.Assets[1].Rank != 2 {
		t.Fatal("tie lost configured order", result.Assets)
	}
	if result.SignalEnd-result.SignalStart != 90*day {
		t.Fatal("not calendar days")
	}
	if result.Assets[0].StartTime != result.SignalStart || result.Assets[0].EndTime != result.SignalEnd {
		t.Fatal("changed cutoff")
	}
	if !result.Portfolio.Available {
		t.Fatal(result.Portfolio)
	}
	if len(f.historyCalls) != 2 {
		t.Fatal("unexpected reads", f.historyCalls)
	}
	for _, key := range f.historyCalls {
		if key.Timeframe != "1d" || key.Exchange != "binance" {
			t.Fatal("source switched", key)
		}
	}
	config.CurrentHolding = ids[0]
	result, err = m.AnalyzeRotation(context.Background(), "rotation-repeat", ids, config)
	if err != nil || result.Recommendation.Action != "HOLD" || result.Portfolio.SellingFee != 0 || result.Portfolio.BuyingFee != 0 || len(f.historyCalls) != 2 {
		t.Fatal("repeat lost cache or charged HOLD", result, err, f.historyCalls)
	}
	progress := m.RotationProgress("rotation-repeat")
	if progress.Completed != 2 || progress.Total != 2 {
		t.Fatal(progress)
	}
}

func TestRotationConvertsDatedQuotesWithoutAssumingStablecoinParity(t *testing.T) {
	m, f, ids := rotationFixture(t)
	f.items["binance"][0].QuoteAsset = "USDT"
	f.items["coinbase"] = []domain.Instrument{item("USDT", "spot", "USDT-USD", "USD")}
	last := m.opts.Now().Unix()/day*day - day
	base := last - 90*day
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, _ int) ([]domain.Candle, error) {
		bars := candles(from, to, 100)
		for i := range bars {
			price := 100.0
			if key.Instrument == "USDT-USD" {
				price = 1
				if bars[i].Time == last {
					price = .8
				}
			} else if key.Instrument == "ONEUSD" && bars[i].Time >= base {
				price = 100 + float64(bars[i].Time-base)/float64(day)/9
			}
			bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close, bars[i].Volume = price, price, price, price, 3
		}
		return bars, nil
	}
	result, err := m.AnalyzeRotation(context.Background(), "fx", ids, rotation.DefaultConfig())
	if err != nil || result.Recommendation.Action != "STAY IN CASH" {
		t.Fatal(result, err)
	}
	var converted bool
	for _, asset := range result.Assets {
		if asset.Asset.ID == ids[0] {
			converted = true
			if asset.Return90d == nil || math.Abs(*asset.Return90d+12) > 1e-9 {
				t.Fatal(asset)
			}
		}
	}
	if !converted || len(f.historyCalls) != 3 || !strings.Contains(strings.Join(result.Warnings, " "), "USDT-USD") {
		t.Fatal("conversion source undisclosed", result.Warnings, f.historyCalls)
	}
}

func TestRotationMissingFXAndTemporaryFailureBlockAllocation(t *testing.T) {
	for _, kind := range []string{"missing-fx", "provider-error", "invalid", "zero-volume", "unfinished", "stale"} {
		t.Run(kind, func(t *testing.T) {
			m, f, ids := rotationFixture(t)
			if kind == "missing-fx" {
				f.items["binance"][1].QuoteAsset = "USDC"
			}
			read := f.history
			f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
				if key.Instrument != "TWOUSD" {
					return read(ctx, key, from, to, limit)
				}
				if kind == "provider-error" {
					return nil, errors.New("explicit API outage")
				}
				bars, _ := read(ctx, key, from, to, limit)
				switch kind {
				case "invalid":
					bars[len(bars)-1].Close = math.NaN()
				case "zero-volume":
					bars[len(bars)-1].Volume = 0
				case "unfinished":
					bars[len(bars)-1].Closed = false
				case "stale":
					bars = bars[:len(bars)-1]
				}
				return bars, nil
			}
			result, err := m.AnalyzeRotation(context.Background(), kind, ids, rotation.DefaultConfig())
			if err != nil || result.Recommendation.Action != "ANALYSIS PENDING" || result.Portfolio.Available {
				t.Fatal(result, err)
			}
			if result.Assets[1].Eligibility != "pending" {
				t.Fatal(result.Assets)
			}
		})
	}
}

func TestRotationReusesInverseMultiLegConversionAndRetriesProviderFailures(t *testing.T) {
	m, f, ids := rotationFixture(t)
	for i := range f.items["binance"] {
		f.items["binance"][i].QuoteAsset = "USDH"
	}
	f.items["coinbase"] = []domain.Instrument{item("USDH", "spot", "USDH-USDC", "USDC"), item("USD", "spot", "USD-USDC", "USDC")}
	read := f.history
	var failed atomic.Bool
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, n int) ([]domain.Candle, error) {
		if key.Instrument == "TWOUSD" && !failed.Swap(true) {
			return nil, errors.New("explicit one-time outage")
		}
		bars, e := read(ctx, key, from, to, n)
		if key.Exchange == "coinbase" {
			for i := range bars {
				bars[i].Open, bars[i].High, bars[i].Low, bars[i].Close = 2, 2, 2, 2
			}
		}
		return bars, e
	}
	result, err := m.AnalyzeRotation(context.Background(), "first-outage", ids, rotation.DefaultConfig())
	if err != nil || result.Recommendation.Action != "ANALYSIS PENDING" {
		t.Fatal(result, err)
	}
	result, err = m.AnalyzeRotation(context.Background(), "retry-outage", ids, rotation.DefaultConfig())
	if err != nil || result.Recommendation.Action != "BUY" || !result.Portfolio.Available {
		t.Fatal(result, err)
	}
	if result.Assets[0].EstimatedUSDPrice == nil || *result.Assets[0].EstimatedUSDPrice != *result.Assets[0].LatestPrice {
		t.Fatal("incorrect inverse cross rate", result.Assets[0])
	}
	counts := map[string]int{}
	for _, key := range f.historyCalls {
		counts[key.Instrument]++
	}
	if counts["USDH-USDC"] != 1 || counts["USD-USDC"] != 1 || counts["ONEUSD"] != 1 || counts["TWOUSD"] != 2 {
		t.Fatal("repeat duplicated good source/FX pages or failed to retry", counts)
	}
}

func TestRotationProvenListingAndUnsupportedInstrumentAreExcluded(t *testing.T) {
	m, f, ids := rotationFixture(t)
	f.items["binance"][1].ProviderMetadata = map[string]string{"firstDailyCandleUTC": "2026-11-01"}
	ids = append(ids, MarketID("coinbase", "spot", "UNAVAILABLE-USD"))
	result, err := m.AnalyzeRotation(context.Background(), "listed", ids, rotation.DefaultConfig())
	if err != nil || result.Recommendation.Action != "BUY" || result.Assets[1].Eligibility != "ineligible" || result.Assets[2].Eligibility != "ineligible" {
		t.Fatal(result, err)
	}
	if !strings.Contains(result.Assets[1].Status, "Recently listed") {
		t.Fatal(result.Assets[1])
	}
}

func TestRotationDiscoveryFailureIsNotPermanentAbsence(t *testing.T) {
	m, f, ids := rotationFixture(t)
	f.errors["coinbase"] = errors.New("explicit discovery outage")
	ids = append(ids, MarketID("coinbase", "spot", "LOST-USD"))
	result, err := m.AnalyzeRotation(context.Background(), "discovery", ids, rotation.DefaultConfig())
	if err != nil || result.Recommendation.Action != "ANALYSIS PENDING" || result.Assets[2].Eligibility != "pending" {
		t.Fatal(result, err)
	}
}

type scheduledRotationSource struct {
	*fakeSource
	unknown bool
}

func (s scheduledRotationSource) RotationCalendar(ctx context.Context, _ domain.FeedKey, from, to int64) (rotation.Calendar, error) {
	calendar := rotation.Calendar{Kind: "scheduled", Verified: !s.unknown, From: from, To: to}
	for at := from; at < to; at += day {
		weekday := time.Unix(at, 0).UTC().Weekday()
		if weekday != time.Saturday && weekday != time.Sunday {
			calendar.OpenDays = append(calendar.OpenDays, at)
		}
	}
	return calendar, nil
}

func TestRotationUsesVerifiedCalendarAndDoesNotGuessBuilderSessions(t *testing.T) {
	for _, unknown := range []bool{false, true} {
		m, f, ids := rotationFixture(t)
		read := f.history
		f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, n int) ([]domain.Candle, error) {
			bars, _ := read(ctx, key, from, to, n)
			out := []domain.Candle{}
			for _, bar := range bars {
				w := time.Unix(bar.Time, 0).UTC().Weekday()
				if w != time.Saturday && w != time.Sunday {
					out = append(out, bar)
				}
			}
			return out, nil
		}
		m.opts.Source = scheduledRotationSource{f, unknown}
		result, err := m.AnalyzeRotation(context.Background(), fmtRotationID(unknown), ids, rotation.DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		if unknown && result.Recommendation.Action != "ANALYSIS PENDING" || !unknown && result.Recommendation.Action != "BUY" {
			t.Fatal(result)
		}
	}
	calendar := rotationVenueCalendar(domain.FeedKey{Exchange: "hyperliquid", Market: "perpetual", Instrument: "builder:STOCK"}, domain.Instrument{}, 0, day)
	if calendar.Verified || calendar.Kind != "unknown" {
		t.Fatal("guessed a builder trading schedule", calendar)
	}
}
func fmtRotationID(unknown bool) string {
	if unknown {
		return "unknown-schedule"
	}
	return "verified-schedule"
}

func TestRotationCancellationProgressAndChartIsolation(t *testing.T) {
	m, f, ids := rotationFixture(t)
	entered := make(chan struct{}, 2)
	var calls atomic.Int32
	read := f.history
	f.history = func(ctx context.Context, key domain.FeedKey, from, to int64, n int) ([]domain.Candle, error) {
		calls.Add(1)
		entered <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	done := make(chan error, 1)
	go func() {
		_, err := m.AnalyzeRotation(context.Background(), "cancel-rotation", ids, rotation.DefaultConfig())
		done <- err
	}()
	<-entered
	progress := m.RotationProgress("cancel-rotation")
	if progress.Total != 2 {
		t.Fatal(progress)
	}
	// Ordinary Comparison cancellation does not own this analysis.
	m.Cancel("ordinary-chart")
	select {
	case err := <-done:
		t.Fatal("chart cancellation leaked", err)
	default:
	}
	m.Cancel("cancel-rotation")
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("rotation was not cancelled")
	}
	f.history = read
	m.Cancel("early")
	before := calls.Load()
	_, err := m.AnalyzeRotation(context.Background(), "early", ids, rotation.DefaultConfig())
	if !errors.Is(err, context.Canceled) || calls.Load() != before {
		t.Fatal("early cancellation lost", err)
	}
}

func TestRotationRejectsInvalidSelectionAndConfigBeforeHistory(t *testing.T) {
	m, f, ids := rotationFixture(t)
	for _, selection := range [][]string{nil, {"ONE"}, {ids[0], ids[0]}} {
		if _, err := m.AnalyzeRotation(context.Background(), "invalid", selection, rotation.DefaultConfig()); err == nil {
			t.Fatal("invalid selections accepted", selection)
		}
	}
	config := rotation.DefaultConfig()
	config.FeePercent = math.NaN()
	if _, err := m.AnalyzeRotation(context.Background(), "invalid", ids, config); err == nil {
		t.Fatal("invalid config accepted")
	}
	if len(f.historyCalls) != 0 {
		t.Fatal("invalid input requested data")
	}
	config = rotation.DefaultConfig()
	config.CurrentHolding = "foreign-id"
	if _, err := m.AnalyzeRotation(context.Background(), "foreign", ids, config); err == nil {
		t.Fatal("foreign holding accepted")
	}
	if len(f.historyCalls) != 0 {
		t.Fatal("foreign holding requested data")
	}
}
