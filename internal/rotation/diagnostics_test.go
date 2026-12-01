package rotation

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"

	"cryptodesk/internal/domain"
)

func findIssue(issues []DataIssue, stage, code string) *DataIssue {
	for i := range issues {
		if issues[i].Stage == stage && issues[i].Code == code {
			return &issues[i]
		}
	}
	return nil
}

func TestPendingDiagnosticsExplainOneBadMarketAndSeparateMonthlyExecutionWait(t *testing.T) {
	now := epoch("2026-12-01T10:00:00Z")
	config := DefaultConfig()
	config.Mode = "monthly"
	bounds, _ := SignalBounds(now, config.Mode)
	assets := []AssetInput{}
	for _, id := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L"} {
		assets = append(assets, testAsset(id, now, config.Mode, 100, 120))
	}
	slv := testAsset("hyperliquid|spot|@265", now, config.Mode, 100, 180)
	slv.Asset.Symbol = "SLV"
	slv.Asset.NativeID = "@265"
	slv.Asset.Exchange = "hyperliquid"
	badDates := []int64{bounds.SignalStart + 10*Day, bounds.SignalEnd - Day}
	observed := slv.Bars[:0]
	for _, bar := range slv.Bars {
		if bar.Time != badDates[0] && bar.Time != badDates[1] {
			bar.Volume = 0
			observed = append(observed, bar)
		}
	}
	slv.Bars = observed
	assets = append(assets, slv)
	result := run(t, assets, config, now)
	if result.SignalReady || result.ReadyAssets != 12 || result.PendingAssets != 1 || result.IneligibleAssets != 0 || result.Recommendation.Action != "ANALYSIS PENDING" || result.Recommendation.Instrument != nil || result.Portfolio.Available {
		t.Fatal(result)
	}
	bad := row(result, slv.Asset.ID)
	if bad.ExpectedCloses != 91 || bad.ValidCloses != 89 || bad.HistoricalPrice == nil || bad.LatestPrice == nil || bad.Return90d != nil || bad.Rank != 0 {
		t.Fatal("keep valid endpoints without ranking invalid history", bad)
	}
	issue := findIssue(bad.Issues, "signal", "missing_candle")
	if issue == nil || !issue.Blocking || !reflect.DeepEqual(issue.Dates, badDates) || issue.Count != 2 || !strings.Contains(issue.Message, "Missing") {
		t.Fatal(issue)
	}
	wait := findIssue(result.Issues, "execution", "waiting_close")
	if wait == nil || !wait.Blocking || wait.AvailableAt != epoch("2026-12-02T00:00:00Z") || !reflect.DeepEqual(wait.Dates, []int64{bounds.ReviewTime}) || !strings.Contains(wait.Action, "Latest completed candles") {
		t.Fatal(wait)
	}
	stop := findIssue(result.Issues, "stop", "stop_inactive")
	if stop == nil || stop.Blocking {
		t.Fatal("cash stop state is not a missing market prerequisite", stop)
	}
	if !strings.Contains(result.Recommendation.Reason, "12 of 13") || !strings.Contains(result.Recommendation.Reason, "SLV (hyperliquid · @265)") {
		t.Fatal(result.Recommendation)
	}
	steps := strings.Join(result.Recommendation.Steps, " ")
	if !strings.Contains(steps, "SLV") || !strings.Contains(steps, "2026-12-02 00:00 UTC") {
		t.Fatal("specific recovery steps omitted", steps)
	}
	if _, err := json.Marshal(result); err != nil {
		t.Fatal("diagnostics cannot cross JSON bridge", err)
	}
}

func TestSignalAuditReportsEveryUnusableDateAndDoesNotInventMissingCandles(t *testing.T) {
	now := testNow()
	config := DefaultConfig()
	bounds, _ := SignalBounds(now, config.Mode)
	a := testAsset("asset", now, config.Mode, 100, 120)
	changes := []struct {
		code  string
		apply func(*domain.Candle)
	}{
		{"invalid_candle", func(bar *domain.Candle) { bar.Close = math.NaN() }},
		{"unfinished_candle", func(bar *domain.Candle) { bar.Closed = false }},
		{"provisional_candle", func(bar *domain.Candle) { bar.Quality = "provisional" }},
		{"synthetic_candle", func(bar *domain.Candle) { bar.Synthetic = true }},
	}
	for i, change := range changes {
		editBar(&a, bounds.SignalStart+int64(i+1)*Day, change.apply)
	}
	editBar(&a, bounds.SignalStart+9*Day, func(bar *domain.Candle) { bar.Volume = 0 })
	editBar(&a, bounds.SignalStart+10*Day, func(bar *domain.Candle) { bar.VolumeUnavailable = true })
	duplicateDate := bounds.SignalStart + 7*Day
	for _, bar := range a.Bars {
		if bar.Time == duplicateDate {
			a.Bars = append(a.Bars, bar)
			break
		}
	}
	missingDate := bounds.SignalStart + 8*Day
	for i, bar := range a.Bars {
		if bar.Time == missingDate {
			a.Bars = append(a.Bars[:i], a.Bars[i+1:]...)
			break
		}
	}
	result := run(t, []AssetInput{a}, config, now)
	got := result.Assets[0]
	if got.ValidCloses != 85 || got.ExpectedCloses != 91 || got.Eligibility != "pending" {
		t.Fatal(got)
	}
	for i, change := range changes {
		issue := findIssue(got.Issues, "signal", change.code)
		if issue == nil || !reflect.DeepEqual(issue.Dates, []int64{bounds.SignalStart + int64(i+1)*Day}) {
			t.Fatal(change.code, got.Issues)
		}
	}
	missing := findIssue(got.Issues, "signal", "missing_candle")
	if missing == nil || missing.Count != 1 || missing.Dates[0] != missingDate {
		t.Fatal("zero/invalid rows were falsely called missing", missing)
	}
	duplicate := findIssue(got.Issues, "signal", "duplicate_candle")
	if duplicate == nil || duplicate.Count != 1 || duplicate.Dates[0] != duplicateDate {
		t.Fatal(duplicate)
	}
	if got.HistoricalPrice == nil || got.LatestPrice == nil {
		t.Fatal("interior errors erased real endpoint prices", got)
	}
	if _, err := json.Marshal(result); err != nil {
		t.Fatal("invalid raw values leaked into diagnostic result", err)
	}
}

func TestSpecificFXFailurePreservesNativeCoverageAndAvoidsDuplicateGenericIssue(t *testing.T) {
	now := testNow()
	config := DefaultConfig()
	bounds, _ := SignalBounds(now, config.Mode)
	a := testAsset("quoted", now, config.Mode, 100, 120)
	a.Asset.QuoteAsset = "USDC"
	a.Issues = []DataIssue{{Stage: "signal", Code: "currency_conversion_failed", AssetID: a.Asset.ID, FromTime: bounds.SignalStart, ToTime: bounds.SignalEnd, Message: "Coinbase USDC-USD D1 conversion request failed: HTTP 503", Action: "Retry the named conversion source.", Blocking: true}}
	result := run(t, []AssetInput{a}, config, now)
	got := result.Assets[0]
	if got.ValidCloses != 91 || got.ExpectedCloses != 91 || got.HistoricalPrice == nil || got.LatestPrice == nil || got.Return90d != nil || got.Eligibility != "pending" {
		t.Fatal(got)
	}
	if findIssue(got.Issues, "signal", "currency_conversion_missing") != nil || len(got.Issues) != 1 || !strings.Contains(got.Status, "USDC-USD") {
		t.Fatal(got.Issues)
	}
}

func TestUnavailableHistoryReportsUnknownCoverageRatherThanNinetyOneMissingDates(t *testing.T) {
	now := testNow()
	config := DefaultConfig()
	a := testAsset("offline", now, config.Mode, 100, 120)
	a.Bars = nil
	a.DataStatus = "pending"
	a.Reason = "Provider HTTP503"
	result := run(t, []AssetInput{a}, config, now)
	got := result.Assets[0]
	if got.ExpectedCloses != 91 || got.ValidCloses != 0 || !strings.Contains(got.Completeness, "Unknown") || findIssue(got.Issues, "signal", "history_retrieval_failed") == nil || findIssue(got.Issues, "signal", "missing_candle") != nil {
		t.Fatal(got)
	}
}

func TestPermanentlyExcludedMarketsDoNotRetainBlockingRetrievalIssues(t *testing.T) {
	for _, tc := range []struct {
		name       string
		dataStatus string
		code       string
		recent     bool
	}{
		{"recent listing with FX failure", "ready", "currency_conversion_failed", true},
		{"recent listing with history failure", "pending", "history_retrieval_failed", true},
		{"unsupported market with source failure", "ineligible", "history_retrieval_failed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := testNow()
			config := DefaultConfig()
			bounds, _ := SignalBounds(now, config.Mode)
			healthy := testAsset("healthy", now, config.Mode, 100, 120)
			excluded := testAsset("excluded", now, config.Mode, 100, 180)
			excluded.DataStatus = tc.dataStatus
			excluded.Reason = "Source data unavailable"
			excluded.Bars = nil
			excluded.Issues = []DataIssue{{Stage: "signal", Code: tc.code, AssetID: excluded.Asset.ID, Message: "Provider request failed", Action: "Retry this exact source.", Blocking: true}}
			if tc.recent {
				excluded.FirstAvailableTime = bounds.SignalStart + Day
			}
			result := run(t, []AssetInput{excluded, healthy}, config, now)
			got := row(result, excluded.Asset.ID)
			if got.Eligibility != "ineligible" || got.Rank != 0 || got.Return90d != nil || signalBlocking(got.Issues) || signalBlocking(result.Issues) {
				t.Fatal("an established exclusion was reported as required signal data", result)
			}
			issue := findIssue(got.Issues, "signal", tc.code)
			if issue == nil || issue.Blocking || issue.Message != "Provider request failed" {
				t.Fatal("excluded source context was lost", got.Issues)
			}
			if tc.recent && findIssue(got.Issues, "signal", "recent_listing") == nil {
				t.Fatal("missing permanent exclusion reason", got)
			}
			if !result.SignalReady || result.ReadyAssets != 1 || result.PendingAssets != 0 || result.IneligibleAssets != 1 || result.Recommendation.Action != "BUY" || result.Recommendation.Instrument == nil || result.Recommendation.Instrument.ID != healthy.Asset.ID {
				t.Fatal("excluded source failure changed the healthy market recommendation", result)
			}
		})
	}
}

func TestMissingConversionDiagnosticsIdentifyOnlyRequiredEndpointDates(t *testing.T) {
	now := testNow()
	config := DefaultConfig()
	bounds, _ := SignalBounds(now, config.Mode)
	a := testAsset("quoted", now, config.Mode, 100, 120)
	a.Asset.QuoteAsset = "USDT"
	a.FX = []FXClose{{Time: bounds.SignalStart, USDPerQuote: 1.02}}
	result := run(t, []AssetInput{a}, config, now)
	issue := findIssue(result.Issues, "signal", "currency_conversion_missing")
	if issue == nil || !reflect.DeepEqual(issue.Dates, []int64{bounds.SignalEnd}) || !strings.Contains(issue.Action, "USDT-to-USD") {
		t.Fatal(issue)
	}
}

func TestExecutionDataFailureDoesNotInvalidateCompleteSignalCounts(t *testing.T) {
	now := testNow()
	config := DefaultConfig()
	config.Mode = "monthly"
	bounds, _ := SignalBounds(now, config.Mode)
	a := testAsset("asset", now, config.Mode, 100, 120)
	editBar(&a, bounds.ExecutionTime, func(bar *domain.Candle) { bar.Closed = false })
	result := run(t, []AssetInput{a}, config, now)
	if !result.SignalReady || result.ReadyAssets != 1 || result.PendingAssets != 0 || result.Assets[0].ValidCloses != 91 || result.Recommendation.Action != "ANALYSIS PENDING" {
		t.Fatal(result)
	}
	issue := findIssue(result.Issues, "execution", "unfinished_candle")
	if issue == nil || !issue.Blocking || !reflect.DeepEqual(issue.Dates, []int64{bounds.ExecutionTime}) || findIssue(result.Issues, "execution", "waiting_close") != nil {
		t.Fatal(result.Issues)
	}
}

func TestOptionalMissingStopStateDoesNotBlockOtherwiseCompleteMomentum(t *testing.T) {
	now := testNow()
	config := DefaultConfig()
	config.CurrentHolding = "held"
	a := testAsset("held", now, config.Mode, 100, 120)
	result := run(t, []AssetInput{a}, config, now)
	if !result.SignalReady || result.Recommendation.Action != "HOLD" || result.Portfolio.SellingFee != 0 || result.Portfolio.BuyingFee != 0 {
		t.Fatal(result)
	}
	issue := findIssue(result.Issues, "stop", "portfolio_state_missing")
	if issue == nil || issue.Blocking || !strings.Contains(issue.Action, "high-water mark") || !strings.Contains(issue.Action, "equity candle date") || !strings.Contains(issue.Action, "does not block") {
		t.Fatal(issue)
	}
}
