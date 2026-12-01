package rotation

import (
	"math"
	"strings"
	"testing"
	"time"

	"cryptodesk/internal/domain"
)

func epoch(value string) int64 { t, _ := time.Parse(time.RFC3339, value); return t.Unix() }
func testNow() int64           { return epoch("2026-12-03T12:00:00Z") }
func testAsset(id string, now int64, mode string, start, finish float64) AssetInput {
	b, _ := SignalBounds(now, mode)
	a := AssetInput{Asset: Asset{ID: id, Symbol: id, Exchange: "test-provider", Market: "spot", NativeID: id + "-USD", QuoteAsset: "USD"}, DataStatus: "ready", Calendar: Calendar{Kind: "continuous", Verified: true, From: b.SignalStart - 35*Day, To: b.LatestCompletedTime + 15*Day}}
	for at := a.Calendar.From; at < a.Calendar.To; at += Day {
		price := start + (finish-start)*float64(at-b.SignalStart)/float64(90*Day)
		if price <= 0 {
			price = start
		}
		a.Bars = append(a.Bars, domain.Candle{Time: at, Open: price, High: price, Low: price, Close: price, Volume: 1, Closed: true, Quality: "authoritative"})
	}
	return a
}
func run(t *testing.T, assets []AssetInput, config Config, now int64) Result {
	t.Helper()
	r, err := Analyze(Input{Now: now, Assets: assets, Config: config})
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func near(t *testing.T, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-8*math.Max(1, math.Abs(want)) {
		t.Fatalf("got %.12g want %.12g", got, want)
	}
}
func row(r Result, id string) AssetMomentumResult {
	for _, a := range r.Assets {
		if a.Asset.ID == id {
			return a
		}
	}
	return AssetMomentumResult{}
}
func editBar(a *AssetInput, at int64, change func(*domain.Candle)) {
	for i := range a.Bars {
		if a.Bars[i].Time == at {
			change(&a.Bars[i])
			return
		}
	}
}

func TestNinetyCalendarDayMomentumAndStableRanking(t *testing.T) {
	now := testNow()
	c := DefaultConfig()
	b, _ := SignalBounds(now, c.Mode)
	r := run(t, []AssetInput{testAsset("first", now, c.Mode, 100, 120), testAsset("negative", now, c.Mode, 100, 50), testAsset("tie", now, c.Mode, 100, 120)}, c, now)
	if r.SignalEnd-r.SignalStart != 90*Day || r.SignalEnd != b.LatestCompletedTime {
		t.Fatal("90 calendar days must be measured from latest completed daily candle")
	}
	if r.Assets[0].Asset.ID != "first" || r.Assets[1].Asset.ID != "tie" || r.Assets[2].Asset.ID != "negative" {
		t.Fatal("ranking or configured-order tie break changed", r.Assets)
	}
	near(t, *r.Assets[0].Return90d, 20)
	near(t, *r.Assets[2].Return90d, -50)
	if r.Recommendation.Action != "BUY" || r.Recommendation.Instrument.ID != "first" || r.Recommendation.AllocationPercent != 100 {
		t.Fatal(r.Recommendation)
	}
	if r.MonthlyActionAllowed {
		t.Fatal("latest analysis cannot authorize unscheduled monthly rotation")
	}
}

func TestZeroAndNegativeMomentumChooseCash(t *testing.T) {
	for _, held := range []string{"CASH", "negative"} {
		c := DefaultConfig()
		c.CurrentHolding = held
		now := testNow()
		r := run(t, []AssetInput{testAsset("negative", now, c.Mode, 100, 80), testAsset("flat", now, c.Mode, 100, 100)}, c, now)
		want := "STAY IN CASH"
		if held != "CASH" {
			want = "SELL TO CASH"
		}
		if r.Recommendation.Action != want || r.Recommendation.Instrument != nil || r.Recommendation.AllocationPercent != 100 {
			t.Fatal(r.Recommendation)
		}
	}
}

func TestInvalidListingMetadataDoesNotProvePermanentIneligibility(t *testing.T) {
	now := testNow()
	config := DefaultConfig()
	for _, first := range []int64{-Day, now/Day*Day + Day, now/Day*Day + 1} {
		asset := testAsset("asset", now, config.Mode, 100, 120)
		asset.FirstAvailableTime = first
		result := run(t, []AssetInput{asset}, config, now)
		if result.Recommendation.Action != "ANALYSIS PENDING" || result.Assets[0].Eligibility != "pending" {
			t.Fatal(result)
		}
	}
}

func TestUnfinishedExcludedAndMissingExpectedClosesArePending(t *testing.T) {
	now := testNow()
	c := DefaultConfig()
	b, _ := SignalBounds(now, c.Mode)
	for _, kind := range []string{"unfinished", "provisional", "missing", "invalid", "duplicate", "zero-volume", "unavailable-volume", "stale", "synthetic", "approximate"} {
		t.Run(kind, func(t *testing.T) {
			a := testAsset("asset", now, c.Mode, 100, 120)
			target := b.SignalEnd - 10*Day
			switch kind {
			case "unfinished":
				editBar(&a, target, func(bar *domain.Candle) { bar.Closed = false })
			case "provisional":
				editBar(&a, target, func(bar *domain.Candle) { bar.Quality = "provisional" })
			case "missing":
				for i, bar := range a.Bars {
					if bar.Time == target {
						a.Bars = append(a.Bars[:i], a.Bars[i+1:]...)
						break
					}
				}
			case "invalid":
				editBar(&a, target, func(bar *domain.Candle) { bar.Close = math.NaN() })
			case "duplicate":
				for _, bar := range a.Bars {
					if bar.Time == target {
						a.Bars = append(a.Bars, bar)
						break
					}
				}
			case "zero-volume":
				editBar(&a, target, func(bar *domain.Candle) { bar.Volume = 0 })
			case "unavailable-volume":
				editBar(&a, target, func(bar *domain.Candle) { bar.VolumeUnavailable = true })
			case "stale":
				a.Bars = a.Bars[:len(a.Bars)-25]
			case "synthetic":
				editBar(&a, target, func(bar *domain.Candle) { bar.Synthetic = true })
			case "approximate":
				editBar(&a, target, func(bar *domain.Candle) { bar.Approximate = true })
			}
			r := run(t, []AssetInput{a, testAsset("healthy", now, c.Mode, 100, 130)}, c, now)
			if r.Recommendation.Action != "ANALYSIS PENDING" || row(r, "asset").Eligibility != "pending" {
				t.Fatal("uncertain asset must block a reliable winner", r.Recommendation, row(r, "asset"))
			}
		})
	}
	// Unfinished current/future observations cannot influence a completed signal.
	a := testAsset("asset", now, c.Mode, 100, 120)
	editBar(&a, b.LatestCompletedTime+Day, func(bar *domain.Candle) { bar.Closed = false; bar.Close = 1e9; bar.High = 1e9 })
	r := run(t, []AssetInput{a}, c, now)
	near(t, *r.Assets[0].Return90d, 20)
}

func TestMonthlySaleNeedsHeldExecutionAndPostSignalDataCannotChangeRanking(t *testing.T) {
	now := testNow()
	c := DefaultConfig()
	c.Mode = "monthly"
	c.CurrentHolding = "held"
	b, _ := SignalBounds(now, c.Mode)
	for _, kind := range []string{"switch", "sell-cash"} {
		end := 150.
		if kind == "sell-cash" {
			end = 50
		}
		assets := []AssetInput{testAsset("held", now, c.Mode, 100, 40), testAsset("leader", now, c.Mode, 100, end)}
		before := run(t, assets, c, now)
		firstReturn := *row(before, "leader").Return90d
		editBar(&assets[0], b.ExecutionTime, func(bar *domain.Candle) { bar.Closed = false })
		editBar(&assets[1], b.ExecutionTime+Day, func(bar *domain.Candle) { bar.Close = math.NaN() })
		after := run(t, assets, c, now)
		if after.Recommendation.Action != "ANALYSIS PENDING" || after.Portfolio.Available || after.Recommendation.Instrument != nil {
			t.Fatal("missing sale execution cannot recommend a switch or exit estimate", after)
		}
		near(t, *row(after, "leader").Return90d, firstReturn)
	}
}

func weekdayAsset(a AssetInput, holidays ...int64) AssetInput {
	a.Calendar.Kind = "scheduled"
	a.Calendar.OpenDays = nil
	bars := []domain.Candle{}
	for _, bar := range a.Bars {
		d := time.Unix(bar.Time, 0).UTC().Weekday()
		closed := d == time.Saturday || d == time.Sunday
		for _, holiday := range holidays {
			closed = closed || bar.Time == holiday
		}
		if closed {
			continue
		}
		bars = append(bars, bar)
		a.Calendar.OpenDays = append(a.Calendar.OpenDays, bar.Time)
	}
	a.Bars = bars
	return a
}

func TestMonthlyClosedBoundaryNeverExecutesBeforeReviewAndSequencesSwitch(t *testing.T) {
	c := DefaultConfig()
	c.Mode = "monthly"
	now := epoch("2026-11-03T12:00:00Z") // T Sunday Nov1, first modeled close MondayNov2
	a := weekdayAsset(testAsset("asset", now, c.Mode, 100, 120))
	r := run(t, []AssetInput{a}, c, now)
	if r.ExecutionTime != epoch("2026-11-02T00:00:00Z") || !r.ExecutionReady || !r.MonthlyActionAllowed || r.Assets[0].ExecutionTime < r.ReviewTime {
		t.Fatal("closed review boundary cannot execute previous Friday", r)
	}
	// A holiday prevents the old holding from being sold until Tuesday. The
	// new instrument's Monday close must not be used to buy before that sale.
	now = epoch("2026-11-04T12:00:00Z")
	c.CurrentHolding = "held"
	held := weekdayAsset(testAsset("held", now, c.Mode, 100, 110), epoch("2026-11-02T00:00:00Z"))
	leader := weekdayAsset(testAsset("leader", now, c.Mode, 100, 120))
	r = run(t, []AssetInput{held, leader}, c, now)
	if r.Recommendation.Action != "SELL & BUY" || r.ExecutionTime != epoch("2026-11-03T00:00:00Z") || row(r, "leader").ExecutionTime != r.ExecutionTime || !r.MonthlyActionAllowed {
		t.Fatal("purchase cannot precede modeled sale", r)
	}
}

func TestMonthlyHistoricalEstimateDoesNotSubstituteDatedCurrentEquity(t *testing.T) {
	now := testNow()
	c := DefaultConfig()
	c.Mode = "monthly"
	b, _ := SignalBounds(now, c.Mode)
	c.EquityTime = b.LatestCompletedTime
	r := run(t, []AssetInput{testAsset("asset", now, c.Mode, 100, 120)}, c, now)
	if r.Recommendation.Action != "BUY" || r.Portfolio.Available || !strings.Contains(r.Portfolio.Reason, "historical") {
		t.Fatal(r.Portfolio, r.Recommendation)
	}
}

func TestScheduledStopExitsAtFollowingTradedClose(t *testing.T) {
	now := epoch("2026-12-08T12:00:00Z")
	c := stopConfig(now)
	b, _ := SignalBounds(now, c.Mode)
	a := testAsset("held", now, c.Mode, 100, 120)
	a.Calendar.Kind = "scheduled"
	a.Bars = nil
	for at := a.Calendar.From; at < a.Calendar.To; at += Day {
		d := time.Unix(at, 0).UTC().Weekday()
		if d == time.Saturday || d == time.Sunday {
			continue
		}
		a.Calendar.OpenDays = append(a.Calendar.OpenDays, at)
		a.Bars = append(a.Bars, domain.Candle{Time: at, Open: 100, High: 100, Low: 100, Close: 100, Volume: 1, Closed: true, Quality: "authoritative"})
	}
	c.EquityTime = b.LatestCompletedTime   // Monday December7
	c.WatermarkTime = c.EquityTime - 3*Day // Friday December4
	c.StopTriggeredTime = c.WatermarkTime
	r := run(t, []AssetInput{a}, c, now)
	if !r.Stop.Triggered || r.Stop.ExitTime != c.EquityTime || !r.Stop.ExitReady {
		t.Fatal("Friday trigger executes Monday close, not weekend", r.Stop)
	}
}

func TestStopHistoricalExitDoesNotSubstituteCurrentEquity(t *testing.T) {
	now := testNow()
	c := stopConfig(now)
	c.StopTriggeredTime = c.WatermarkTime
	// A verified scheduled calendar has a prior close followed by the current
	// close. The modeled exit can only use actual closing portfolio state.
	a := testAsset("held", now, c.Mode, 100, 120)
	r := run(t, []AssetInput{a}, c, now)
	if !r.Portfolio.Available {
		t.Fatal("matching explicit equity date permits estimate", r.Portfolio)
	}
	c.StopTriggeredTime = c.EquityTime
	r = run(t, []AssetInput{a}, c, now)
	if r.Portfolio.Available || r.Stop.ExitReady {
		t.Fatal("future stop exit must not use current equity", r.Portfolio, r.Stop)
	}
}

func TestPermanentIneligibilityDiffersFromTransientFailure(t *testing.T) {
	c := DefaultConfig()
	now := testNow()
	b, _ := SignalBounds(now, c.Mode)
	for _, kind := range []string{"new-listing", "unsupported", "temporary"} {
		a := testAsset("asset", now, c.Mode, 100, 200)
		if kind == "new-listing" {
			a.FirstAvailableTime = b.SignalStart + Day
		} else if kind == "unsupported" {
			a.DataStatus = "ineligible"
			a.Reason = "Instrument does not support daily candles"
		} else {
			a.DataStatus = "pending"
			a.Reason = "Provider HTTP 503"
		}
		r := run(t, []AssetInput{a, testAsset("healthy", now, c.Mode, 100, 120)}, c, now)
		if kind == "temporary" {
			if r.Recommendation.Action != "ANALYSIS PENDING" || row(r, "asset").Eligibility != "pending" {
				t.Fatal(r)
			}
		} else if r.Recommendation.Action != "BUY" || row(r, "asset").Eligibility != "ineligible" || r.Recommendation.Instrument.ID != "healthy" {
			t.Fatal(r)
		}
	}
}

func TestScheduledCalendarUsesPriorTradedCloseWithoutTradingSessionLookback(t *testing.T) {
	now := epoch("2026-12-06T12:00:00Z")
	c := DefaultConfig()
	b, _ := SignalBounds(now, c.Mode)
	a := testAsset("weekday", now, c.Mode, 100, 120)
	a.Calendar.Kind = "scheduled"
	bars := []domain.Candle{}
	for _, bar := range a.Bars {
		weekday := time.Unix(bar.Time, 0).UTC().Weekday()
		if weekday != time.Saturday && weekday != time.Sunday {
			bars = append(bars, bar)
			a.Calendar.OpenDays = append(a.Calendar.OpenDays, bar.Time)
		}
	}
	a.Bars = bars
	r := run(t, []AssetInput{a}, c, now)
	got := r.Assets[0]
	if got.Eligibility != "eligible" || got.StartTime != b.SignalStart-2*Day || got.EndTime != b.SignalEnd-Day {
		t.Fatal("closed Sunday baseline uses previous Friday, still90 calendar-day cutoffs", got, b)
	}
	if got.EndTime-got.StartTime == 90*Day {
		t.Fatal("calendar closure did not move the actual traded denominator")
	}
	editBar(&a, got.EndTime-Day, func(bar *domain.Candle) { bar.Closed = false })
	r = run(t, []AssetInput{a}, c, now)
	if r.Recommendation.Action != "ANALYSIS PENDING" {
		t.Fatal("expected weekday cannot be inferred as holiday")
	}
	a.Calendar.Verified = false
	r = run(t, []AssetInput{a}, c, now)
	if !strings.Contains(r.Assets[0].Status, "calendar") {
		t.Fatal("unknown calendar did not stay explicit")
	}
}

func TestMonthlySignalBoundariesExecutionAndNoLookAhead(t *testing.T) {
	c := DefaultConfig()
	c.Mode = "monthly"
	now := testNow()
	b, _ := SignalBounds(now, c.Mode)
	if b.ReviewTime != epoch("2026-12-01T00:00:00Z") || b.SignalEnd != b.ReviewTime-Day || b.SignalStart != b.ReviewTime-91*Day || b.ExecutionTime != b.ReviewTime || b.NextReviewTime != epoch("2027-01-01T00:00:00Z") {
		t.Fatal(b)
	}
	a := testAsset("asset", now, c.Mode, 100, 120)
	editBar(&a, b.ReviewTime, func(bar *domain.Candle) { bar.Open = 300; bar.High = 300; bar.Low = 300; bar.Close = 300 })
	r := run(t, []AssetInput{a}, c, now)
	near(t, *r.Assets[0].Return90d, 20)
	near(t, *r.Assets[0].ExecutionPrice, 300)
	near(t, *r.Portfolio.PurchasePrice, 300)
	if r.MonthlyActionAllowed {
		t.Fatal("December3 does not authorize a new monthly trade")
	}
	first := epoch("2026-12-01T12:00:00Z")
	a = testAsset("asset", first, c.Mode, 100, 120)
	r = run(t, []AssetInput{a}, c, first)
	if r.Recommendation.Action != "ANALYSIS PENDING" || r.ExecutionReady || r.Assets[0].ExecutionPrice != nil {
		t.Fatal("unfinished T candle must not be used as modeled execution", r)
	}
	second := epoch("2026-12-02T12:00:00Z")
	a = testAsset("asset", second, c.Mode, 100, 120)
	r = run(t, []AssetInput{a}, c, second)
	if !r.MonthlyActionAllowed || !r.ExecutionReady {
		t.Fatal("modeled execution only available after T completes", r)
	}
	editBar(&a, b.ReviewTime, func(bar *domain.Candle) { bar.Closed = false })
	r = run(t, []AssetInput{a}, c, second)
	if r.Recommendation.Action != "ANALYSIS PENDING" {
		t.Fatal("missing monthly execution must remain pending")
	}
}

func TestHoldHasNoFeesAndSwitchReservesBothSides(t *testing.T) {
	now := testNow()
	assets := []AssetInput{testAsset("leader", now, "latest", 100, 200), testAsset("other", now, "latest", 100, 120)}
	c := DefaultConfig()
	c.CurrentHolding = "leader"
	r := run(t, assets, c, now)
	if r.Recommendation.Action != "HOLD" || !r.Portfolio.Available || r.Portfolio.SellingFee != 0 || r.Portfolio.BuyingFee != 0 || r.Portfolio.PurchasedUnits != 0 || r.Portfolio.ValueAfterFees != 10000 {
		t.Fatal(r)
	}
	c.CurrentHolding = "other"
	r = run(t, assets, c, now)
	if r.Recommendation.Action != "SELL & BUY" {
		t.Fatal(r.Recommendation)
	}
	near(t, r.Portfolio.GrossSaleProceeds, 10000)
	near(t, r.Portfolio.SellingFee, 10)
	near(t, r.Portfolio.PurchaseBudget, 9990)
	notional := 9990 / 1.001
	near(t, r.Portfolio.BuyingFee, 9990-notional)
	near(t, r.Portfolio.PurchasedUnits, notional/200)
	near(t, r.Portfolio.RemainingCash, 0)
	near(t, r.Portfolio.ValueAfterFees, notional)
}

func TestDatedFXNormalizationAndNoStablecoinParity(t *testing.T) {
	now := testNow()
	c := DefaultConfig()
	b, _ := SignalBounds(now, c.Mode)
	a := testAsset("quoted", now, c.Mode, 100, 120)
	a.Asset.QuoteAsset = "USDT"
	r := run(t, []AssetInput{a, testAsset("usd", now, c.Mode, 100, 150)}, c, now)
	if r.Recommendation.Action != "ANALYSIS PENDING" || !strings.Contains(row(r, "quoted").Status, "normalization") {
		t.Fatal(r)
	}
	a.FX = []FXClose{{Time: b.SignalStart, USDPerQuote: 1}, {Time: b.SignalEnd, USDPerQuote: 2}}
	r = run(t, []AssetInput{a, testAsset("usd", now, c.Mode, 100, 150)}, c, now)
	if r.Recommendation.Instrument.ID != "quoted" {
		t.Fatal("USD-normalized momentum must change winner", r.Recommendation)
	}
	near(t, *r.Assets[0].Return90d, 140)
	near(t, *r.Portfolio.PurchasePrice, 240)
}

func stopConfig(now int64) Config {
	c := DefaultConfig()
	b, _ := SignalBounds(now, c.Mode)
	c.CurrentHolding = "held"
	c.HighWatermark = ptr(10000)
	c.PortfolioValue = 7000
	c.EquityTime = b.LatestCompletedTime
	c.WatermarkTime = c.EquityTime - Day
	return c
}

func TestDailyStopTriggersAtBoundaryAndHasPriority(t *testing.T) {
	now := testNow()
	c := stopConfig(now)
	assets := []AssetInput{testAsset("held", now, c.Mode, 100, 120), testAsset("leader", now, c.Mode, 100, 200)}
	r := run(t, assets, c, now)
	if !r.Stop.Evaluated || !r.Stop.Triggered || r.Stop.ExitReady || r.Recommendation.Action != "SELL TO CASH" || r.Recommendation.Instrument != nil || r.ExecutionReady || r.Portfolio.Available {
		t.Fatal("equal to stop level triggers future completed-close exit", r)
	}
	near(t, *r.Stop.StopLevel, 7000)
	assets[1].DataStatus = "pending"
	assets[1].Reason = "HTTP503"
	r = run(t, assets, c, now)
	if r.Recommendation.Action != "SELL TO CASH" {
		t.Fatal("verified stop overrides pending rotation ranking", r)
	}
	c.StopTriggeredTime = c.EquityTime - Day
	r = run(t, assets, c, now)
	if !r.Stop.ExitReady || !r.ExecutionReady || r.Stop.ExitTime != c.EquityTime {
		t.Fatal("following completed daily close executes witnessed trigger", r.Stop)
	}
}

func TestStopStateHighWatermarkCarryResetAndCashLock(t *testing.T) {
	now := testNow()
	c := stopConfig(now)
	c.PortfolioValue = 12000
	assets := []AssetInput{testAsset("held", now, c.Mode, 100, 120), testAsset("leader", now, c.Mode, 100, 200)}
	r := run(t, assets, c, now)
	if r.Stop.Triggered || !r.Stop.Evaluated || r.Recommendation.Action != "SELL & BUY" {
		t.Fatal(r)
	}
	near(t, *r.Stop.HighWatermark, 12000)
	near(t, *r.Stop.StopLevel, 8400)
	c.HighWatermark = ptr(20000)
	c.PortfolioValue = 15000
	r = run(t, assets, c, now)
	if r.Stop.Triggered {
		t.Fatal("75% equity does not trigger30% stop")
	}
	near(t, *r.Stop.HighWatermark, 20000)
	c.CurrentHolding = "CASH"
	c.EquityTime = 0
	c.WatermarkTime = 0
	r = run(t, assets, c, now)
	if r.Recommendation.Action != "BUY" {
		t.Fatal(r.Recommendation)
	}
	near(t, *r.Stop.HighWatermark, r.Portfolio.ValueAfterFees)
	c.LastStopExitTime = epoch("2026-11-30T00:00:00Z")
	r = run(t, assets, c, now)
	if r.Recommendation.Action != "STAY IN CASH" || r.Stop.CashLockedUntil != epoch("2027-01-01T00:00:00Z") {
		t.Fatal("cash lock uses next monthly boundary after exit completes", r.Stop, r.Recommendation)
	}
}

func TestMissingPortfolioHistoryNeverInventsStopState(t *testing.T) {
	now := testNow()
	c := DefaultConfig()
	c.CurrentHolding = "held"
	c.HighWatermark = ptr(15000)
	r := run(t, []AssetInput{testAsset("held", now, c.Mode, 100, 120)}, c, now)
	if r.Stop.Evaluated || r.Stop.Triggered || !strings.Contains(r.Stop.Reason, "cannot be evaluated") {
		t.Fatal(r.Stop)
	}
	c = stopConfig(now)
	c.WatermarkTime -= Day
	r = run(t, []AssetInput{testAsset("held", now, c.Mode, 100, 120)}, c, now)
	if r.Stop.Evaluated {
		t.Fatal("a skipped portfolio state close cannot imply uninterrupted monitoring")
	}
}

func TestValidationAndNoSelectedInstruments(t *testing.T) {
	if _, err := Analyze(Input{Now: testNow(), Config: DefaultConfig()}); err == nil {
		t.Fatal("no selection needs explicit error")
	}
	for _, change := range []func(*Config){func(c *Config) { c.PortfolioValue = 0 }, func(c *Config) { c.FeePercent = 100 }, func(c *Config) { c.TrailingStopPercent = 0 }, func(c *Config) { c.HighWatermark = ptr(math.NaN()) }, func(c *Config) { c.Mode = "hourly" }, func(c *Config) { c.CurrentHolding = "foreign" }, func(c *Config) { c.EquityTime = testNow() - testNow()%Day }} {
		c := DefaultConfig()
		change(&c)
		if _, err := Analyze(Input{Now: testNow(), Assets: []AssetInput{testAsset("asset", testNow(), "latest", 100, 120)}, Config: c}); err == nil {
			t.Fatal("invalid configuration accepted", c)
		}
	}
}
