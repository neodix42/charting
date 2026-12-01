package rotation

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"cryptodesk/internal/domain"
)

func diagnosticDate(at int64) string { return time.Unix(at, 0).UTC().Format("2006-01-02") + " UTC" }
func diagnosticTime(at int64) string {
	return time.Unix(at, 0).UTC().Format("2006-01-02 15:04") + " UTC"
}

func dataIssue(a Asset, stage, code, message, action string, blocking bool, dates ...int64) DataIssue {
	return DataIssue{Stage: stage, Code: code, AssetID: a.ID, Message: message, Action: action, Blocking: blocking, Dates: dates, Count: len(dates)}
}

func cloneIssue(value DataIssue) DataIssue {
	value.Dates = append([]int64(nil), value.Dates...)
	return value
}
func appendIssue(values []DataIssue, value DataIssue) []DataIssue {
	if value.Stage == "" {
		value.Stage = "signal"
	}
	for _, old := range values {
		if old.Stage == value.Stage && old.Code == value.Code && old.AssetID == value.AssetID && old.Message == value.Message {
			return values
		}
	}
	return append(values, cloneIssue(value))
}

func issueSummary(issue DataIssue) string {
	if len(issue.Dates) == 0 {
		return issue.Message
	}
	if len(issue.Dates) == 1 {
		return fmt.Sprintf("%s on %s", issue.Message, diagnosticDate(issue.Dates[0]))
	}
	return fmt.Sprintf("%s on %d dates, starting %s", issue.Message, len(issue.Dates), diagnosticDate(issue.Dates[0]))
}

// inspectSignal records every unusable observation rather than stopping at the
// first bad day. A present zero-volume row is not misreported as a missing row.
// Native endpoint prices may remain useful even when another date blocks ranks.
func inspectSignal(a AssetInput, from, to int64) (map[int64]domain.Candle, map[int64]domain.Candle, int, []DataIssue) {
	valid, prices := map[int64]domain.Candle{}, map[int64]domain.Candle{}
	seen := map[int64]int{}
	groups := map[string]map[int64]bool{}
	add := func(code string, at int64) {
		if groups[code] == nil {
			groups[code] = map[int64]bool{}
		}
		groups[code][at] = true
	}
	for _, bar := range a.Bars {
		if bar.Time < from || bar.Time > to {
			continue
		}
		seen[bar.Time]++
		if seen[bar.Time] > 1 {
			add("duplicate_candle", bar.Time)
			delete(valid, bar.Time)
			delete(prices, bar.Time)
			continue
		}
		if bar.Time%Day != 0 || bar.Validate() != nil {
			add("invalid_candle", bar.Time)
			continue
		}
		if !bar.Closed {
			add("unfinished_candle", bar.Time)
			continue
		}
		if bar.Quality != "authoritative" {
			add("provisional_candle", bar.Time)
			continue
		}
		if bar.Synthetic || bar.Approximate {
			add("synthetic_candle", bar.Time)
			continue
		}
		if !tradingDay(a.Calendar, bar.Time) {
			add("calendar_conflict", bar.Time)
			continue
		}
		prices[bar.Time] = bar
		if a.Calendar.Kind == "continuous" && bar.VolumeUnavailable {
			add("unavailable_volume", bar.Time)
			continue
		}
		if a.Calendar.Kind == "continuous" && bar.Volume <= 0 {
			add("zero_volume", bar.Time)
			continue
		}
		valid[bar.Time] = bar
	}
	expected := 0
	for at := from; at <= to; at += Day {
		if tradingDay(a.Calendar, at) {
			expected++
			if seen[at] == 0 {
				add("missing_candle", at)
			}
		}
	}
	issues := []DataIssue{}
	for _, code := range []string{"missing_candle", "invalid_candle", "duplicate_candle", "unfinished_candle", "provisional_candle", "zero_volume", "unavailable_volume", "synthetic_candle", "calendar_conflict"} {
		group := groups[code]
		if len(group) == 0 {
			continue
		}
		dates := make([]int64, 0, len(group))
		for at := range group {
			dates = append(dates, at)
		}
		sort.Slice(dates, func(i, j int) bool { return dates[i] < dates[j] })
		message, action := "", "Retry analysis to retrieve the exact market's D1 candles for these dates. If the provider still supplies no valid observations, this market cannot be ranked; explicitly remove it or choose a verified source in Comparison."
		switch code {
		case "missing_candle":
			message = "Missing expected completed D1 candle"
		case "invalid_candle":
			message = "Invalid D1 timestamp or OHLCV values"
		case "duplicate_candle":
			message = "Duplicate D1 candle timestamps"
		case "unfinished_candle":
			message = "Expected historical D1 candle is still marked unfinished"
		case "provisional_candle":
			message = "D1 candle is not authoritative"
		case "zero_volume":
			message = "D1 candle is present but has zero volume"
			action = "Retry analysis to retrieve corrected D1 data for these dates. Zero-volume candles cannot validate this continuously traded market. If the provider confirms no traded candles, explicitly remove this market or select a source with valid history; repeating the download may not change zero volume."
		case "unavailable_volume":
			message = "D1 candle is present but its volume is unavailable"
			action = "Retry D1 retrieval for these dates. This continuously traded market requires provider-supplied volume; unavailable volume cannot be assumed positive."
		case "synthetic_candle":
			message = "D1 candle is synthetic or approximate"
		case "calendar_conflict":
			message = "D1 candle falls on a date closed by the verified calendar"
			action = "Resolve the provider's historical calendar or candle inconsistency before using this source."
		}
		issues = append(issues, dataIssue(a.Asset, "signal", code, message, action, true, dates...))
	}
	return valid, prices, expected, issues
}

func signalBlocking(issues []DataIssue) bool {
	for _, issue := range issues {
		if issue.Stage == "signal" && issue.Blocking {
			return true
		}
	}
	return false
}

// addResultDiagnostics separates signal validity, execution readiness and
// optional portfolio state. It never relaxes recommendation or coverage rules.
func addResultDiagnostics(r *Result, input Input, c Config, b Bounds) {
	r.Issues = []DataIssue{}
	for i := range r.Assets {
		row := &r.Assets[i]
		switch row.Eligibility {
		case "eligible":
			r.ReadyAssets++
		case "pending":
			r.PendingAssets++
		case "ineligible":
			r.IneligibleAssets++
		}
		for _, issue := range row.Issues {
			r.Issues = appendIssue(r.Issues, issue)
		}
	}
	r.SignalReady = r.PendingAssets == 0 && r.ReadyAssets > 0
	if c.Mode == "monthly" && !r.Stop.Triggered && r.Stop.CashLockedUntil <= input.Now && r.ReadyAssets+r.PendingAssets > 0 {
		// A monthly execution is a separate prerequisite even when a signal
		// asset failed first. No number of retries makes an unfinished day close.
		target := b.ExecutionTime
		if r.ExecutionTime > target {
			target = r.ExecutionTime
		}
		if target > b.LatestCompletedTime {
			blocking := !r.SignalReady || (r.Recommendation.Action != "HOLD" && r.Recommendation.Action != "STAY IN CASH")
			issue := DataIssue{Stage: "execution", Code: "waiting_close", Dates: []int64{target}, Count: 1, AvailableAt: target + Day, Message: "The modeled monthly execution candle has not completed", Action: fmt.Sprintf("Wait until %s, then Recalculate. For a signal-only review now, choose Latest completed candles; that does not authorize an extra monthly trade.", diagnosticTime(target+Day)), Blocking: blocking}
			r.Issues = appendIssue(r.Issues, issue)
		} else if r.SignalReady {
			for _, id := range executionAssets(*r, c) {
				for i := range r.Assets {
					row := &r.Assets[i]
					if row.Asset.ID != id {
						continue
					}
					for _, a := range input.Assets {
						if a.Asset.ID != id {
							continue
						}
						issue := executionIssue(a, *row, b)
						if issue != nil {
							row.Issues = appendIssue(row.Issues, *issue)
							r.Issues = appendIssue(r.Issues, *issue)
						}
						break
					}
				}
			}
		}
	}
	if r.Stop.Triggered && !r.Stop.ExitReady {
		issue := DataIssue{Stage: "execution", Code: "stop_exit_unavailable", AssetID: c.CurrentHolding, Message: "The trailing-stop exit requires the following completed trading close", Action: r.Stop.Reason, Blocking: true}
		if r.Stop.ExitTime > 0 {
			issue.Dates = []int64{r.Stop.ExitTime}
			issue.Count = 1
			if r.Stop.ExitTime > b.LatestCompletedTime {
				issue.Code = "waiting_close"
				issue.AvailableAt = r.Stop.ExitTime + Day
				issue.Action = "Wait for the specified trading candle to complete, then Recalculate. Do not substitute an intraday price."
			}
		}
		r.Issues = appendIssue(r.Issues, issue)
	}
	if c.CurrentHolding == "CASH" {
		r.Issues = appendIssue(r.Issues, DataIssue{Stage: "stop", Code: "stop_inactive", Message: "The optional trailing stop is inactive while holding cash", Action: "No high-water mark or invested-period history is required while entirely in cash.", Blocking: false})
	} else if !r.Stop.Evaluated {
		missing := []string{}
		if c.HighWatermark == nil {
			missing = append(missing, "invested-period high-water mark")
		}
		if c.EquityTime == 0 {
			missing = append(missing, "latest completed portfolio equity candle date")
		}
		if c.WatermarkTime == 0 {
			missing = append(missing, "preceding trading-close date through which the high-water mark is known")
		}
		action := r.Stop.Reason
		if len(missing) > 0 {
			action = "In Optional invested-period history, provide the " + strings.Join(missing, ", ") + ". The portfolio value must be actual equity at that closing date. This optional stop input does not block momentum ranking."
		}
		r.Issues = appendIssue(r.Issues, DataIssue{Stage: "stop", Code: "portfolio_state_missing", AssetID: c.CurrentHolding, Message: "The optional trailing stop cannot be evaluated", Action: action, Blocking: false})
	}
	if !r.Portfolio.Available && r.Recommendation.Action != "ANALYSIS PENDING" {
		r.Issues = appendIssue(r.Issues, DataIssue{Stage: "portfolio", Code: "portfolio_estimate_unavailable", Message: r.Portfolio.Reason, Action: "Provide portfolio equity at the modeled completed execution close; do not substitute a balance from another date.", Blocking: false})
	}
	if r.Recommendation.Action == "ANALYSIS PENDING" {
		if r.PendingAssets > 0 {
			labels := []string{}
			for _, row := range r.Assets {
				if row.Eligibility == "pending" {
					labels = append(labels, row.Asset.Symbol+" ("+row.Asset.Exchange+" · "+row.Asset.NativeID+")")
				}
			}
			r.Recommendation.Reason = fmt.Sprintf("%d of %d selected instruments have eligible signals. Ranking is blocked by %s; see the exact data requirements below.", r.ReadyAssets, len(r.Assets), strings.Join(labels, ", "))
		} else {
			for _, issue := range r.Issues {
				if issue.Stage == "execution" && issue.Blocking {
					r.Recommendation.Reason = fmt.Sprintf("%d of %d selected instruments have eligible signals. %s.", r.ReadyAssets, len(r.Assets), issueSummary(issue))
					if issue.AvailableAt > 0 {
						r.Recommendation.Reason += " Available no earlier than " + diagnosticTime(issue.AvailableAt) + "."
					}
					break
				}
			}
		}
	}
}

func executionAssets(r Result, c Config) []string {
	if !r.SignalReady || len(r.Assets) == 0 {
		return nil
	}
	winner := r.Assets[0]
	ids := []string{}
	target := "CASH"
	if winner.Return90d != nil && *winner.Return90d > 0 {
		target = winner.Asset.ID
	}
	if target == c.CurrentHolding {
		return nil
	}
	if c.CurrentHolding != "CASH" {
		ids = append(ids, c.CurrentHolding)
	}
	if target != "CASH" {
		ids = append(ids, target)
	}
	return ids
}

func executionIssue(a AssetInput, row AssetMomentumResult, b Bounds) *DataIssue {
	if row.ExecutionPrice != nil && row.EstimatedUSDPrice != nil {
		return nil
	}
	target := row.ExecutionTime
	if target == 0 {
		issue := dataIssue(a.Asset, "execution", "calendar_unavailable", "The verified calendar cannot establish an execution trading date", "Retrieve a verified trading calendar covering the monthly execution boundary.", true)
		return &issue
	}
	if target > b.LatestCompletedTime {
		issue := dataIssue(a.Asset, "execution", "waiting_close", "The modeled execution trading candle has not completed", "Wait for this candle to complete, then Recalculate; a retry before its close cannot supply a completed price.", true, target)
		issue.AvailableAt = target + Day
		return &issue
	}
	valid, _, _, issues := inspectSignal(a, target, target)
	if len(issues) > 0 {
		issue := issues[0]
		issue.Stage = "execution"
		return &issue
	}
	if bar, ok := valid[target]; ok {
		if _, ok := usdPrice(a, bar); !ok {
			issue := dataIssue(a.Asset, "execution", "currency_conversion_missing", "A dated quote-to-USD conversion is unavailable at the modeled execution close", "Retrieve the verified conversion candle for this exact execution date, then Recalculate.", true, target)
			return &issue
		}
	}
	issue := dataIssue(a.Asset, "execution", "execution_price_missing", "The modeled execution close is unavailable", "Retry this exact market's D1 candle for the execution date; the signal ranking does not supply an execution price.", true, target)
	return &issue
}
