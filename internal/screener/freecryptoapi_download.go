package screener

import (
	"bytes"
	"context"
	"crypto/sha256"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	freeCryptoAPISource           = "freecryptoapi"
	freeCryptoAPIDiscoveryTimeout = 2 * time.Minute // Three 30-second HTTP attempts plus pacing.
)

var freeCryptoAPIPeriods = []string{"m1", "m5", "m15", "h1", "h4", "d1", "w1"}

// The adapter is shared with chart feeds so credentials, pacing and cancellation
// stay in the provider owner. Settings are never copied into jobs or CSVs.
func (m *Manager) SetFreeCryptoAPIAdapter(adapter exchange.Adapter) {
	m.freecryptoapiMu.Lock()
	defer m.freecryptoapiMu.Unlock()
	m.freecryptoapiAdapter = adapter
}

func freeCryptoAPIID(native string) string {
	return "freecryptoapi-" + publicAlertSymbol("spot", native)
}
func validFreeCryptoAPIDownloadID(id string) bool {
	return strings.HasPrefix(id, "freecryptoapi-") && publicLiveAlias.MatchString(strings.TrimPrefix(id, "freecryptoapi-")) && strings.HasPrefix(strings.TrimPrefix(id, "freecryptoapi-"), "spot")
}
func validFreeCryptoAPIJob(job Job) bool {
	return job.Market == "spot" && job.NativeID != "" && job.Symbol == freeCryptoAPIID(job.NativeID) && validFreeCryptoAPIDownloadID(job.Symbol) && (domain.FeedKey{Exchange: freeCryptoAPISource, Market: job.Market, Instrument: job.NativeID, Timeframe: "1d"}).Validate() == nil
}
func validateFreeCryptoAPIRequest(request Request, now time.Time) error {
	supported := false
	for _, period := range freeCryptoAPIPeriods {
		supported = supported || request.Timeframe == period
	}
	if !supported {
		return errors.New("FreeCryptoAPI supports M1, M5, M15, H1, H4, D1 and H1-derived W1")
	}
	if len(request.Symbols) == 0 || len(request.Symbols) > 20000 {
		return errors.New("select between 1 and 20,000 FreeCryptoAPI assets")
	}
	seen := map[string]bool{}
	for _, id := range request.Symbols {
		if !validFreeCryptoAPIDownloadID(id) || seen[id] {
			return errors.New("invalid or duplicate FreeCryptoAPI asset")
		}
		seen[id] = true
	}
	from, e := time.Parse("2006-01-02", request.From)
	to, e2 := time.Parse("2006-01-02", request.To)
	if e != nil || e2 != nil || from.Format("2006-01-02") != request.From || to.Format("2006-01-02") != request.To || from.Year() < 1900 || !from.Before(to) || to.After(now.UTC().Truncate(24*time.Hour).Add(24*time.Hour)) {
		return errors.New("choose valid UTC dates; To is exclusive, after From and no later than tomorrow")
	}
	return nil
}

func (m *Manager) freeCryptoAPICatalog(ctx context.Context) (Catalog, error) {
	m.freecryptoapiMu.Lock()
	adapter := m.freecryptoapiAdapter
	m.freecryptoapiMu.Unlock()
	if adapter == nil {
		return Catalog{}, errors.New("Configure the FreeCryptoAPI API key in Settings before discovering assets")
	}
	items, err := adapter.Instruments(ctx)
	if err != nil {
		return Catalog{}, err
	}
	assets := []Instrument{}
	for _, item := range items {
		if item.Market != "spot" || item.NativeID == "" {
			continue
		}
		if status := strings.ToLower(item.Availability); status != "available" && status != "online" && status != "trading" {
			continue
		}
		name := item.ProviderMetadata["displaySymbol"]
		if name == "" {
			name = item.BaseAsset + " / " + item.QuoteAsset
		}
		if name == " / " {
			name = item.NativeID
		}
		assets = append(assets, Instrument{ID: freeCryptoAPIID(item.NativeID), NativeID: item.NativeID, Market: "spot", Name: name})
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].Name < assets[j].Name })
	if len(assets) == 0 {
		return Catalog{}, errors.New("FreeCryptoAPI returned no supported crypto assets")
	}
	return Catalog{Version: "freecryptoapi", Timeframes: append([]string{}, freeCryptoAPIPeriods...), Groups: []Group{{Name: "Cryptocurrencies", Instruments: assets}}}, nil
}

// FreeCryptoAPIMarketRanks returns ranked aliases separately from the full
// catalog so discovery and ordinary downloads don't spend ranking credits.
func (m *Manager) FreeCryptoAPIMarketRanks(ctx context.Context, limit int) ([]string, error) {
	if limit != 20 && limit != 50 && limit != 100 {
		return nil, errors.New("choose FreeCryptoAPI Top 20, Top 50 or Top 100")
	}
	m.freecryptoapiMu.Lock()
	adapter := m.freecryptoapiAdapter
	m.freecryptoapiMu.Unlock()
	if adapter == nil {
		return nil, errors.New("Configure the FreeCryptoAPI API key in Settings before loading market-cap rankings")
	}
	ranker, ok := adapter.(interface {
		MarketCapRankedSymbols(context.Context, int) ([]string, error)
	})
	if !ok {
		return nil, errors.New("FreeCryptoAPI market-cap rankings are unavailable")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, freeCryptoAPIDiscoveryTimeout)
	defer cancel()
	symbols, err := ranker.MarketCapRankedSymbols(ctx, limit)
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("FreeCryptoAPI market-cap ranking timed out: %w", ctx.Err())
	}
	if err != nil {
		return nil, err
	}
	aliases := make([]string, len(symbols))
	for i, symbol := range symbols {
		aliases[i] = freeCryptoAPIID(symbol)
	}
	return aliases, nil
}

func freeCryptoAPIAssetPath(directory, id string) string {
	return filepath.Join(directory, ".cryptodesk-freecryptoapi-assets", id+".json")
}
func readFreeCryptoAPIAsset(directory, id string) (Instrument, error) {
	var asset Instrument
	if !validFreeCryptoAPIDownloadID(id) {
		return asset, errors.New("invalid FreeCryptoAPI asset alias")
	}
	err := readState(freeCryptoAPIAssetPath(directory, id), 4096, &asset)
	if err == nil && (!validFreeCryptoAPIJob(Job{Symbol: asset.ID, Market: asset.Market, NativeID: asset.NativeID}) || asset.ID != id) {
		err = errors.New("invalid FreeCryptoAPI asset identity")
	}
	return asset, err
}
func writeFreeCryptoAPIAsset(directory string, asset Instrument) error {
	if !validFreeCryptoAPIJob(Job{Symbol: asset.ID, Market: asset.Market, NativeID: asset.NativeID}) {
		return errors.New("invalid FreeCryptoAPI asset")
	}
	folder := filepath.Dir(freeCryptoAPIAssetPath(directory, asset.ID))
	if err := os.MkdirAll(folder, 0700); err != nil {
		return err
	}
	if err := checkHistoryDirectory(folder, false); err != nil {
		return err
	}
	if err := writeState(freeCryptoAPIAssetPath(directory, asset.ID), asset); err != nil {
		return err
	}
	_, err := freeCryptoAPIFileSymbol(directory, asset.ID)
	return err
}
func freeCryptoAPIFileSymbol(directory, id string) (string, error) {
	asset, err := readFreeCryptoAPIAsset(directory, id)
	if err != nil {
		return "", err
	}
	base := "freecryptoapi_" + hyperliquidSlug(asset.NativeID)
	if base == "freecryptoapi_" {
		base += "asset"
	}
	encoded, err := json.Marshal(asset)
	if err != nil {
		return "", err
	}
	for _, candidate := range []string{base, base + "-" + id[len(id)-16:]} {
		path := freeCryptoAPIAssetPath(directory, candidate)
		var previous Instrument
		if err = readState(path, 4096, &previous); err == nil {
			if previous.ID == id {
				return candidate, nil
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if err = writeSyncedExclusive(path, encoded); err != nil {
			return "", err
		}
		return candidate, nil
	}
	return "", errors.New("cannot assign a unique FreeCryptoAPI filename")
}

func (m *Manager) runFreeCryptoAPIDownloads(ctx context.Context, directory string, workers int) {
	next := 0
	var wg sync.WaitGroup
	for range min(workers, publicAlertConcurrency) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				m.mu.Lock()
				if ctx.Err() != nil || next >= len(m.jobs) {
					m.mu.Unlock()
					return
				}
				i := next
				next++
				job := m.jobs[i]
				if normalizeDataSource(job.DataSource) != freeCryptoAPISource || job.Status != "queued" {
					m.mu.Unlock()
					continue
				}
				m.jobs[i].Status, m.jobs[i].Message = "running", "Preparing FreeCryptoAPI "+strings.ToUpper(job.Timeframe)+" OHLC history"
				m.mu.Unlock()
				_, _, err := m.downloadFreeCryptoAPI(ctx, i, job, directory)
				m.mu.Lock()
				if m.jobs[i].Status != "completed" {
					if ctx.Err() != nil {
						if m.jobs[i].Status != "cancelled" {
							m.jobs[i].Status, m.jobs[i].Message = "queued", "Paused; resumes on restart"
						}
					} else if err != nil {
						m.jobs[i].Status, m.jobs[i].Message = "failed", cleanMessage(err.Error())
					}
				}
				saved := m.saveDownloadsLocked()
				terminal := m.jobs[i].Status == "completed" || m.jobs[i].Status == "cancelled"
				m.mu.Unlock()
				if saved && terminal {
					m.cleanupJobAt(directory, job)
				}
			}
		}()
	}
	wg.Wait()
}

// FreeCryptoAPI publishes no volume. Preserve that absence in the file shape,
// rather than converting it to zero and enabling volume-dependent indicators.
func freeCryptoAPICSV(bars []domain.Candle, quality bool) ([]byte, error) {
	var out bytes.Buffer
	writer := csv.NewWriter(&out)
	header := []string{"timestamp", "open", "high", "low", "close"}
	if quality {
		header = append(header, "quality")
	}
	if err := writer.Write(header); err != nil {
		return nil, err
	}
	for _, bar := range bars {
		if err := bar.Validate(); err != nil {
			return nil, err
		}
		row := []string{strconv.FormatInt(bar.Time*1000, 10)}
		for _, v := range []float64{bar.Open, bar.High, bar.Low, bar.Close} {
			row = append(row, strconv.FormatFloat(v, 'g', -1, 64))
		}
		if quality {
			row = append(row, bar.Quality)
		}
		if err := writer.Write(row); err != nil {
			return nil, err
		}
	}
	writer.Flush()
	return out.Bytes(), writer.Error()
}
func readFreeCryptoAPICSVBytes(data []byte, quality bool) ([]domain.Candle, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	header, err := reader.Read()
	if err != nil {
		return nil, err
	}
	positions := map[string]int{}
	for i, h := range header {
		field := strings.ToLower(strings.TrimSpace(h))
		if _, duplicate := positions[field]; duplicate {
			return nil, errors.New("FreeCryptoAPI CSV contains duplicate columns; original kept")
		}
		positions[field] = i
	}
	if _, invented := positions["volume"]; invented {
		return nil, errors.New("FreeCryptoAPI does not supply volume; refusing to discard an existing volume column")
	}
	for _, field := range []string{"timestamp", "open", "high", "low", "close"} {
		if _, ok := positions[field]; !ok {
			return nil, errors.New("FreeCryptoAPI CSV is missing OHLC columns")
		}
	}
	if quality {
		if _, ok := positions["quality"]; !ok {
			return nil, errors.New("FreeCryptoAPI raw CSV is missing quality")
		}
	}
	bars := []domain.Candle{}
	for {
		row, e := reader.Read()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return nil, e
		}
		stamp, e := strconv.ParseInt(row[positions["timestamp"]], 10, 64)
		if e != nil || stamp%1000 != 0 {
			return nil, errors.New("invalid FreeCryptoAPI timestamp")
		}
		bar := domain.Candle{Time: stamp / 1000, VolumeUnavailable: true, Closed: true, Quality: "authoritative"}
		values := []*float64{&bar.Open, &bar.High, &bar.Low, &bar.Close}
		for i, field := range []string{"open", "high", "low", "close"} {
			v, e := strconv.ParseFloat(row[positions[field]], 64)
			if e != nil {
				return nil, e
			}
			*values[i] = v
		}
		if quality {
			bar.Quality = row[positions["quality"]]
		}
		if e := bar.Validate(); e != nil {
			return nil, e
		}
		if len(bars) > 0 && bar.Time <= bars[len(bars)-1].Time {
			return nil, errors.New("FreeCryptoAPI candles are not strictly ordered")
		}
		bars = append(bars, bar)
	}
	return bars, nil
}
func freeCryptoAPIClose(at, step int64) int64 {
	if step == 86400 {
		return domain.CandleCloseTime(domain.FeedKey{Exchange: freeCryptoAPISource, Market: "spot", Timeframe: "1d"}, at)
	}
	return at + step
}

func freeCryptoAPIAligned(at, step int64) bool {
	for _, interval := range publicAlertIntervals {
		if exchange.TimeframeSeconds(interval) == step {
			return domain.CandleTimeAligned(domain.FeedKey{Exchange: freeCryptoAPISource, Market: "spot", Timeframe: interval}, at)
		}
	}
	return false
}

func freeCryptoAPIDailyPageEnd(cursor int64, bars int) int64 {
	key := domain.FeedKey{Exchange: freeCryptoAPISource, Market: "spot", Timeframe: "1d"}
	opening := domain.CandleBucketStart(key, cursor)
	if opening < cursor {
		opening = domain.CandleCloseTime(key, opening)
	}
	for range bars {
		opening = domain.CandleCloseTime(key, opening)
	}
	return opening
}

func freeCryptoAPIDailyPageStart(cursor int64, bars int) int64 {
	key := domain.FeedKey{Exchange: freeCryptoAPISource, Market: "spot", Timeframe: "1d"}
	for range bars {
		cursor = domain.CandleBucketStart(key, cursor-1)
	}
	return cursor
}

func readFreeCryptoAPIVerifiedCSV(directory, name string, step, asOf int64) ([]domain.Candle, error) {
	data, err := publicAlertReadBounded(filepath.Join(directory, name), 32<<20)
	if err != nil {
		return nil, err
	}
	bars, err := readFreeCryptoAPICSVBytes(data, false)
	if err != nil {
		return nil, err
	}
	metadata, err := readFileMetadata(directory, name)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	valid := metadata.Checksum == hex.EncodeToString(digest[:])
	for i := range bars {
		if !freeCryptoAPIAligned(bars[i].Time, step) {
			return nil, errors.New("FreeCryptoAPI CSV has an invalid candle opening; original kept")
		}
		proven := false
		if valid {
			for _, span := range metadata.Coverage {
				if span.From <= bars[i].Time*1000 && span.To >= freeCryptoAPIClose(bars[i].Time, step)*1000 {
					proven = true
					break
				}
			}
		}
		bars[i].Closed = proven && freeCryptoAPIClose(bars[i].Time, step) <= asOf/1000-2
		if !bars[i].Closed {
			bars[i].Quality = "provisional"
		}
	}
	return bars, nil
}

func freeCryptoAPIRetentionStart(period string, asOf int64) int64 {
	switch period {
	case "m1", "m5", "m15":
		return max(int64(0), asOf-15*86400)
	case "h1", "h4", "w1":
		return max(int64(0), asOf-365*86400)
	}
	return 0
}
func (m *Manager) downloadFreeCryptoAPI(ctx context.Context, index int, job Job, directory string) (string, string, error) {
	if !validFreeCryptoAPIJob(job) {
		return "", "", errors.New("invalid FreeCryptoAPI download identity")
	}
	m.freecryptoapiMu.Lock()
	adapter := m.freecryptoapiAdapter
	m.freecryptoapiMu.Unlock()
	if adapter == nil {
		return "", "", errors.New("Configure the FreeCryptoAPI API key in Settings")
	}
	work, err := m.prepareJob(job)
	if err != nil {
		return "", "", err
	}
	plan, originals, err := prepareDownloadPlan(job, directory, work)
	if err != nil {
		return "", "", err
	}
	key := domain.FeedKey{Exchange: freeCryptoAPISource, Market: job.Market, Instrument: job.NativeID, Timeframe: publicAlertIntervals[job.Timeframe]}
	step := exchange.TimeframeSeconds(key.Timeframe)
	if step <= 0 {
		return "", "", errors.New("invalid FreeCryptoAPI timeframe")
	}
	checkpoint, err := readFreeCryptoAPICheckpoint(work, job, key)
	if err != nil {
		return "", "", err
	}
	incoming := map[int64]domain.Candle{}
	for _, bar := range checkpoint.Candles {
		incoming[bar.Time] = bar
	}
	all := map[int64]domain.Candle{}
	recipes := []EnrichmentRequest{}
	for _, source := range plan.Inputs {
		bars, e := readFreeCryptoAPIVerifiedCSV(directory, source.Name, step, job.AsOf)
		if e != nil {
			return "", "", e
		}
		for _, bar := range bars {
			if _, exists := all[bar.Time]; !exists {
				all[bar.Time] = bar
			}
		}
		for _, recipe := range source.Metadata.Recipes {
			recipes = addRecipe(recipes, recipe)
		}
	}
	for _, bar := range checkpoint.Candles {
		all[bar.Time] = bar
	}
	from, _ := time.Parse("2006-01-02", job.From)
	to, _ := time.Parse("2006-01-02", job.To)
	begin, end := max(int64(0), from.Unix(), freeCryptoAPIRetentionStart(job.Timeframe, job.AsOf/1000)), min(to.Unix(), job.AsOf/1000+1)
	pageBars := int64(1000)
	if job.Timeframe == "d1" {
		pageBars = 365
	}
	covered := []dataRange{}
	for _, bar := range all {
		if bar.Closed && bar.Quality == "authoritative" {
			covered = append(covered, dataRange{From: bar.Time * 1000, To: domain.CandleCloseTime(key, bar.Time) * 1000})
		}
	}
	queryCovered := append(append([]dataRange{}, covered...), checkpoint.Scanned...)
	missing := hyperliquidMissingRanges(dataRange{From: begin * 1000, To: end * 1000}, queryCovered)
	for _, span := range missing {
		cursor := span.From / 1000
		spanEnd := (span.To + 999) / 1000
		if key.Timeframe != "4h" {
			opening := domain.CandleBucketStart(key, cursor)
			if opening < cursor {
				opening = domain.CandleCloseTime(key, opening)
			}
			cursor = opening
		}
		for cursor < spanEnd {
			next := min(spanEnd, cursor+pageBars*step)
			if key.Timeframe == "1d" {
				// A source calendar day can last 23 or 25 hours. Advancing by
				// 365 fixed UTC days could request 366 openings and lose the
				// oldest one under History's newest-limit contract.
				next = min(spanEnd, freeCryptoAPIDailyPageEnd(cursor, int(pageBars)))
			}
			bars, e := adapter.History(ctx, key, cursor, next, int(pageBars))
			if e != nil {
				return "", "", e
			}
			for _, bar := range bars {
				if e := bar.Validate(); e != nil {
					return "", "", e
				}
				if !domain.CandleTimeAligned(key, bar.Time) {
					return "", "", errors.New("FreeCryptoAPI returned an invalid candle opening")
				}
				if bar.Time >= cursor && bar.Time < next && bar.Closed && domain.CandleCloseTime(key, bar.Time) <= job.AsOf/1000-2 && bar.Quality == "authoritative" {
					bar.VolumeUnavailable = true
					bar.Volume = 0
					all[bar.Time] = bar
					incoming[bar.Time] = bar
				}
			}
			checkpoint.Scanned = hyperliquidUnionRanges(append(checkpoint.Scanned, dataRange{From: cursor * 1000, To: next * 1000}))
			checkpoint.Candles = make([]domain.Candle, 0, len(incoming))
			for _, bar := range incoming {
				checkpoint.Candles = append(checkpoint.Candles, bar)
			}
			sort.Slice(checkpoint.Candles, func(i, j int) bool { return checkpoint.Candles[i].Time < checkpoint.Candles[j].Time })
			if err = saveFreeCryptoAPICheckpoint(work, checkpoint); err != nil {
				return "", "", err
			}
			cursor = next
			m.mu.Lock()
			m.jobs[index].Progress = 80 * float64(cursor-begin) / float64(max(int64(1), end-begin))
			m.mu.Unlock()
		}
	}
	if len(all) == 0 {
		return "", "", errors.New("FreeCryptoAPI has no OHLC candles in the requested dates; intraday history is limited to retained provider data")
	}
	ordered := make([]domain.Candle, 0, len(all))
	for _, bar := range all {
		bar.Closed = bar.Closed && domain.CandleCloseTime(key, bar.Time) <= job.AsOf/1000-2
		if !bar.Closed {
			bar.Quality = "provisional"
		}
		ordered = append(ordered, bar)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Time < ordered[j].Time })
	coverage := []dataRange{}
	for _, bar := range ordered {
		if bar.Closed && bar.Quality == "authoritative" {
			coverage = append(coverage, dataRange{From: bar.Time * 1000, To: domain.CandleCloseTime(key, bar.Time) * 1000})
		}
	}
	coverage = hyperliquidUnionRanges(coverage)
	data, err := freeCryptoAPICSV(ordered, false)
	if err != nil {
		return "", "", err
	}
	partial := filepath.Join(work, "data.part")
	if err = publicAlertAtomicWrite(partial, data); err != nil {
		return "", "", err
	}
	if len(plan.Inputs) > 0 {
		data, recipes, err = m.replayHyperliquidIndicators(ctx, work, partial, job.Timeframe, plan.Inputs, recipes)
		if err != nil {
			return "", "", err
		}
	}
	digest := sha256.Sum256(data)
	result := workerEvent{Coverage: coverage, Rows: int64(len(ordered)), FirstTimestamp: ordered[0].Time * 1000, LastTimestamp: ordered[len(ordered)-1].Time * 1000, Checksum: hex.EncodeToString(digest[:]), Recipes: recipes, Message: fmt.Sprintf("Saved %d FreeCryptoAPI %s closed OHLC candles; volume unavailable", len(ordered), strings.ToUpper(job.Timeframe))}
	if len(plan.Inputs) == 1 {
		if previous, e := publicAlertReadBounded(plan.Inputs[0].Input, 32<<20); e == nil {
			result.NoChange = bytes.Equal(previous, data)
		}
	}
	if len(plan.Inputs) > 0 {
		return m.publishExtendedDownload(ctx, index, job, directory, work, partial, plan, originals, result)
	}
	metadata, err := downloadedMetadata(partial, result)
	if err != nil {
		return "", "", err
	}
	name, err := canonicalHistoryName(job.Symbol, job.Timeframe, time.Unix(ordered[0].Time, 0).UTC().Format("2006-01-02"), job.To, nil, metadata, directory)
	if err != nil {
		return "", "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err = ctx.Err(); err != nil {
		return "", "", err
	}
	m.publication[job.ID] = name
	if !m.saveDownloadsLocked() {
		return "", "", errors.New(m.stateError)
	}
	if _, err = publishHistory(directory, name, partial, nil, nil, metadata); err != nil {
		return "", "", err
	}
	output := filepath.Join(directory, name)
	m.jobs[index].Status, m.jobs[index].Progress, m.jobs[index].OutputPath, m.jobs[index].Message = "completed", 100, output, result.Message
	m.saveDownloadsLocked()
	return output, result.Message, nil
}

// Local source identity and checksum-bound closure prevent another provider's
// download from supplying chart history, even for an identically named coin.
func (m *Manager) FreeCryptoAPIHistory(key domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
	if key.Exchange != freeCryptoAPISource || key.Market != "spot" || limit < 1 {
		return nil, nil
	}
	period := ""
	for p, interval := range publicAlertIntervals {
		if interval == key.Timeframe {
			period = p
		}
	}
	if period == "" {
		return nil, nil
	}
	m.mu.Lock()
	directory := m.directory
	m.mu.Unlock()
	names, err := csvNames(directory)
	if err != nil {
		return nil, err
	}
	id := freeCryptoAPIID(key.Instrument)
	rows := map[int64]domain.Candle{}
	for _, name := range names {
		match := parseDownloadFilename(directory, name)
		if match == nil || match[1] != id || match[2] != period {
			continue
		}
		bars, e := readFreeCryptoAPIVerifiedCSV(directory, name, exchange.TimeframeSeconds(key.Timeframe), time.Now().UnixMilli())
		if e != nil {
			return nil, e
		}
		for _, bar := range bars {
			if bar.Time >= from && bar.Time < to {
				rows[bar.Time] = bar
			}
		}
	}
	out := make([]domain.Candle, 0, len(rows))
	for _, bar := range rows {
		out = append(out, bar)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time < out[j].Time })
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

// Native daily boundaries remain in the provider calendar, including historic
// DST, while UI timestamps and derived hourly weeks remain UTC observations.
func liveAlertSourcePeriodStart(source string, at time.Time, period string) time.Time {
	if source == freeCryptoAPISource {
		interval := publicAlertIntervals[period]
		if interval != "" {
			return time.Unix(domain.CandleBucketStart(domain.FeedKey{Exchange: source, Market: "spot", Timeframe: interval}, at.Unix()), 0).UTC()
		}
	}
	return liveAlertPeriodStart(at, period)
}
func liveAlertSourcePeriodClose(source string, open time.Time, period string) time.Time {
	interval := publicAlertIntervals[period]
	return time.Unix(domain.CandleCloseTime(domain.FeedKey{Exchange: source, Market: "spot", Timeframe: interval}, open.Unix()), 0).UTC()
}
func liveAlertPreviousSourceOpen(source string, at time.Time, period string) time.Time {
	start := liveAlertSourcePeriodStart(source, at, period)
	return liveAlertSourcePeriodStart(source, start.Add(-time.Second), period)
}
func liveAlertSavedSource(saved SavedAnalysisCondition) string {
	if saved.liveAlertDefinition != nil && saved.liveAlertDefinition.DataSource != "" {
		return saved.liveAlertDefinition.DataSource
	}
	return normalizeDataSource(saved.Request.DataSource)
}
