package screener

import (
	"context"
	"cryptodesk/internal/domain"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type freeCryptoAPITestAdapter struct {
	mu         sync.Mutex
	keys       []domain.FeedKey
	ranges     []dataRange
	rows       []domain.Candle
	generate   bool
	asOf       int64
	gate       chan struct{}
	started    chan struct{}
	blockAfter int
}

func (a *freeCryptoAPITestAdapter) Instruments(context.Context) ([]domain.Instrument, error) {
	return []domain.Instrument{{NativeID: "BTC", Market: "spot", BaseAsset: "BTC", QuoteAsset: "USD", Availability: "available"}, {NativeID: "BAD", Market: "perpetual", Availability: "available"}}, nil
}
func (a *freeCryptoAPITestAdapter) Stream(context.Context, domain.FeedKey, func([]domain.Candle, domain.Health)) error {
	return errors.New("Screener must not subscribe")
}
func (a *freeCryptoAPITestAdapter) History(ctx context.Context, key domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
	a.mu.Lock()
	a.keys = append(a.keys, key)
	a.ranges = append(a.ranges, dataRange{From: from, To: to})
	requestCount := len(a.keys)
	rows := append([]domain.Candle{}, a.rows...)
	a.mu.Unlock()
	if key.Exchange != freeCryptoAPISource || key.Market != "spot" || key.Instrument != "BTC" {
		return nil, errors.New("wrong FreeCryptoAPI identity")
	}
	if a.gate != nil && requestCount > a.blockAfter {
		select {
		case a.started <- struct{}{}:
		default:
		}
		select {
		case <-a.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if a.generate {
		start := domain.CandleBucketStart(key, from)
		if start < from {
			start = domain.CandleCloseTime(key, start)
		}
		for stamp := start; stamp < to; stamp = domain.CandleCloseTime(key, stamp) {
			rows = append(rows, domain.Candle{Time: stamp, Open: 100, High: 105, Low: 95, Close: 100, VolumeUnavailable: true, Closed: domain.CandleCloseTime(key, stamp) <= a.asOf, Quality: "authoritative"})
		}
	}
	out := []domain.Candle{}
	for _, bar := range rows {
		if bar.Time >= from && bar.Time < to {
			out = append(out, bar)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, ctx.Err()
}
func freeCryptoAPITestManager(t *testing.T) (*Manager, *freeCryptoAPITestAdapter) {
	t.Helper()
	m := sourceEnrichmentManager(t, false)
	a := &freeCryptoAPITestAdapter{}
	m.SetFreeCryptoAPIAdapter(a)
	return m, a
}
func freeCryptoAPITestRows() []domain.Candle {
	start := time.Date(2024, 1, 1, 21, 0, 0, 0, time.UTC).Unix()
	rows := []domain.Candle{}
	for i := range 20 {
		v := float64(100 + i)
		rows = append(rows, domain.Candle{Time: start + int64(i)*86400, Open: v, High: v + 3, Low: v - 1, Close: v + 1, VolumeUnavailable: true, Closed: true, Quality: "authoritative"})
	}
	return rows
}
func freeCryptoAPIRequest(period, from, to string) Request {
	return Request{DataSource: freeCryptoAPISource, Symbols: []string{freeCryptoAPIID("BTC")}, Timeframe: period, From: from, To: to}
}

func TestFreeCryptoAPIDownloadPrefixIsolationVolumeAndIncrementalEnrichment(t *testing.T) {
	m, a := freeCryptoAPITestManager(t)
	a.rows = freeCryptoAPITestRows()
	catalog, err := m.CatalogForSource(context.Background(), freeCryptoAPISource)
	if err != nil || len(catalog.Groups) != 1 || len(catalog.Groups[0].Instruments) != 1 || catalog.Groups[0].Instruments[0].ID != freeCryptoAPIID("BTC") {
		t.Fatal(catalog, err)
	}
	original := []byte(candleCSV)
	foreign := writeDataFile(t, m, "btcusd-d1-2024-01-01-2024-01-09.csv", string(original))
	run := func(from, to string) Info {
		t.Helper()
		if _, err := m.Start(freeCryptoAPIRequest("d1", from, to)); err != nil {
			t.Fatal(err)
		}
		return waitHyperliquidDownload(t, m)
	}
	first := run("2024-01-01", "2024-01-09")
	if !strings.HasPrefix(filepath.Base(first.Jobs[0].OutputPath), "freecryptoapi_btc-d1-") {
		t.Fatal(first)
	}
	page, err := m.FilesForSource(0, 50, "d1", freeCryptoAPISource)
	if err != nil || page.Total != 1 || page.Files[0].Category != "Cryptocurrencies" {
		t.Fatal(page, err)
	}
	if strings.Contains(strings.Join(page.Files[0].Fields, ","), "volume") {
		t.Fatal("missing provider volume became a CSV field")
	}
	if _, err = m.StartEnrichment(EnrichmentRequest{DataSource: freeCryptoAPISource, Period: "d1", Indicator: "sma", Parameters: map[string]float64{"period": 3}}); err != nil {
		t.Fatal(err)
	}
	enrichment := waitEnrichment(t, m, nil)
	if enrichment.Completed != 1 {
		t.Fatal(enrichment)
	}
	run("2024-01-09", "2024-01-16")
	page, err = m.FilesForSource(0, 50, "d1", freeCryptoAPISource)
	if err != nil || page.Total != 1 {
		t.Fatal(page, err)
	}
	if !containsAnalysisField(page.Files[0].Fields, "sma_3") || containsAnalysisField(page.Files[0].Fields, "volume") {
		t.Fatal(page.Files[0].Fields)
	}
	contents, err := os.ReadFile(filepath.Join(m.directory, page.Files[0].Name))
	if err != nil {
		t.Fatal(err)
	}
	bars, err := readFreeCryptoAPICSVBytes(contents, false)
	if err != nil || len(bars) != 15 || bars[0].Time != a.rows[0].Time || !bars[0].VolumeUnavailable {
		t.Fatal(len(bars), err)
	}
	beforeCalls := len(a.keys)
	run("2024-01-01", "2024-01-16")
	if len(a.keys) != beforeCalls {
		t.Fatal("verified closed history was fetched again")
	}
	kept, _ := os.ReadFile(foreign)
	if string(kept) != string(original) {
		t.Fatal("another source CSV was modified")
	}
	analysis, err := m.AnalysisCatalogForSource(freeCryptoAPISource)
	if err != nil || len(analysis.Files) != 1 || !reflect.DeepEqual(analysis.Categories, []string{"Cryptocurrencies"}) {
		t.Fatal(analysis, err)
	}
	condition := analysisCondition("above", analysisField("close"), analysisNumber(0))
	if _, err = m.StartAnalysis(AnalysisRequest{DataSource: freeCryptoAPISource, Conditions: []AnalysisCondition{condition}}); err != nil {
		t.Fatal(err)
	}
	info := waitAnalysis(t, m)
	if info.TotalMatches != 15 || len(info.Results) != 1 {
		t.Fatal(info)
	}
	retained, err := m.FreeCryptoAPIHistory(domain.FeedKey{Exchange: freeCryptoAPISource, Market: "spot", Instrument: "BTC", Timeframe: "1d"}, 0, time.Now().Unix(), 100)
	if err != nil || len(retained) != 15 || !retained[0].Closed || retained[0].Time != a.rows[0].Time {
		t.Fatal(retained, err)
	}
}

func TestFreeCryptoAPIRestartInjectsProviderBeforeResumeAndPreservesSelections(t *testing.T) {
	profile := t.TempDir()
	a := &freeCryptoAPITestAdapter{rows: freeCryptoAPITestRows(), gate: make(chan struct{}), started: make(chan struct{}, 1)}
	discover := func() (workerRuntime, error) {
		return workerRuntime{}, errors.New("explicit missing Dukascopy runtime")
	}
	m := newManagerWithProviders(profile, discover, nil, a)
	view := defaultView()
	view.DataSource = freeCryptoAPISource
	view.FreeCryptoAPISymbols = []string{freeCryptoAPIID("BTC")}
	view.FreeCryptoAPISelectionInitialized = true
	if _, err := m.SaveView(view); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(freeCryptoAPIRequest("d1", "2024-01-01", "2024-01-04")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider did not start")
	}
	m.Close()
	restored := newManagerWithProviders(profile, discover, nil, &freeCryptoAPITestAdapter{rows: freeCryptoAPITestRows()})
	t.Cleanup(restored.Close)
	waitHyperliquidDownload(t, restored)
	saved, err := restored.View()
	if err != nil || !reflect.DeepEqual(saved.FreeCryptoAPISymbols, view.FreeCryptoAPISymbols) || !saved.FreeCryptoAPISelectionInitialized {
		t.Fatal(saved, err)
	}
}

func TestFreeCryptoAPISourceOrderAndNoUnclosedPublication(t *testing.T) {
	requests, err := allSourceRequests(Request{DataSource: "all", Timeframe: "d1", From: "2024-01-01", To: "2024-01-03", SourceSelections: []SourceSelection{{DataSource: freeCryptoAPISource, Symbols: []string{freeCryptoAPIID("BTC")}}, {DataSource: "dukascopy", Symbols: []string{"btcusd"}}, {DataSource: "hyperliquid", Symbols: []string{"hyperliquid-" + publicAlertSymbol("spot", "@107")}}}}, time.Now())
	if err != nil || len(requests) != 3 || requests[0].DataSource != "dukascopy" || requests[2].DataSource != freeCryptoAPISource {
		t.Fatal(requests, err)
	}
	m, a := freeCryptoAPITestManager(t)
	a.rows = freeCryptoAPITestRows()
	a.rows[1].Closed = false
	a.rows[1].Quality = "provisional"
	if _, err = m.Start(freeCryptoAPIRequest("d1", "2024-01-01", "2024-01-04")); err != nil {
		t.Fatal(err)
	}
	info := waitHyperliquidDownload(t, m)
	data, _ := os.ReadFile(info.Jobs[0].OutputPath)
	bars, err := readFreeCryptoAPICSVBytes(data, false)
	if err != nil || len(bars) != 2 || bars[0].Time != a.rows[0].Time || bars[1].Time != a.rows[2].Time {
		t.Fatal(bars, err)
	}
	if _, _, _, err := planOvernightDownloads(m.directory, "2024-01-04", "h1-close"); err != nil {
		t.Fatal(err)
	}
}

func TestFreeCryptoAPINativeDailyClosureAndLiveAlertsHaveNoInventedVolume(t *testing.T) {
	m, a := freeCryptoAPITestManager(t)
	a.generate = true
	a.asOf = time.Date(2026, 11, 8, 22, 0, 0, 0, time.UTC).Unix()
	loc, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Fatal(err)
	}
	key := domain.FeedKey{Exchange: freeCryptoAPISource, Market: "spot", Instrument: "BTC", Timeframe: "1d"}
	open := time.Date(2015, 3, 29, 0, 0, 0, 0, loc).Unix()
	close := domain.CandleCloseTime(key, open)
	if close-open == 86400 {
		t.Fatal("fixture must span native DST transition")
	}
	asset := Instrument{ID: freeCryptoAPIID("BTC"), NativeID: "BTC", Market: "spot", Name: "Bitcoin / USD"}
	if err = writeFreeCryptoAPIAsset(m.directory, asset); err != nil {
		t.Fatal(err)
	}
	slug, _ := freeCryptoAPIFileSymbol(m.directory, asset.ID)
	name := slug + "-d1-2015-03-28-2015-03-31.csv"
	writeDataFile(t, m, name, fmt.Sprintf("timestamp,open,high,low,close\n%d,100,105,95,100\n", open*1000))
	series, err := indexAnalysisCSV(context.Background(), m.directory, name, filepath.Join(t.TempDir(), "native.rows"), func(float64) {})
	if err != nil {
		t.Fatal(err)
	}
	if count, err := series.closedCount(close*1000 - 1); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if count, err := series.closedCount(close * 1000); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	saved := SavedAnalysisCondition{ID: strings.Repeat("f", 32), Name: "Free native day", Request: AnalysisRequest{DataSource: freeCryptoAPISource, Period: "d1", Conditions: []AnalysisCondition{analysisCondition("aboveOrEqual", analysisField("close"), analysisField("sma_3"))}}}
	next, ok := nextLiveAlertConditionClose(time.Unix(a.asOf, 0), saved, "d1")
	if !ok || next.Hour() != 21 {
		t.Fatal(next, ok)
	}
	live, err := NewLiveAlerts(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(live.Close)
	live.now = func() time.Time { return time.Unix(a.asOf, 0) }
	batch, err := live.preparePublicAlertData(context.Background(), freeCryptoAPISource, []SavedAnalysisCondition{saved}, map[string][]string{saved.ID: {"d1"}}, a.asOf*1000)
	defer batch.close()
	if err != nil || len(batch.Failures) != 0 || len(batch.Files) != 1 {
		t.Fatalf("%+v %v", batch, err)
	}
	for _, filename := range batch.Files {
		contents, err := os.ReadFile(filepath.Join(batch.Directory, filename))
		if err != nil {
			t.Fatal(err)
		}
		header := strings.SplitN(string(contents), "\n", 2)[0]
		if strings.Contains(header, "volume") || !strings.Contains(header, "sma_3") {
			t.Fatal(header)
		}
		if !strings.HasPrefix(filename, "freecryptoapi-") {
			t.Fatal(filename)
		}
	}
	before := len(a.keys)
	reused, err := live.preparePublicAlertData(context.WithValue(context.Background(), publicAlertReuseClosedHistoryKey{}, true), freeCryptoAPISource, []SavedAnalysisCondition{saved}, map[string][]string{saved.ID: {"d1"}}, a.asOf*1000)
	defer reused.close()
	if err != nil || len(reused.Failures) != 0 || len(reused.Files) != 1 || len(a.keys) != before {
		t.Fatal("native daily history check did not reuse verified data", reused, err, before, len(a.keys))
	}
}

func TestFreeCryptoAPIDailyAlertEvidenceUsesNativeCalendar(t *testing.T) {
	now := time.Date(2026, 11, 8, 22, 0, 0, 0, time.UTC)
	end := liveAlertSourcePeriodStart(freeCryptoAPISource, now, "d1").Unix()
	first := freeCryptoAPIDailyPageStart(end, 3)
	missing := &publicAlertMissingCandleEvidence{Cutoff: end, CheckedAt: now.UnixMilli()}
	if !missing.valid(end, 86400, now, freeCryptoAPISource) || missing.valid(end, 86400, now) {
		t.Fatal("native daily absence evidence was validated as a UTC day")
	}
	backfill := &publicAlertBackfillEvidence{Cutoff: end, Bars: 3, First: first}
	if !backfill.reusable(first, first, end, 86400, 3, true, freeCryptoAPISource) || backfill.reusable(first, first, end, 86400, 3, true) {
		t.Fatal("native daily backfill evidence was validated as a UTC day")
	}
	saved := calendarAlertSaved("d1", calendarAlertCondition("hour", "equal", 21))
	saved.Request.DataSource = freeCryptoAPISource
	if hint := liveAlertConditionTimingHint(saved, "d1", time.Time{}); hint != "" {
		t.Fatal("possible native daily opening reported as impossible", hint)
	}
}

func TestFreeCryptoAPIDailyPagingAndRestartRetainEveryNativeDSTOpening(t *testing.T) {
	profile := t.TempDir()
	// Turkey delayed the 2015 autumn offset change, so these 365 local
	// calendar days are shorter than 365 fixed UTC days.
	key := domain.FeedKey{Exchange: freeCryptoAPISource, Market: "spot", Instrument: "BTC", Timeframe: "1d"}
	from, _ := time.Parse("2006-01-02", "2014-11-01")
	to, _ := time.Parse("2006-01-02", "2015-11-06")
	first := domain.CandleBucketStart(key, from.Unix())
	if first < from.Unix() {
		first = domain.CandleCloseTime(key, first)
	}
	pageEnd := first
	for range 365 {
		pageEnd = domain.CandleCloseTime(key, pageEnd)
	}
	if pageEnd-first >= 365*86400 {
		t.Fatal("fixture does not expose the newest-limit DST paging loss")
	}
	a := &freeCryptoAPITestAdapter{generate: true, asOf: time.Now().Unix(), gate: make(chan struct{}), started: make(chan struct{}, 1), blockAfter: 1}
	discover := func() (workerRuntime, error) { return workerRuntime{}, errors.New("no Dukascopy runtime") }
	m := newManagerWithProviders(profile, discover, nil, a)
	if _, err := m.Start(freeCryptoAPIRequest("d1", "2014-11-01", "2015-11-06")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-a.started:
	case <-time.After(5 * time.Second):
		t.Fatal("second page did not start")
	}
	m.Close()
	a2 := &freeCryptoAPITestAdapter{generate: true, asOf: time.Now().Unix()}
	restored := newManagerWithProviders(profile, discover, nil, a2)
	t.Cleanup(restored.Close)
	info := waitHyperliquidDownload(t, restored)
	data, err := os.ReadFile(info.Jobs[0].OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	bars, err := readFreeCryptoAPICSVBytes(data, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{}
	for opening := first; opening < to.Unix(); opening = domain.CandleCloseTime(key, opening) {
		want = append(want, opening)
	}
	if len(bars) != len(want) {
		t.Fatalf("got %d daily candles, want %d", len(bars), len(want))
	}
	for i := range bars {
		if bars[i].Time != want[i] {
			t.Fatalf("daily opening %d: got %d want %d", i, bars[i].Time, want[i])
		}
	}
	if len(a2.ranges) != 1 || a2.ranges[0].From != pageEnd {
		t.Fatal("restart repurchased a checkpointed page", a2.ranges, pageEnd)
	}
}

func TestFreeCryptoAPIOfflineConsolidationPreservesIndicatorsAndOriginals(t *testing.T) {
	m, a := freeCryptoAPITestManager(t)
	a.rows = freeCryptoAPITestRows()
	if _, err := m.Start(freeCryptoAPIRequest("d1", "2024-01-01", "2024-01-09")); err != nil {
		t.Fatal(err)
	}
	waitHyperliquidDownload(t, m)
	if _, err := m.StartEnrichment(EnrichmentRequest{DataSource: freeCryptoAPISource, Period: "d1", Indicator: "sma", Parameters: map[string]float64{"period": 3}}); err != nil {
		t.Fatal(err)
	}
	waitEnrichment(t, m, nil)
	page, _ := m.FilesForSource(0, 50, "d1", freeCryptoAPISource)
	old, _ := os.ReadFile(filepath.Join(m.directory, page.Files[0].Name))
	second, _ := freeCryptoAPICSV(a.rows[6:15], false)
	writeDataFile(t, m, "freecryptoapi_btc-d1-2024-01-07-2024-01-16.csv", string(second))
	before := len(a.keys)
	m.SetFreeCryptoAPIAdapter(nil)
	if _, err := m.StartEnrichment(EnrichmentRequest{DataSource: freeCryptoAPISource, Period: "d1", Indicator: "ema", Parameters: map[string]float64{"period": 2}}); err != nil {
		t.Fatal(err)
	}
	result := waitEnrichment(t, m, nil)
	page, err := m.FilesForSource(0, 50, "d1", freeCryptoAPISource)
	if err != nil || result.Completed != 1 || page.Total != 1 || len(a.keys) != before {
		t.Fatal(result, page, err)
	}
	if !containsAnalysisField(page.Files[0].Fields, "sma_3") || !containsAnalysisField(page.Files[0].Fields, "ema_2") || containsAnalysisField(page.Files[0].Fields, "volume") {
		t.Fatal(page.Files[0].Fields)
	}
	data, _ := os.ReadFile(filepath.Join(m.directory, page.Files[0].Name))
	bars, err := readFreeCryptoAPICSVBytes(data, false)
	if err != nil || len(bars) != 15 {
		t.Fatal(len(bars), err)
	}
	backups, _ := filepath.Glob(filepath.Join(m.directory, historyPublicationFolder, "*", "source-*.csv"))
	preserved := false
	for _, backup := range backups {
		contents, _ := os.ReadFile(backup)
		preserved = preserved || string(contents) == string(old)
	}
	if !preserved {
		t.Fatal("original enriched CSV was not preserved in a backup", backups)
	}
}
