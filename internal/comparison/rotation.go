package comparison

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
	"cryptodesk/internal/rotation"
)

// RotationCalendarSource can supply a verified historical schedule. Current
// market-hours labels, missing candles and ticker names never establish one.
type RotationCalendarSource interface {
	RotationCalendar(context.Context, domain.FeedKey, int64, int64) (rotation.Calendar, error)
}

type RotationProgress struct {
	RequestID string `json:"requestId"`
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	Message   string `json:"message"`
}

func (m *Manager) RotationProgress(id string) RotationProgress {
	m.mu.Lock()
	defer m.mu.Unlock()
	if progress, ok := m.rotationProgress[id]; ok {
		return progress
	}
	return RotationProgress{RequestID: id, Message: "Preparing analysis"}
}

func (m *Manager) rotationOperation(parent context.Context, id string, total int) (context.Context, func(), error) {
	if len(id) == 0 || len(id) > 96 {
		return nil, nil, errors.New("Rotation request identity must be 1–96 bytes")
	}
	if parent == nil {
		parent = context.Background()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, nil, errors.New("Comparison is closed")
	}
	if at, ok := m.snapshotCancelled[id]; ok && m.opts.Now().Sub(at) <= 10*time.Minute {
		return nil, nil, context.Canceled
	}
	if len(m.rotationRequests) > 0 {
		return nil, nil, errors.New("A rotation analysis is already running")
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	stop := context.AfterFunc(m.ctx, cancel)
	current := &request{cancel: cancel}
	if m.rotationRequests == nil {
		m.rotationRequests = map[string]*request{}
	}
	if m.rotationProgress == nil {
		m.rotationProgress = map[string]RotationProgress{}
	}
	// Keep progress bounded; completed reports are only needed by the dialog
	// that initiated them. An independent request never cancels chart work.
	if len(m.rotationProgress) >= 8 {
		m.rotationProgress = map[string]RotationProgress{}
	}
	m.rotationRequests[id] = current
	m.rotationProgress[id] = RotationProgress{RequestID: id, Total: total, Message: "Resolving selected markets and currency conversions"}
	m.wg.Add(1)
	return ctx, func() {
		stop()
		cancel()
		m.mu.Lock()
		if m.rotationRequests[id] == current {
			delete(m.rotationRequests, id)
		}
		m.mu.Unlock()
		m.wg.Done()
	}, nil
}

func rotationAsset(asset Asset) rotation.Asset {
	return rotation.Asset{ID: asset.ID, Symbol: asset.Symbol, Exchange: asset.Exchange, Market: asset.Market, NativeID: asset.NativeID, QuoteAsset: asset.QuoteAsset}
}

// AnalyzeRotation owns only read-only public catalog/history work. Calculation
// is delegated to the transport-independent engine; no broker is consulted.
func (m *Manager) AnalyzeRotation(parent context.Context, id string, selections []string, config rotation.Config) (rotation.Result, error) {
	view, err := normalizeView(View{Weeks: 1, Assets: selections})
	if err != nil {
		return rotation.Result{}, err
	}
	if len(view.Assets) == 0 {
		return rotation.Result{}, errors.New("Select at least one instrument for 90-Day Rotation")
	}
	for _, selection := range view.Assets {
		if !validMarketID(selection) {
			return rotation.Result{}, errors.New("Rotation requires the exact instrument and exchange currently selected; resolve or retry the Comparison catalog first")
		}
	}
	config, err = rotation.ValidateConfig(config)
	if err != nil {
		return rotation.Result{}, err
	}
	if config.CurrentHolding != "CASH" {
		found := false
		for _, selection := range view.Assets {
			found = found || selection == config.CurrentHolding
		}
		if !found {
			return rotation.Result{}, errors.New("Current holding must be CASH or one of the selected instruments")
		}
	}
	now := m.opts.Now().UTC().Unix()
	bounds, err := rotation.SignalBounds(now, config.Mode)
	if err != nil {
		return rotation.Result{}, err
	}
	for _, at := range []int64{config.EquityTime, config.WatermarkTime, config.StopTriggeredTime, config.LastStopExitTime} {
		if at > bounds.LatestCompletedTime {
			return rotation.Result{}, errors.New("Portfolio state cannot use unfinished daily closes")
		}
	}
	from := bounds.SignalStart - 32*day // Includes preceding trading closes over closures.
	if from < 0 {
		from = 0
	}
	last := now/day*day - day
	ctx, done, err := m.rotationOperation(parent, id, len(view.Assets))
	if err != nil {
		return rotation.Result{}, err
	}
	defer done()
	catalog, err := m.loadCatalog(ctx)
	if err != nil {
		return rotation.Result{}, err
	}
	available := map[string]Asset{}
	for _, asset := range append(cloneAssets(catalog.Assets), catalog.Markets...) {
		available[asset.ID] = asset
	}
	// These are the existing market service's cached instrument requests. Keep
	// native metadata private; listing dates require explicit provider evidence.
	metadata := map[domain.FeedKey]domain.Instrument{}
	discoveryFailures := map[string]error{}
	for _, provider := range publicProviders {
		items, e := m.opts.Source.Instruments(ctx, provider)
		if e != nil {
			discoveryFailures[provider] = e
			continue
		}
		for _, item := range items {
			key := domain.FeedKey{Exchange: provider, Market: item.Market, Instrument: item.NativeID, Timeframe: "1d"}
			metadata[key] = item
			if item.ProviderMetadata["catalogWarning"] != "" {
				discoveryFailures[provider] = errors.New(item.ProviderMetadata["catalogWarning"])
			}
		}
	}
	if err = ctx.Err(); err != nil {
		return rotation.Result{}, err
	}
	inputs := make([]rotation.AssetInput, len(view.Assets))
	fx := newRotationFX(m, ctx, id, catalog.Markets, from, last)
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	seen := map[domain.FeedKey]bool{}
	for i, selection := range view.Assets {
		asset, found := available[selection]
		if !found || asset.FeedKey == nil {
			inputs[i] = rotation.AssetInput{Asset: rotationAsset(unavailableSelection(selection)), DataStatus: "ineligible", Reason: "Instrument is unavailable in the verified catalog"}
			provider := strings.Split(selection, "|")[0]
			if discoveryFailures[provider] != nil || !strings.Contains(selection, "|") && catalog.AutoError != "" {
				inputs[i].DataStatus = "pending"
				inputs[i].Reason = "Provider discovery is incomplete; the selected market's availability is unknown"
			}
			continue
		}
		inputs[i] = rotation.AssetInput{Asset: rotationAsset(asset), DataStatus: "ready"}
		if seen[*asset.FeedKey] {
			inputs[i].DataStatus = "ineligible"
			inputs[i].Reason = "Duplicate exact source market"
			continue
		}
		seen[*asset.FeedKey] = true
		workers.Add(1)
		go func(i int, asset Asset) {
			defer workers.Done()
			defer func() {
				m.mu.Lock()
				progress := m.rotationProgress[id]
				progress.Completed++
				progress.Message = fmt.Sprintf("Checked %d of %d selected instruments", progress.Completed, progress.Total)
				m.rotationProgress[id] = progress
				m.mu.Unlock()
			}()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			input := &inputs[i]
			fail := func(code string, e error) {
				input.DataStatus = "pending"
				input.Reason = e.Error()
				input.Issues = append(input.Issues, rotation.DataIssue{Stage: "signal", Code: code, AssetID: asset.ID, FromTime: bounds.SignalStart, ToTime: bounds.SignalEnd, Message: e.Error(), Action: "Retry this exact market after resolving the provider error. Do not substitute another exchange's candles.", Blocking: true})
				if exchange.ErrorKind(e) == "unknownInstrument" || exchange.ErrorKind(e) == "unsupportedInterval" {
					input.DataStatus = "ineligible"
					input.Issues[len(input.Issues)-1].Blocking = false
					input.Issues[len(input.Issues)-1].Action = "This exact instrument or D1 interval is unsupported; choose another market explicitly if desired."
				}
			}
			item, ok := metadata[*asset.FeedKey]
			if !ok {
				fail("metadata_unavailable", errors.New("Instrument metadata could not be verified"))
				return
			}
			input.FirstAvailableTime = rotationFirstAvailable(item.ProviderMetadata)
			if calendar, ok := m.opts.Source.(RotationCalendarSource); ok {
				value, e := calendar.RotationCalendar(ctx, *asset.FeedKey, from, last+day)
				if e != nil {
					fail("calendar_unavailable", e)
					return
				}
				input.Calendar = value
			} else {
				input.Calendar = rotationVenueCalendar(*asset.FeedKey, item, from, last+day)
			}
			bars, e := m.dailyHistory(ctx, fmt.Sprintf("%s/asset%d", id, i), asset, from, last, true)
			if e != nil {
				fail("history_retrieval_failed", e)
				return
			}
			input.Bars = bars
			sort.Slice(input.Bars, func(i, j int) bool { return input.Bars[i].Time < input.Bars[j].Time })
			input.FX, e = fx.rates(asset.QuoteAsset)
			if e != nil {
				input.Issues = append(input.Issues, rotation.DataIssue{Stage: "signal", Code: "currency_conversion_failed", AssetID: asset.ID, FromTime: bounds.SignalStart, ToTime: bounds.SignalEnd, Message: e.Error(), Action: "Resolve the verified dated quote-to-USD conversion source and retry. Asset candles alone cannot replace a missing conversion rate.", Blocking: true})
			}
		}(i, asset)
	}
	workers.Wait()
	if err = ctx.Err(); err != nil {
		return rotation.Result{}, err
	}
	result, err := rotation.Analyze(rotation.Input{Now: now, Assets: inputs, Config: config})
	if err == nil {
		result.Warnings = append(result.Warnings, "The universe is the current selected catalog, not a historical universe. Estimates are hypothetical fully collateralized 1× long exposures; funding, slippage and currency-conversion fees are not modeled.")
		result.Warnings = append(result.Warnings, fx.sources()...)
	}
	m.mu.Lock()
	m.rotationProgress[id] = RotationProgress{RequestID: id, Completed: len(view.Assets), Total: len(view.Assets), Message: "Analysis complete"}
	m.mu.Unlock()
	return result, err
}

func rotationVenueCalendar(key domain.FeedKey, item domain.Instrument, from, to int64) rotation.Calendar {
	meta := item.ProviderMetadata
	knownVenue := false
	for _, provider := range publicProviders {
		knownVenue = knownVenue || provider == key.Exchange
	}
	// Builder venues or explicitly session-based products need the provider's
	// historical schedule. A guessed Monday–Friday calendar is insufficient.
	// Venue trades, not the underlying stock/commodity's oracle/index sessions,
	// define D1 completeness. Reviewed primary policies include Binance's
	// https://www.binance.com/en/support/announcement/detail/ecf7318c0d434c339e80878588e700d0
	// and Bybit's contract terms §4.3.7 (24/7 subject to interruptions):
	// https://www.bybit.com/common-static/compliance/legal/BYBIT/63338e01e157bb7aac3f3f893aa896e7.pdf
	// Interruptions remain missing data; they are never inferred as closures.
	unknown := strings.Contains(key.Instrument, ":") || meta["tradingCalendar"] == "scheduled" || meta["marketHoursStatus"] != "" || meta["calendar"] == "unknown"
	if !knownVenue || unknown || key.Market != "spot" && key.Market != "perpetual" {
		return rotation.Calendar{Kind: "unknown"}
	}
	return rotation.Calendar{Kind: "continuous", Verified: true, From: from, To: to}
}

// Only documented metadata keys supplied by a source prove listing history.
// The first candle observed in a bounded history response never proves it.
func rotationFirstAvailable(meta map[string]string) int64 {
	if value := meta["firstDailyCandleUTC"]; value != "" {
		if at, e := time.Parse("2006-01-02", value); e == nil {
			return at.Unix()
		}
	}
	return 0
}

type rotationFXLeg struct {
	asset   Asset
	inverse bool
}
type rotationFXResult struct {
	rates  []rotation.FXClose
	err    error
	source string
}
type rotationFX struct {
	m          *Manager
	ctx        context.Context
	id         string
	markets    []Asset
	from, last int64
	mu         sync.Mutex
	loaded     map[string]rotationFXResult
}

func newRotationFX(m *Manager, ctx context.Context, id string, markets []Asset, from, last int64) *rotationFX {
	return &rotationFX{m: m, ctx: ctx, id: id, markets: cloneAssets(markets), from: from, last: last, loaded: map[string]rotationFXResult{}}
}

func (fx *rotationFX) path(quote string, seen map[string]bool) []rotationFXLeg {
	if quote == "USD" {
		return []rotationFXLeg{}
	}
	if seen[quote] || len(seen) >= 3 {
		return nil
	}
	nextSeen := map[string]bool{}
	for k, v := range seen {
		nextSeen[k] = v
	}
	nextSeen[quote] = true
	type edge struct {
		leg  rotationFXLeg
		next string
	}
	edges := []edge{}
	for _, asset := range fx.markets {
		if asset.Market != "spot" || asset.FeedKey == nil || !usdQuote(asset.Symbol) || !usdQuote(asset.QuoteAsset) {
			continue
		}
		if asset.Symbol == quote {
			edges = append(edges, edge{rotationFXLeg{asset: asset}, asset.QuoteAsset})
		}
		if asset.QuoteAsset == quote {
			edges = append(edges, edge{rotationFXLeg{asset: asset, inverse: true}, asset.Symbol})
		}
	}
	sort.Slice(edges, func(i, j int) bool {
		if (edges[i].next == "USD") != (edges[j].next == "USD") {
			return edges[i].next == "USD"
		}
		return edges[i].leg.asset.ID < edges[j].leg.asset.ID
	})
	for _, edge := range edges {
		tail := fx.path(edge.next, nextSeen)
		if tail != nil {
			return append([]rotationFXLeg{edge.leg}, tail...)
		}
	}
	return nil
}
func (fx *rotationFX) rates(quote string) ([]rotation.FXClose, error) {
	if quote == "USD" {
		return nil, nil
	}
	// At most three conversion currencies; serialize their bounded reads to
	// avoid duplicate FX requests while asset histories load concurrently.
	fx.mu.Lock()
	defer fx.mu.Unlock()
	if result, ok := fx.loaded[quote]; ok {
		return append([]rotation.FXClose(nil), result.rates...), result.err
	}
	path := fx.path(quote, map[string]bool{})
	if path == nil {
		e := fmt.Errorf("No verified daily %s-to-USD conversion market is available; stablecoin parity was not assumed", quote)
		fx.loaded[quote] = rotationFXResult{err: e}
		return nil, e
	}
	values := map[int64]float64{}
	for at := fx.from; at <= fx.last; at += day {
		values[at] = 1
	}
	names := []string{}
	for i, leg := range path {
		bars, e := fx.m.rotationPriceHistory(fx.ctx, fmt.Sprintf("%s/fx%s%d", fx.id, quote, i), leg.asset, fx.from, fx.last)
		if e != nil {
			e = fmt.Errorf("%s-to-USD conversion from %s %s: %w", quote, leg.asset.Exchange, leg.asset.NativeID, e)
			fx.loaded[quote] = rotationFXResult{err: e}
			return nil, e
		}
		for at, value := range values {
			bar, ok := bars[at]
			if !ok || bar.Synthetic || bar.Approximate {
				delete(values, at)
				continue
			}
			rate := bar.Close
			if leg.inverse {
				rate = 1 / rate
			}
			value *= rate
			if value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
				delete(values, at)
			} else {
				values[at] = value
			}
		}
		names = append(names, leg.asset.Exchange+" "+leg.asset.NativeID)
	}
	result := rotationFXResult{source: quote + " normalized to USD using completed daily closes from " + strings.Join(names, " → ")}
	for at, value := range values {
		result.rates = append(result.rates, rotation.FXClose{Time: at, USDPerQuote: value})
	}
	sort.Slice(result.rates, func(i, j int) bool { return result.rates[i].Time < result.rates[j].Time })
	fx.loaded[quote] = result
	return append([]rotation.FXClose(nil), result.rates...), nil
}

// Conversion uses the same completed authoritative prices as the rotation
// signal. Keep retrieval shared while excluding volume from this strategy's
// validation; ordinary Snapshot/export callers retain full OHLCV validation.
func (m *Manager) rotationPriceHistory(ctx context.Context, id string, asset Asset, from, last int64) (map[int64]domain.Candle, error) {
	bars, err := m.dailyHistory(ctx, id, asset, from, last, true)
	if err != nil {
		return nil, err
	}
	prices := make(map[int64]domain.Candle, len(bars))
	seen := make(map[int64]bool, len(bars))
	for _, bar := range bars {
		if bar.Time%day != 0 || rotation.ValidatePriceCandle(bar) != nil {
			return nil, errors.New("Provider returned an invalid daily price candle")
		}
		if seen[bar.Time] {
			return nil, errors.New("Provider returned duplicate daily candles")
		}
		seen[bar.Time] = true
		if bar.Closed && bar.Quality == "authoritative" {
			prices[bar.Time] = bar
		}
	}
	return prices, nil
}

func (fx *rotationFX) sources() []string {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	values := []string{}
	for _, result := range fx.loaded {
		if result.source != "" {
			values = append(values, result.source)
		}
	}
	sort.Strings(values)
	return values
}
