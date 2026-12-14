// Package comparison compares genuine closed daily prices using a shared UTC
// baseline. It owns no provider connections, subscriptions or trading actions.
package comparison

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/market"
)

const day = int64(86400)
const MaxWeeks, MaxAssets = 104, 20

type View struct {
	Weeks      int               `json:"weeks"`
	Assets     []string          `json:"assets"`
	Strategies *StrategySettings `json:"strategies,omitempty"`
}
type StrategySettings struct {
	Strategy        string  `json:"strategy"`
	StartMonth      string  `json:"startMonth"`
	UniverseSize    int     `json:"universeSize"`
	StartingCapital float64 `json:"startingCapital"`
	PortfolioMode   string  `json:"portfolioMode"`
	DailyDefense    bool    `json:"dailyDefense"`
}
type Asset struct {
	ID            string          `json:"id,omitempty"`
	Symbol        string          `json:"symbol"`
	DisplaySymbol string          `json:"displaySymbol,omitempty"`
	Name          string          `json:"name"`
	Exchange      string          `json:"exchange"`
	Market        string          `json:"market"`
	NativeID      string          `json:"nativeId"`
	QuoteAsset    string          `json:"quoteAsset"`
	FeedKey       *domain.FeedKey `json:"feedKey,omitempty"`
}
type Catalog struct {
	Assets    []Asset  `json:"assets"`
	Markets   []Asset  `json:"markets"`
	Warnings  []string `json:"warnings"`
	AutoError string   `json:"autoError,omitempty"`
}
type Point struct {
	Time  int64    `json:"time"`
	Close *float64 `json:"close"`
	Pct   *float64 `json:"pct"`
}

// StrategyClose is an authoritative, positive-volume UTC daily close.
type StrategyClose struct {
	Time  int64   `json:"time"`
	Close float64 `json:"close"`
}
type Series struct {
	StrategyCloses []StrategyClose `json:"strategyCloses,omitempty"`
	Asset          Asset           `json:"asset"`
	Points         []Point         `json:"points"`
	Error          string          `json:"error"`
	Rank           int             `json:"rank,omitempty"`
	Latest         *Point          `json:"latest,omitempty"`
	LatestError    string          `json:"latestError,omitempty"`
}
type Result struct {
	RequestID      string   `json:"requestId"`
	Weeks          int      `json:"weeks"`
	BaselineTime   int64    `json:"baselineTime"`
	LastClosedTime int64    `json:"lastClosedTime"`
	AsOf           int64    `json:"asOf"`
	Series         []Series `json:"series"`
	Warnings       []string `json:"warnings"`
}

// Overview contains independently rebased panels from one source snapshot.
type Overview struct {
	RequestID string   `json:"requestId"`
	Panels    []Result `json:"panels"`
}

// Source is implemented by the application's existing shared market service.
type Source interface {
	Instruments(context.Context, string) ([]domain.Instrument, error)
	History(context.Context, string, domain.FeedKey, int64, int64, int) (market.History, error)
}
type Options struct {
	Profile string
	Source  Source
	Now     func() time.Time
}
type pageKey struct {
	Feed     domain.FeedKey
	From, To int64
}
type page struct {
	Bars []domain.Candle
	At   time.Time
}
type request struct{ cancel context.CancelFunc }
type Manager struct {
	mu                sync.Mutex
	opts              Options
	ctx               context.Context
	cancel            context.CancelFunc
	closed            bool
	wg                sync.WaitGroup
	requests          map[string]*request
	snapshotRequests  map[string]*request
	snapshotCancelled map[string]time.Time
	catalogGate       chan struct{}
	catalog           Catalog
	catalogAt         time.Time
	pages             map[pageKey]page
	rotationRequests  map[string]*request
	rotationProgress  map[string]RotationProgress
}

func New(profile string, source Source) *Manager {
	return NewWithOptions(Options{Profile: profile, Source: source})
}
func NewWithOptions(opts Options) *Manager {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{opts: opts, ctx: ctx, cancel: cancel, requests: map[string]*request{}, snapshotRequests: map[string]*request{}, snapshotCancelled: map[string]time.Time{}, catalogGate: make(chan struct{}, 1), pages: map[pageKey]page{}}
}
func DefaultView() View {
	return View{Weeks: 4, Assets: []string{"BTC", "ETH", "TON", "HYPE", "ZEN", "APT", "NEAR"}}
}

var symbolPattern = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,31}$`)

func normalizeView(value View) (View, error) {
	if value.Weeks < 1 || value.Weeks > MaxWeeks || len(value.Assets) > MaxAssets {
		return View{}, fmt.Errorf("comparison requires 1–%d weeks and at most %d assets", MaxWeeks, MaxAssets)
	}
	result := View{Weeks: value.Weeks, Assets: make([]string, 0, len(value.Assets))}
	if value.Strategies != nil {
		settings := *value.Strategies
		start, err := time.Parse("2006-01", settings.StartMonth)
		if err != nil || start.Year() < 2009 {
			return View{}, errors.New("strategy start month must be YYYY-MM from January 2009 onward")
		}
		if settings.Strategy != "A" && settings.Strategy != "B" {
			return View{}, errors.New("choose strategy A or B")
		}
		if settings.UniverseSize != 30 && settings.UniverseSize != 50 && settings.UniverseSize != 100 {
			return View{}, errors.New("strategy asset universe must be 30, 50 or 100")
		}
		if math.IsNaN(settings.StartingCapital) || math.IsInf(settings.StartingCapital, 0) || settings.StartingCapital <= 0 || settings.StartingCapital > 1e18 {
			return View{}, errors.New("strategy starting capital must be positive and at most 1e18 USD")
		}
		if settings.PortfolioMode != "compound" && settings.PortfolioMode != "reset" {
			return View{}, errors.New("strategy portfolio mode must be compound or reset")
		}
		result.Strategies = &settings
	}
	seen := map[string]bool{}
	for _, symbol := range value.Assets {
		symbol = strings.TrimSpace(symbol)
		if strings.Contains(symbol, "|") {
			if !validMarketID(symbol) {
				return View{}, errors.New("comparison source selection is invalid")
			}
		} else {
			symbol = strings.ToUpper(symbol)
			if !symbolPattern.MatchString(symbol) {
				return View{}, errors.New("comparison assets must be base symbols or explicit market selections")
			}
		}
		if seen[symbol] {
			return View{}, errors.New("comparison selections must be unique")
		}
		seen[symbol] = true
		result.Assets = append(result.Assets, symbol)
	}
	return result, nil
}
func (m *Manager) operation(parent context.Context) (context.Context, context.CancelFunc, error) {
	if parent == nil {
		parent = context.Background()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, nil, errors.New("comparison is closed")
	}
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	stop := context.AfterFunc(m.ctx, cancel)
	m.wg.Add(1)
	return ctx, func() { stop(); cancel(); m.wg.Done() }, nil
}

// TON was renamed to GRAM at 1:1 in July 2026. Preserve saved TON selections,
// but disclose the actual ticker and keep requests on the provider's GRAM feed.
// Verified identity: https://ton.org/ and Binance's June 12, 2026 announcement:
// https://www.binance.com/en/support/announcement/detail/fe307fba935b44698fde4db01e84a7eb
// This deliberately excludes wrapped tokens and unverified similarly named
// spot or builder markets; it does not stitch the retired TON price history.
func renamedToncoin(item domain.Instrument, provider string, now time.Time) bool {
	if strings.ToUpper(item.BaseAsset) != "GRAM" {
		return false
	}
	// Bybit explicitly renamed TON to GRAM 1:1 on June 22, 2026. The
	// provider owns any earlier observations returned under that native symbol.
	// https://announcements.bybitglobal.com/en/article/bybit-to-support-toncoin-ton-rebrand-and-ticker-change-to-gram-gram--blt617f4bf48950ab77/
	if provider == "bybit" {
		return !now.Before(time.Date(2026, 6, 22, 0, 0, 0, 0, time.UTC)) && (item.Market == "spot" || item.Market == "perpetual") && item.NativeID == "GRAMUSDT" && item.QuoteAsset == "USDT"
	}
	if now.Before(time.Date(2026, 7, 2, 0, 0, 0, 0, time.UTC)) {
		return false
	}
	return provider == "hyperliquid" && item.Market == "perpetual" && item.NativeID == "GRAM" ||
		provider == "binance" && item.Market == "spot" && item.NativeID == "GRAMUSDT" && item.QuoteAsset == "USDT"
}
func supportsDaily(item domain.Instrument) bool {
	for _, period := range item.SupportedIntervals {
		if period == "1d" {
			return true
		}
	}
	return false
}
func available(value string) bool {
	switch strings.ToLower(value) {
	case "available", "trading", "online", "active":
		return true
	}
	return false
}
func assetOrder(asset Asset) string {
	rank := "9"
	switch asset.QuoteAsset {
	case "USDC":
		rank = "0"
	case "USDT":
		rank = "1"
	case "USDH":
		rank = "2"
	case "USD":
		rank = "3"
	}
	return rank + asset.QuoteAsset + "/" + asset.NativeID
}
func usdQuote(quote string) bool {
	switch quote {
	case "USD", "USDC", "USDT", "USDH":
		return true
	}
	return false
}
func assetName(symbol, name string) string {
	if name != "" {
		return name
	}
	if name := map[string]string{"BTC": "Bitcoin", "ETH": "Ethereum", "TON": "Toncoin", "HYPE": "Hyperliquid", "ZEN": "Horizen", "APT": "Aptos", "NEAR": "NEAR"}[symbol]; name != "" {
		return name
	}
	return symbol
}

func (m *Manager) DailyChanges(parent context.Context, id string, value View) (Result, error) {
	return m.DailyChangesAt(parent, id, value, 0)
}

// DailyChangesAt pins the last included UTC daily candle, or uses the latest
// closed candle when endTime is zero. Navigation is not a saved View setting.
func (m *Manager) DailyChangesAt(parent context.Context, id string, value View, endTime int64) (Result, error) {
	panels, err := m.calculatePeriods(parent, id, value, []int{value.Weeks}, endTime)
	if err != nil {
		return Result{}, err
	}
	return panels[0], nil
}

// Overview resolves sources and obtains their largest closed daily range once.
// Each panel still requires its own exact UTC baseline; a missing older candle
// must not suppress a valid shorter history or move that panel's starting day.
func (m *Manager) Overview(parent context.Context, id string, value View) (Overview, error) {
	return m.OverviewAt(parent, id, value, 0)
}

// OverviewAt shifts every panel to the same historical last candle without
// changing their lengths, source choices or independently required baselines.
func (m *Manager) OverviewAt(parent context.Context, id string, value View, endTime int64) (Overview, error) {
	panels, err := m.calculatePeriods(parent, id, value, []int{2, 4, 8, 12}, endTime)
	if err != nil {
		return Overview{}, err
	}
	return Overview{RequestID: id, Panels: panels}, nil
}

func (m *Manager) calculatePeriods(parent context.Context, id string, value View, periods []int, endTime int64) ([]Result, error) {
	view, err := normalizeView(value)
	if err != nil {
		return nil, err
	}
	if len(id) == 0 || len(id) > 96 {
		return nil, errors.New("comparison request identity is required and must be at most 96 bytes")
	}
	// Capture the clock once before request ownership changes. Invalid date
	// navigation must not cancel an otherwise healthy in-flight snapshot.
	now := m.opts.Now().UTC().Unix()
	latest := now - now%day - day
	if endTime < 0 || endTime%day != 0 || endTime > latest {
		return nil, errors.New("comparison end date must be a completed UTC day at or before the latest closed candle")
	}
	last := latest
	if endTime != 0 {
		last = endTime
	}
	maxWeeks := 0
	for _, weeks := range periods {
		if weeks > maxWeeks {
			maxWeeks = weeks
		}
	}
	if last < int64(maxWeeks*7)*day {
		return nil, errors.New("comparison date range cannot extend before 1970-01-01 UTC")
	}
	ctx, done, err := m.operation(parent)
	if err != nil {
		return nil, err
	}
	defer done()
	ctx, cancel := context.WithCancel(ctx)
	current := &request{cancel: cancel}
	m.mu.Lock()
	for _, old := range m.requests {
		old.cancel()
	}
	m.requests = map[string]*request{id: current}
	m.mu.Unlock()
	defer func() {
		cancel()
		m.mu.Lock()
		if m.requests[id] == current {
			delete(m.requests, id)
		}
		m.mu.Unlock()
	}()
	results := make([]Result, len(periods))
	for index, weeks := range periods {
		results[index] = Result{RequestID: id, Weeks: weeks, BaselineTime: last - int64(weeks*7)*day, LastClosedTime: last, AsOf: now, Series: make([]Series, len(view.Assets)), Warnings: []string{}}
	}
	if len(view.Assets) == 0 {
		return results, ctx.Err()
	}
	catalog, err := m.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	for index := range results {
		results[index].Warnings = append([]string{}, catalog.Warnings...)
	}
	assets := map[string]Asset{}
	for _, asset := range catalog.Assets {
		assets[asset.ID] = asset
	}
	for _, asset := range catalog.Markets {
		assets[asset.ID] = asset
	}
	setError := func(index int, asset Asset, message string) {
		for panel := range results {
			results[panel].Series[index] = Series{Asset: cloneAssets([]Asset{asset})[0], Points: []Point{}, Error: message}
		}
	}
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	selectedFeeds := map[domain.FeedKey]bool{}
	for index, selection := range view.Assets {
		asset, found := assets[selection]
		if !found {
			message := "No matching market is available in the verified provider catalog; choose another source"
			if !strings.Contains(selection, "|") && catalog.AutoError != "" {
				message = catalog.AutoError
			}
			setError(index, unavailableSelection(selection), message)
			continue
		}
		if selectedFeeds[*asset.FeedKey] {
			setError(index, asset, "This source and market is already selected; remove the duplicate")
			continue
		}
		selectedFeeds[*asset.FeedKey] = true
		workers.Add(1)
		go func(index int, asset Asset) {
			defer workers.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			series := m.seriesForPeriods(ctx, fmt.Sprintf("%s/%d", id, index), asset, last-int64(maxWeeks*7)*day, last, periods)
			for panel := range results {
				results[panel].Series[index] = series[panel]
			}
		}(index, asset)
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func (m *Manager) seriesForPeriods(ctx context.Context, id string, asset Asset, from, last int64, periods []int) []Series {
	results := make([]Series, len(periods))
	fail := func(message string) []Series {
		for index := range results {
			results[index] = Series{Asset: cloneAssets([]Asset{asset})[0], Points: []Point{}, Error: message}
		}
		return results
	}
	key := pageKey{Feed: *asset.FeedKey, From: from, To: last + day}
	count := int((last-from)/day + 1)
	m.mu.Lock()
	cached, found := m.pages[key]
	m.mu.Unlock()
	var bars []domain.Candle
	// Complete authoritative past D1 pages do not age out every minute. Their
	// exact source and UTC range identify immutable completed observations;
	// the bounded page map still evicts older windows when capacity is reached.
	reused := found
	if reused {
		bars = append([]domain.Candle(nil), cached.Bars...)
	} else {
		history, err := m.opts.Source.History(ctx, id, key.Feed, from, last+day, count)
		if err != nil {
			return fail(err.Error())
		}
		bars = history.Bars
	}
	if err := ctx.Err(); err != nil {
		return fail(err.Error())
	}
	byTime := map[int64]domain.Candle{}
	for _, bar := range bars {
		if bar.Time < from || bar.Time > last {
			continue
		}
		if bar.Time%day != 0 || bar.Validate() != nil {
			return fail("Provider returned an invalid daily candle")
		}
		if _, exists := byTime[bar.Time]; exists {
			return fail("Provider returned duplicate daily candles")
		}
		if !bar.Closed || bar.Quality != "authoritative" {
			continue
		}
		byTime[bar.Time] = bar
	}
	complete := len(byTime) == count
	for index, weeks := range periods {
		results[index] = seriesFromCloses(cloneAssets([]Asset{asset})[0], byTime, last-int64(weeks*7)*day, last)
		if results[index].Error != "" {
			complete = false
		}
	}
	if complete && !reused {
		m.mu.Lock()
		if ctx.Err() == nil && !m.closed {
			if len(m.pages) >= 40 {
				var oldest pageKey
				var oldestAt time.Time
				for key, page := range m.pages {
					if oldestAt.IsZero() || page.At.Before(oldestAt) {
						oldest, oldestAt = key, page.At
					}
				}
				delete(m.pages, oldest)
			}
			m.pages[key] = page{Bars: append([]domain.Candle(nil), bars...), At: m.opts.Now()}
		}
		m.mu.Unlock()
	}
	return results
}

func seriesFromCloses(asset Asset, byTime map[int64]domain.Candle, from, last int64) Series {
	result := Series{Asset: asset, Points: []Point{}}
	baseline, ok := byTime[from]
	if !ok {
		date := time.Unix(from, 0).UTC().Format("2006-01-02")
		var earliest int64
		for at := range byTime {
			if at >= from && at <= last && (earliest == 0 || at < earliest) {
				earliest = at
			}
		}
		result.Error = "The common UTC baseline candle on " + date + " is unavailable; this asset was not rebased"
		if earliest > 0 {
			result.Error += "; first available daily close in this requested range: " + time.Unix(earliest, 0).UTC().Format("2006-01-02") + " UTC"
		} else {
			result.Error += "; no completed daily closes were returned in this requested range"
		}
		result.Error += ". Choose another source or a shorter period"
		return result
	}
	for at := from; at <= last; at += day {
		point := Point{Time: at}
		if bar, ok := byTime[at]; ok {
			price, pct := bar.Close, (bar.Close/baseline.Close-1)*100
			if math.IsNaN(pct) || math.IsInf(pct, 0) {
				result.Points = []Point{}
				result.Error = "Daily percentage change exceeds its numeric bounds"
				return result
			}
			point.Close, point.Pct = &price, &pct
		}
		result.Points = append(result.Points, point)
	}
	return result
}
func (m *Manager) Cancel(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Wails may deliver Cancel before the export invocation registers its owner.
	// Keep bounded, short-lived cancellation evidence so it cannot start writing
	// after its initiating dialog/screen has already gone away.
	if len(id) > 0 && len(id) <= 96 {
		now := m.opts.Now()
		for key, at := range m.snapshotCancelled {
			if now.Sub(at) > 10*time.Minute {
				delete(m.snapshotCancelled, key)
			}
		}
		if _, found := m.snapshotCancelled[id]; !found && len(m.snapshotCancelled) >= 256 {
			var oldest string
			var oldestAt time.Time
			for key, at := range m.snapshotCancelled {
				if oldestAt.IsZero() || at.Before(oldestAt) {
					oldest, oldestAt = key, at
				}
			}
			delete(m.snapshotCancelled, oldest)
		}
		m.snapshotCancelled[id] = now
	}
	if current := m.requests[id]; current != nil {
		current.cancel()
	}
	if current := m.snapshotRequests[id]; current != nil {
		current.cancel()
	}
	if current := m.rotationRequests[id]; current != nil {
		current.cancel()
	}
}
func (m *Manager) Close() {
	m.mu.Lock()
	if !m.closed {
		m.closed = true
		m.cancel()
		for _, r := range m.requests {
			r.cancel()
		}
	}
	m.mu.Unlock()
	m.wg.Wait()
}
