package rotation

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"cryptodesk/internal/domain"
)

type Bounds struct {
	ReviewTime          int64
	SignalStart         int64
	SignalEnd           int64
	NextReviewTime      int64
	ExecutionTime       int64
	LatestCompletedTime int64
}

func monthAfter(at int64) int64 {
	t := time.Unix(at, 0).UTC()
	return time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC).Unix()
}

func SignalBounds(now int64, mode string) (Bounds, error) {
	if now < 123*Day || now > 32503680000 {
		return Bounds{}, errors.New("Rotation analysis requires a valid current UTC timestamp")
	}
	if mode == "" {
		mode = "latest"
	}
	if mode != "latest" && mode != "monthly" {
		return Bounds{}, errors.New("Choose latest completed candles or scheduled monthly rotation")
	}
	t := time.Unix(now, 0).UTC()
	boundary := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC).Unix()
	latest := now - now%Day - Day
	end, execution := latest, latest
	if mode == "monthly" {
		end = boundary - Day
		execution = boundary
	}
	return Bounds{ReviewTime: boundary, SignalStart: end - MomentumDays*Day, SignalEnd: end, NextReviewTime: monthAfter(now), ExecutionTime: execution, LatestCompletedTime: latest}, nil
}

func finite(v float64) bool  { return !math.IsNaN(v) && !math.IsInf(v, 0) }
func ptr(v float64) *float64 { return &v }

func ValidateConfig(c Config) (Config, error) {
	if c.Mode == "" {
		c.Mode = "latest"
	}
	if c.CurrentHolding == "" {
		c.CurrentHolding = "CASH"
	}
	if c.Mode != "latest" && c.Mode != "monthly" {
		return c, errors.New("Choose latest completed candles or scheduled monthly rotation")
	}
	if !finite(c.PortfolioValue) || c.PortfolioValue <= 0 || c.PortfolioValue > 1e18 {
		return c, errors.New("Portfolio value must be positive and at most 1e18 USD")
	}
	if !finite(c.FeePercent) || c.FeePercent < 0 || c.FeePercent >= 100 {
		return c, errors.New("Trading fee per side must be at least zero and below 100 percent")
	}
	if !finite(c.TrailingStopPercent) || c.TrailingStopPercent <= 0 || c.TrailingStopPercent > 100 {
		return c, errors.New("Trailing stop must be above zero and at most 100 percent")
	}
	if c.HighWatermark != nil && (!finite(*c.HighWatermark) || *c.HighWatermark <= 0 || *c.HighWatermark > 1e18) {
		return c, errors.New("High-water mark must be positive and at most 1e18 USD")
	}
	for _, at := range []int64{c.EquityTime, c.WatermarkTime, c.StopTriggeredTime, c.LastStopExitTime} {
		if at < 0 || at%Day != 0 || at > 32503680000 {
			return c, errors.New("Portfolio state dates must be UTC daily candle dates")
		}
	}
	if c.StopTriggeredTime > 0 && (c.HighWatermark == nil || c.CurrentHolding == "CASH" || c.EquityTime == 0 || c.WatermarkTime == 0 || c.StopTriggeredTime < c.WatermarkTime || c.StopTriggeredTime > c.EquityTime) {
		return c, errors.New("A witnessed stop trigger must be consistent with the provided current or preceding completed portfolio close")
	}
	return c, nil
}

// Analyze uses only supplied observations. Ranking is in actual USD-normalized
// daily closes, never implicit stablecoin parity or an alternative instrument.
func Analyze(input Input) (Result, error) {
	c, err := ValidateConfig(input.Config)
	if err != nil {
		return Result{}, err
	}
	b, err := SignalBounds(input.Now, c.Mode)
	if err != nil {
		return Result{}, err
	}
	if len(input.Assets) == 0 {
		return Result{}, errors.New("Select at least one instrument for 90-Day Rotation")
	}
	if len(input.Assets) > 20 {
		return Result{}, errors.New("Rotation analysis supports at most 20 selected instruments")
	}
	for _, at := range []int64{c.EquityTime, c.WatermarkTime, c.StopTriggeredTime, c.LastStopExitTime} {
		if at > b.LatestCompletedTime {
			return Result{}, errors.New("Portfolio state cannot use unfinished daily closes")
		}
	}
	r := Result{Mode: c.Mode, AsOf: input.Now, ReviewTime: b.ReviewTime, SignalStart: b.SignalStart, SignalEnd: b.SignalEnd, NextReviewTime: b.NextReviewTime, ExecutionTime: b.ExecutionTime, ExecutionReady: b.ExecutionTime <= b.LatestCompletedTime, Assets: []AssetMomentumResult{}, Warnings: []string{}}
	// Monthly prices model the candle labelled T and are available only after
	// its close at T+24h. An older result never authorizes a mid-month order.
	r.MonthlyActionAllowed = c.Mode == "monthly" && input.Now >= b.ReviewTime+Day && input.Now < b.ReviewTime+2*Day
	seen := map[string]bool{}
	heldIndex := -1
	for i, a := range input.Assets {
		if a.Asset.ID == "" || seen[a.Asset.ID] {
			return Result{}, errors.New("Rotation instruments need distinct exact source identities")
		}
		seen[a.Asset.ID] = true
		if a.Asset.ID == c.CurrentHolding {
			heldIndex = i
		}
		r.Assets = append(r.Assets, momentum(a, b, c.Mode))
	}
	if c.CurrentHolding != "CASH" && heldIndex < 0 {
		return Result{}, errors.New("Current holding must be CASH or one of the selected instruments")
	}
	sort.SliceStable(r.Assets, func(i, j int) bool {
		a, z := r.Assets[i], r.Assets[j]
		if a.Eligibility != "eligible" || z.Eligibility != "eligible" {
			return a.Eligibility == "eligible" && z.Eligibility != "eligible"
		}
		return *a.Return90d > *z.Return90d
	})
	pending := false
	rank := 0
	for i := range r.Assets {
		if r.Assets[i].Eligibility == "eligible" {
			rank++
			r.Assets[i].Rank = rank
		}
		pending = pending || r.Assets[i].Eligibility == "pending"
	}
	r.Recommendation = Recommendation{CurrentHolding: c.CurrentHolding, Steps: []string{}}
	if pending {
		r.Recommendation.Action = "ANALYSIS PENDING"
		r.Recommendation.Reason = "Required market data is temporarily unavailable and could change the ranking. Retry the analysis."
	} else if rank == 0 {
		r.Recommendation.Action = "ANALYSIS PENDING"
		r.Recommendation.Reason = "No selected instrument has a complete eligible 90-calendar-day history."
	} else {
		winner := r.Assets[0]
		if *winner.Return90d > 0 {
			asset := winner.Asset
			r.Recommendation.Instrument = &asset
			r.Recommendation.AllocationPercent = 100
			if c.CurrentHolding == asset.ID {
				r.Recommendation.Action = "HOLD"
				r.Recommendation.Reason = "The current holding is already the positive-momentum leader; switching is unnecessary."
			} else if c.CurrentHolding == "CASH" {
				r.Recommendation.Action = "BUY"
				r.Recommendation.Reason = "Allocate 100% to the eligible instrument with the highest strictly positive 90-day return."
			} else {
				r.Recommendation.Action = "SELL & BUY"
				r.Recommendation.Reason = "Switch the entire holding to the new positive-momentum leader."
			}
		} else if c.CurrentHolding == "CASH" {
			r.Recommendation.Action = "STAY IN CASH"
			r.Recommendation.AllocationPercent = 100
			r.Recommendation.Reason = "Every eligible instrument has zero or negative 90-day momentum."
		} else {
			r.Recommendation.Action = "SELL TO CASH"
			r.Recommendation.AllocationPercent = 100
			r.Recommendation.Reason = "Every eligible instrument has zero or negative 90-day momentum."
		}
	}
	r.Stop = evaluateStop(c, input.Assets, heldIndex, b, input.Now)
	if r.Stop.CashLockedUntil > input.Now {
		r.Recommendation.Action = "STAY IN CASH"
		r.Recommendation.Instrument = nil
		r.Recommendation.AllocationPercent = 100
		r.Recommendation.Reason = "A prior trailing-stop exit keeps the strategy in cash until the next scheduled monthly review."
	}
	if r.Stop.Triggered {
		r.Recommendation.Action = "SELL TO CASH"
		r.Recommendation.Instrument = nil
		r.Recommendation.AllocationPercent = 100
		r.Recommendation.Reason = "The completed-close trailing stop takes precedence over momentum rotation. Exit fully at the following completed trading-day close."
		r.ExecutionTime = r.Stop.ExitTime
		r.ExecutionReady = r.Stop.ExitReady
		r.MonthlyActionAllowed = false
	}
	if !r.Stop.Evaluated && c.CurrentHolding != "CASH" {
		r.Warnings = append(r.Warnings, r.Stop.Reason)
	}
	if c.Mode == "monthly" && !r.Stop.Triggered {
		resolveExecution(&r, input.Assets, c, b)
	}
	if c.Mode == "monthly" && !r.ExecutionReady && r.Recommendation.Action != "ANALYSIS PENDING" && r.Recommendation.Action != "HOLD" && r.Recommendation.Action != "STAY IN CASH" && !r.Stop.Triggered {
		r.Recommendation.Action = "ANALYSIS PENDING"
		r.Recommendation.Reason = "The monthly signal is known, but its modeled execution candle at T has not completed. No future execution price was used."
	}
	if c.Mode == "monthly" && r.Recommendation.Instrument != nil && r.Recommendation.Action != "HOLD" && !r.Stop.Triggered {
		for _, row := range r.Assets {
			if row.Asset.ID == r.Recommendation.Instrument.ID && (row.ExecutionPrice == nil || row.EstimatedUSDPrice == nil) {
				r.Recommendation.Action = "ANALYSIS PENDING"
				r.Recommendation.Reason = "The monthly signal is known, but the winning instrument's modeled execution close or dated currency conversion is unavailable."
			}
		}
	}
	if c.Mode == "monthly" && c.CurrentHolding != "CASH" && (r.Recommendation.Action == "SELL & BUY" || r.Recommendation.Action == "SELL TO CASH") && !r.Stop.Triggered {
		for _, row := range r.Assets {
			if row.Asset.ID == c.CurrentHolding && (row.ExecutionPrice == nil || row.EstimatedUSDPrice == nil) {
				r.Recommendation.Action = "ANALYSIS PENDING"
				r.Recommendation.Reason = "The monthly sale cannot be modeled because the current holding's execution close or dated currency conversion is unavailable."
			}
		}
	}
	if r.Recommendation.Action == "ANALYSIS PENDING" {
		r.Recommendation.Instrument = nil
		r.Recommendation.AllocationPercent = 0
	}
	r.Portfolio = estimate(c, r)
	if c.CurrentHolding == "CASH" && r.Recommendation.Action == "BUY" && r.Portfolio.Available {
		r.Stop.HighWatermark = ptr(r.Portfolio.ValueAfterFees)
		r.Stop.Reason = "A new invested period from cash starts its high-water mark at hypothetical post-fee closing equity. Direct asset switches preserve an existing high-water mark."
	}
	r.Recommendation.Steps = nextSteps(c, r)
	r.Warnings = append(r.Warnings, "All prices, quantities and fees are hypothetical estimates, not executable broker orders. Derivatives assume fully collateralized 1× long exposure; funding and slippage are not modeled.")
	return r, nil
}

// Resolve transaction ordering separately from the pre-review momentum signal.
// When calendars differ, a purchase cannot precede the current holding's sale.
func resolveExecution(r *Result, inputs []AssetInput, c Config, b Bounds) {
	transaction := r.Recommendation.Action == "BUY" || r.Recommendation.Action == "SELL & BUY" || r.Recommendation.Action == "SELL TO CASH"
	if !transaction {
		return
	}
	from := b.ReviewTime
	if c.CurrentHolding != "CASH" {
		for _, row := range r.Assets {
			if row.Asset.ID == c.CurrentHolding {
				if row.ExecutionTime > from {
					from = row.ExecutionTime
				}
				r.ExecutionReady = row.ExecutionPrice != nil && row.EstimatedUSDPrice != nil
				r.ExecutionTime = row.ExecutionTime
				break
			}
		}
	}
	if r.Recommendation.Instrument != nil {
		for i, row := range r.Assets {
			if row.Asset.ID == r.Recommendation.Instrument.ID {
				if row.ExecutionTime < from {
					for _, in := range inputs {
						if in.Asset.ID == row.Asset.ID {
							setExecution(&row, in, from, b.LatestCompletedTime)
							r.Assets[i] = row
							break
						}
					}
				}
				r.ExecutionTime = row.ExecutionTime
				r.ExecutionReady = r.ExecutionReady && row.ExecutionPrice != nil && row.EstimatedUSDPrice != nil
				break
			}
		}
	}
	r.MonthlyActionAllowed = r.ExecutionReady && r.ExecutionTime > 0 && r.AsOf >= r.ExecutionTime+Day && r.AsOf < r.ExecutionTime+2*Day
}

func validCalendar(cal Calendar, from, to int64) bool {
	if !cal.Verified || (cal.Kind != "continuous" && cal.Kind != "scheduled") || cal.From > from || cal.To < to || cal.From < 0 || cal.From%Day != 0 || cal.To%Day != 0 {
		return false
	}
	prev := int64(-1)
	for _, at := range cal.OpenDays {
		if at < cal.From || at >= cal.To || at%Day != 0 || at <= prev {
			return false
		}
		prev = at
	}
	return true
}
func tradingDay(cal Calendar, at int64) bool {
	if at < cal.From || at >= cal.To {
		return false
	}
	if cal.Kind == "continuous" {
		return true
	}
	i := sort.Search(len(cal.OpenDays), func(i int) bool { return cal.OpenDays[i] >= at })
	return i < len(cal.OpenDays) && cal.OpenDays[i] == at
}
func atOrBefore(cal Calendar, at int64) (int64, bool) {
	if at < cal.From || at >= cal.To {
		return 0, false
	}
	if cal.Kind == "continuous" {
		return at, true
	}
	i := sort.Search(len(cal.OpenDays), func(i int) bool { return cal.OpenDays[i] > at }) - 1
	if i < 0 {
		return 0, false
	}
	return cal.OpenDays[i], true
}
func after(cal Calendar, at int64) (int64, bool) {
	if cal.Kind == "continuous" {
		return at + Day, true
	}
	i := sort.Search(len(cal.OpenDays), func(i int) bool { return cal.OpenDays[i] > at })
	if i >= len(cal.OpenDays) {
		return 0, false
	}
	return cal.OpenDays[i], true
}

func candleMap(in AssetInput, from, to int64) (map[int64]domain.Candle, string) {
	result := map[int64]domain.Candle{}
	for _, bar := range in.Bars {
		if bar.Time < from || bar.Time > to {
			continue
		}
		if bar.Time%Day != 0 || bar.Validate() != nil {
			return nil, "Provider returned a missing or invalid daily candle"
		}
		if _, exists := result[bar.Time]; exists {
			return nil, "Provider returned duplicate daily candles"
		}
		if !bar.Closed || bar.Quality != "authoritative" {
			continue
		}
		if bar.Synthetic || bar.Approximate {
			return nil, "Synthetic or approximate candles cannot establish an authoritative momentum signal"
		}
		if in.Calendar.Kind == "continuous" && (bar.VolumeUnavailable || bar.Volume <= 0) {
			return nil, "A continuously traded market has a zero or unavailable-volume daily candle"
		}
		if !tradingDay(in.Calendar, bar.Time) {
			return nil, "Daily candles disagree with the verified trading calendar"
		}
		result[bar.Time] = bar
	}
	return result, ""
}
func usdPrice(a AssetInput, bar domain.Candle) (float64, bool) {
	if a.Asset.QuoteAsset == "USD" {
		return bar.Close, true
	}
	var rate *float64
	for _, f := range a.FX {
		if f.Time == bar.Time {
			if rate != nil || !finite(f.USDPerQuote) || f.USDPerQuote <= 0 {
				return 0, false
			}
			v := f.USDPerQuote
			rate = &v
		}
	}
	if rate == nil {
		return 0, false
	}
	price := bar.Close * *rate
	return price, finite(price) && price > 0
}

func momentum(a AssetInput, b Bounds, mode string) AssetMomentumResult {
	r := AssetMomentumResult{Asset: a.Asset, Completeness: "Unknown", Eligibility: "pending", Status: a.Reason, NormalizedQuote: "USD"}
	fail := func(status, reason string) AssetMomentumResult { r.Eligibility = status; r.Status = reason; return r }
	if a.DataStatus == "ineligible" {
		return fail("ineligible", a.Reason)
	}
	if a.DataStatus == "pending" {
		return fail("pending", a.Reason)
	}
	if a.FirstAvailableTime < 0 || a.FirstAvailableTime > b.LatestCompletedTime+Day || a.FirstAvailableTime%Day != 0 {
		return fail("pending", "Provider listing metadata is invalid or dated in the future")
	}
	if a.FirstAvailableTime > b.SignalStart {
		return fail("ineligible", "Recently listed instrument: verified history begins after the 90-calendar-day signal cutoff")
	}
	if !validCalendar(a.Calendar, b.SignalStart, b.SignalEnd+Day) {
		return fail("pending", "The instrument's historical trading calendar is unavailable or incomplete")
	}
	start, startOK := atOrBefore(a.Calendar, b.SignalStart)
	end, endOK := atOrBefore(a.Calendar, b.SignalEnd)
	if !startOK || !endOK {
		return fail("pending", "Verified calendar coverage cannot establish the trading close at or before a signal cutoff")
	}
	r.StartTime, r.EndTime = start, end
	bars, reason := candleMap(a, start, end)
	if reason != "" {
		return fail("pending", reason)
	}
	count := 0
	for at := start; at <= end; at += Day {
		if tradingDay(a.Calendar, at) {
			count++
			if _, ok := bars[at]; !ok {
				r.Completeness = fmt.Sprintf("Missing %s", time.Unix(at, 0).UTC().Format("2006-01-02"))
				return fail("pending", "Missing, provisional, unfinished or stale daily history on an expected trading date")
			}
		}
	}
	first, last := bars[start], bars[end]
	r.HistoricalPrice = ptr(first.Close)
	r.LatestPrice = ptr(last.Close)
	firstUSD, ok1 := usdPrice(a, first)
	lastUSD, ok2 := usdPrice(a, last)
	if !ok1 || !ok2 {
		return fail("pending", "Verified dated quote-to-USD normalization is unavailable; different quote currencies were not assumed equal")
	}
	ret := (lastUSD/firstUSD - 1) * 100
	if !finite(ret) {
		return fail("pending", "90-day return exceeds numeric bounds")
	}
	r.Return90d = ptr(ret)
	r.EstimatedUSDPrice = ptr(lastUSD)
	r.Completeness = fmt.Sprintf("Complete · %d trading closes", count)
	r.Eligibility = "eligible"
	r.Status = "Eligible · completed daily closes"
	if mode == "latest" {
		r.ExecutionTime = end
		r.ExecutionPrice = ptr(last.Close)
	} else {
		setExecution(&r, a, b.ExecutionTime, b.LatestCompletedTime)
	}
	return r
}

func setExecution(row *AssetMomentumResult, a AssetInput, target, latest int64) {
	row.ExecutionPrice = nil
	row.EstimatedUSDPrice = nil
	row.ExecutionTime = 0
	if !validCalendar(a.Calendar, target, target+Day) {
		return
	}
	execution, ok := after(a.Calendar, target-Day)
	if !ok {
		return
	}
	row.ExecutionTime = execution
	if execution > latest {
		return
	}
	prices, invalid := candleMap(a, execution, execution)
	if invalid != "" {
		return
	}
	if bar, exists := prices[execution]; exists {
		row.ExecutionPrice = ptr(bar.Close)
		if price, ok := usdPrice(a, bar); ok {
			row.EstimatedUSDPrice = ptr(price)
		}
	}
}

func evaluateStop(c Config, assets []AssetInput, held int, b Bounds, now int64) StopResult {
	r := StopResult{HighWatermark: c.HighWatermark, Reason: "Trailing stop cannot be evaluated: provide the invested-period high-water mark and dated completed closing portfolio state."}
	if c.CurrentHolding == "CASH" {
		r.Reason = "Trailing stop is inactive while entirely in cash."
		if c.LastStopExitTime > 0 {
			r.CashLockedUntil = monthAfter(c.LastStopExitTime + Day)
		}
		return r
	}
	if held < 0 {
		return r
	}
	a := assets[held]
	if c.HighWatermark == nil || c.EquityTime == 0 || c.WatermarkTime == 0 {
		return r
	}
	if !validCalendar(a.Calendar, c.WatermarkTime, b.LatestCompletedTime+Day) {
		r.Reason = "Trailing stop cannot be evaluated: the holding's daily trading calendar is not verified."
		return r
	}
	latest, ok := atOrBefore(a.Calendar, b.LatestCompletedTime)
	previous, okPrevious := atOrBefore(a.Calendar, c.EquityTime-Day)
	if !ok || !okPrevious || c.EquityTime != latest || c.WatermarkTime != previous {
		r.Reason = "Trailing stop cannot be evaluated: equity must be the latest completed trading close and the high-water mark must be known through its preceding trading close."
		return r
	}
	if !tradingDay(a.Calendar, c.EquityTime) {
		return r
	}
	high := math.Max(*c.HighWatermark, c.PortfolioValue)
	r.HighWatermark = ptr(high)
	level := high * (1 - c.TrailingStopPercent/100)
	r.StopLevel = ptr(level)
	r.EquityTime = c.EquityTime
	r.Evaluated = true
	r.Triggered = c.PortfolioValue <= level || c.StopTriggeredTime > 0
	r.Reason = "Evaluated using completed daily closing portfolio equity only; intraday movements are ignored. The high-water mark carries across direct asset switches."
	if r.Triggered {
		trigger := c.EquityTime
		if c.StopTriggeredTime > 0 {
			trigger = c.StopTriggeredTime
		}
		exit, known := after(a.Calendar, trigger)
		if !known {
			r.Reason = "Trailing stop triggered; its next trading close cannot yet be established from the verified calendar."
			return r
		}
		r.ExitTime = exit
		if exit <= b.LatestCompletedTime {
			bars, reason := candleMap(a, exit, exit)
			_, exists := bars[exit]
			r.ExitReady = reason == "" && exists
		}
		r.Reason = "Trailing stop triggered at a completed daily close. Exit at the following completed trading close; remain in cash until the next monthly review."
	}
	return r
}

func estimate(c Config, r Result) PortfolioEstimate {
	p := PortfolioEstimate{Reason: "Estimates are unavailable while the analysis or required execution price is pending."}
	if r.Recommendation.Action == "ANALYSIS PENDING" {
		return p
	}
	value := c.PortfolioValue
	fee := c.FeePercent / 100
	if r.Recommendation.Action == "HOLD" {
		p.Available = true
		p.ValueAfterFees = value
		p.Reason = "HOLD: no sale, purchase or trading fees."
		return p
	}
	if r.Recommendation.Action == "STAY IN CASH" {
		p.Available = true
		p.RemainingCash = value
		p.ValueAfterFees = value
		p.Reason = "Cash is retained without trading fees."
		return p
	}
	if r.Stop.Triggered && !r.Stop.ExitReady {
		p.Reason = "The stop exit is scheduled for a following daily close; its future price and proceeds are unknown."
		return p
	}
	if r.Stop.Triggered && r.Stop.ExitTime != c.EquityTime {
		p.Reason = "The modeled stop exit has a completed price, but portfolio equity at that historical exit is unavailable; current equity was not substituted."
		return p
	}
	if r.Mode == "monthly" && c.EquityTime > 0 && c.EquityTime != r.ExecutionTime {
		p.Reason = "Portfolio equity at the historical modeled execution is unavailable; explicitly dated current equity was not substituted."
		return p
	}
	budget := value
	if c.CurrentHolding != "CASH" {
		p.GrossSaleProceeds = value
		p.SellingFee = value * fee
		budget -= p.SellingFee
	}
	p.PurchaseBudget = budget
	if r.Recommendation.Action == "SELL TO CASH" {
		p.Available = true
		p.RemainingCash = budget
		p.ValueAfterFees = budget
		p.Reason = "Estimated full sale at the modeled completed-close portfolio value."
		return p
	}
	for _, row := range r.Assets {
		if r.Recommendation.Instrument != nil && row.Asset.ID == r.Recommendation.Instrument.ID {
			if row.EstimatedUSDPrice == nil || !finite(*row.EstimatedUSDPrice) || *row.EstimatedUSDPrice <= 0 || r.Mode == "monthly" && row.ExecutionPrice == nil {
				return p
			}
			notional := budget / (1 + fee)
			p.BuyingFee = budget - notional
			p.PurchasedUnits = notional / *row.EstimatedUSDPrice
			p.PurchasePrice = row.EstimatedUSDPrice
			p.RemainingCash = math.Max(0, budget-notional-p.BuyingFee)
			p.ValueAfterFees = notional + p.RemainingCash
			p.Available = finite(p.PurchasedUnits) && finite(p.ValueAfterFees)
			if !p.Available {
				return PortfolioEstimate{Reason: "Hypothetical units or value exceed numeric bounds; no estimate was produced."}
			}
			p.Reason = "Fees reserve both applicable sides; purchase notional plus buying fee fits within the available budget. Prices are normalized to USD."
			return p
		}
	}
	return p
}

func nextSteps(c Config, r Result) []string {
	s := []string{}
	if r.Recommendation.Action == "ANALYSIS PENDING" {
		return []string{"Retry missing or failed market data before changing allocation."}
	}
	if r.Recommendation.Action == "HOLD" {
		return []string{"Keep 100% in the current winning instrument; switching is unnecessary and incurs no trading fees.", "Review at the next scheduled monthly boundary, unless a confirmed daily trailing stop takes precedence."}
	}
	if r.Recommendation.Action == "STAY IN CASH" {
		return []string{"Keep 100% in cash (USD/USDT), with no new exposure.", "Wait until the next scheduled monthly review after a stop exit."}
	}
	if c.CurrentHolding != "CASH" {
		holding := c.CurrentHolding
		for _, row := range r.Assets {
			if row.Asset.ID == c.CurrentHolding {
				holding = row.Asset.NativeID + " on " + row.Asset.Exchange
				break
			}
		}
		s = append(s, "Sell 100% of the existing "+holding+" holding.")
	}
	if r.Recommendation.Instrument != nil {
		a := r.Recommendation.Instrument
		s = append(s, "Allocate 100% of the available balance after fees to "+a.NativeID+" on "+a.Exchange+" (fully collateralized 1× long exposure).")
	}
	if r.Portfolio.Available && r.Portfolio.PurchasePrice != nil {
		s = append(s, fmt.Sprintf("Hypothetical purchase: %.10g units at %.10g USD per unit; estimated selling fee %.10g USD and buying fee %.10g USD.", r.Portfolio.PurchasedUnits, *r.Portfolio.PurchasePrice, r.Portfolio.SellingFee, r.Portfolio.BuyingFee))
	}
	if r.Stop.Triggered && !r.Stop.ExitReady {
		s = append(s, "Wait for the following completed trading-day close; do not substitute an intraday price.")
	}
	if r.Recommendation.Instrument == nil {
		s = append(s, "Keep the sale proceeds entirely in cash.")
	} else {
		s = append(s, "Hold until the next scheduled monthly review unless the completed-close trailing stop is triggered.")
	}
	if r.Mode == "latest" && !r.Stop.Triggered {
		s = append(s, "This is an immediate analytical recommendation; the monthly strategy does not authorize an unscheduled rotation.")
	} else if !r.MonthlyActionAllowed && !r.Stop.Triggered {
		s = append(s, "This models the last scheduled monthly review, not permission for a new mid-month trade.")
	}
	return s
}
