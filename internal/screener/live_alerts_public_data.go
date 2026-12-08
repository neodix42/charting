package screener

import (
	"bufio"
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
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type publicAlertAsset struct {
	Symbol      string `json:"symbol"`
	NativeID    string `json:"nativeId"`
	Market      string `json:"market"`
	Name        string `json:"name"`
	Unavailable string `json:"unavailable,omitempty"`
}

type publicAlertBatch struct {
	Directory string
	Assets    []publicAlertAsset
	Files     map[string]string
	Failures  map[string]error
	Processed map[string]bool
	snapshot  string
}

// Every check evaluates immutable files, even when another alert needs a different
// indicator plan for the same source/market/period.
func (b publicAlertBatch) close() {
	if b.snapshot != "" {
		_ = os.RemoveAll(b.snapshot)
	}
}

type publicAlertCatalog struct {
	items []domain.Instrument
	at    time.Time
}

// Owned by LiveAlerts, so discovery and HTTP request pacing survive individual
// checks. Construction, settings and Info never contact public exchanges.
type publicAlertData struct {
	mu           sync.Mutex
	adapters     map[string]exchange.Adapter
	catalogs     map[string]publicAlertCatalog
	readProblems map[string]publicAlertReadProblem
	now          func() time.Time
	slots        chan struct{}
	locks        map[string]*publicAlertDataLock
}

type publicAlertDataLock struct {
	token chan struct{}
	users int
}

// Share both the process bound and series ownership across concurrent named checks.
// The adapter's own provider budget remains authoritative for HTTP pacing.
const publicAlertConcurrency = 4

func (l *LiveAlerts) publicAlertDataState() *publicAlertData {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.publicData == nil {
		l.publicData = &publicAlertData{}
	}
	l.publicData.mu.Lock()
	if l.publicData.now == nil {
		l.publicData.now = func() time.Time { return l.now() }
	}
	l.publicData.mu.Unlock()
	return l.publicData
}

func (d *publicAlertData) acquireSlot(ctx context.Context) (func(), error) {
	d.mu.Lock()
	if d.slots == nil {
		d.slots = make(chan struct{}, publicAlertConcurrency)
	}
	slots := d.slots
	d.mu.Unlock()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (d *publicAlertData) acquireKey(ctx context.Context, key string) (func(), error) {
	d.mu.Lock()
	if d.locks == nil {
		d.locks = map[string]*publicAlertDataLock{}
	}
	lock := d.locks[key]
	if lock == nil {
		lock = &publicAlertDataLock{token: make(chan struct{}, 1)}
		d.locks[key] = lock
	}
	lock.users++
	d.mu.Unlock()
	releaseRef := func() {
		d.mu.Lock()
		lock.users--
		if lock.users == 0 {
			delete(d.locks, key)
		}
		d.mu.Unlock()
	}
	select {
	case lock.token <- struct{}{}:
		return func() { <-lock.token; releaseRef() }, nil
	case <-ctx.Done():
		releaseRef()
		return nil, ctx.Err()
	}
}

var publicAlertIntervals = map[string]string{"m1": "1m", "m5": "5m", "m15": "15m", "h1": "1h", "h4": "4h", "d1": "1d", "w1": "1w"}

type publicAlertPlan struct {
	Fields []string `json:"fields"`
	Extra  int      `json:"extra"`
	Bars   int      `json:"bars"`
}

// Planning follows the saved rules to their actual operand periods. Companion
// periods remain data dependencies and never become independent alert targets.
func publicAlertPlans(conditions []SavedAnalysisCondition, periods map[string][]string) (map[string]publicAlertPlan, error) {
	fields := map[string]map[string]bool{}
	plans := map[string]publicAlertPlan{}
	add := func(period, field string, extra int) error {
		if publicAlertIntervals[period] == "" {
			return fmt.Errorf("public exchange alerts do not support saved period %q", period)
		}
		field = strings.ToLower(strings.TrimSpace(field))
		if field == "price" {
			field = "close"
		}
		if field == "" {
			return nil
		}
		if fields[period] == nil {
			fields[period] = map[string]bool{}
		}
		fields[period][field] = true
		plan := plans[period]
		plan.Extra = max(plan.Extra, extra)
		plans[period] = plan
		return nil
	}
	for _, saved := range conditions {
		warm := 1
		for _, condition := range saved.Request.Conditions {
			if condition.Operator == "occurredWithin" || condition.Operator == "remainedFor" {
				warm = max(warm, condition.Bars)
			}
		}
		for _, base := range periods[saved.ID] {
			baseWarm := warm
			if saved.Request.OnlyOneSignalPerDay && intradayEnrichmentPeriod(base) {
				seconds := exchange.TimeframeSeconds(publicAlertIntervals[base])
				if seconds > 0 {
					baseWarm += int((86400 + seconds - 1) / seconds)
				}
			}
			if err := add(base, "close", baseWarm); err != nil {
				return nil, err
			}
			for _, condition := range saved.Request.Conditions {
				op := condition.Operator
				if op == "occurredWithin" || op == "remainedFor" {
					op = condition.Comparison
				}
				if (op == "highest" || op == "lowest") && condition.Right.Kind == "number" {
					if err := add(base, "close", baseWarm+condition.Bars); err != nil {
						return nil, err
					}
				}
				for operandIndex, operand := range conditionOperands(condition) {
					if operand.Kind != "field" {
						continue
					}
					period := operand.Timeframe
					if period == "" || period == "same" {
						period = base
					}
					extra := baseWarm
					if period != base && publicAlertIntervals[period] != "" {
						baseDuration := exchange.TimeframeSeconds(publicAlertIntervals[base])
						duration := exchange.TimeframeSeconds(publicAlertIntervals[period])
						// Evaluation visits preceding BASE closes. An intraday manual
						// check may also lag its latest base close by almost one base
						// interval. Express that horizon in companion candle units.
						extra = int((baseDuration*int64(baseWarm+1) + duration - 1) / duration)
					}
					op := condition.Operator
					if op == "occurredWithin" || op == "remainedFor" {
						op = condition.Comparison
					}
					window := max(1, operand.Window)
					if (op == "highest" || op == "lowest") && operandIndex == 1 {
						window = condition.Bars + 1
					}
					if err := add(period, operand.Field, extra+operand.Offset+window-1); err != nil {
						return nil, err
					}
				}
			}
			if trade := saved.Request.TradeSimulation; trade != nil {
				if err := add(base, trade.StopLoss, trade.StopLossBarsAgo+1); err != nil {
					return nil, err
				}
				if trade.TakeProfitMultiple == 0 {
					if err := add(base, trade.TakeProfit, 1); err != nil {
						return nil, err
					}
				}
			}
		}
	}
	for period, set := range fields {
		plan := plans[period]
		for field := range set {
			plan.Fields = append(plan.Fields, field)
		}
		sort.Strings(plan.Fields)
		plans[period] = plan
	}
	return plans, nil
}

func (l *LiveAlerts) publicAlertCatalog(ctx context.Context, source string) (exchange.Adapter, []domain.Instrument, error) {
	if source != "binance" && source != "bybit" && source != "hyperliquid" && source != freeCryptoAPISource {
		return nil, nil, errors.New("unsupported public alert source")
	}
	data := l.publicAlertDataState()
	l.publicAlertStep(ctx, "Waiting for shared market discovery", source)
	// One discovery per source, including cold concurrent checks. Waiters cancel
	// independently and reuse the successful catalog without another HTTP scan.
	release, err := data.acquireKey(ctx, "catalog/"+source)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	data.mu.Lock()
	if data.adapters == nil {
		data.adapters = map[string]exchange.Adapter{}
	}
	if data.catalogs == nil {
		data.catalogs = map[string]publicAlertCatalog{}
	}
	a := data.adapters[source]
	if source == freeCryptoAPISource {
		l.manager.freecryptoapiMu.Lock()
		a = l.manager.freecryptoapiAdapter
		l.manager.freecryptoapiMu.Unlock()
		if a == nil {
			data.mu.Unlock()
			return nil, nil, errors.New("Configure the FreeCryptoAPI API key in Settings")
		}
		data.adapters[source] = a
	}
	if a == nil {
		var err error
		a, err = exchange.New(source)
		if err != nil {
			data.mu.Unlock()
			return nil, nil, err
		}
		data.adapters[source] = a
	}
	cached := data.catalogs[source]
	data.mu.Unlock()
	var cacheErr error
	if len(cached.items) == 0 {
		cached, cacheErr = l.readPublicAlertCatalog(source)
		if len(cached.items) > 0 {
			data.mu.Lock()
			data.catalogs[source] = cached
			data.mu.Unlock()
		}
	}
	if len(cached.items) > 0 && time.Since(cached.at) < 30*time.Minute {
		l.publicAlertStep(ctx, "Reusing market catalog", source)
		return a, cached.items, nil
	}
	if problem := data.readProblem(source); problem != nil {
		return a, reusablePublicAlertCatalog(cached), problem
	}
	l.publicAlertStep(ctx, "Discovering public markets (provider pacing and network)", source)
	items, err := a.Instruments(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return a, nil, ctx.Err()
		}
		err = data.recordReadProblem(source, err)
		if exchange.RetryableReadError(err) {
			if previous := reusablePublicAlertCatalog(cached); len(previous) > 0 {
				l.publicAlertStep(ctx, "Using last verified market list; discovery will retry", source)
				return a, previous, err
			}
		}
		return a, nil, err
	}
	if source == freeCryptoAPISource {
		filtered := []domain.Instrument{}
		for _, item := range items {
			if item.Market == "spot" {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}
	partial := false
	for _, item := range items {
		partial = partial || item.ProviderMetadata["catalogWarning"] != ""
	}
	if !partial {
		data.mu.Lock()
		data.catalogs[source] = publicAlertCatalog{items: items, at: time.Now()}
		data.mu.Unlock()
		if cacheErr == nil {
			cacheErr = l.savePublicAlertCatalog(source, publicAlertCatalog{items: items, at: time.Now()})
		}
	}
	return a, items, cacheErr
}

func publicAlertSymbol(market, native string) string {
	digest := sha256.Sum256([]byte(native))
	return market + hex.EncodeToString(digest[:])
}

func (l *LiveAlerts) preparePublicAlertData(ctx context.Context, source string, conditions []SavedAnalysisCondition, periods map[string][]string, asOf int64) (publicAlertBatch, error) {
	batch := publicAlertBatch{Files: map[string]string{}, Failures: map[string]error{}, Processed: map[string]bool{}}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ctx = context.WithValue(ctx, publicAlertClockKey{}, l.now)
	data := l.publicAlertDataState()
	l.publicAlertStep(ctx, "Planning required history and indicators", source)
	plans, err := publicAlertPlans(conditions, periods)
	if err != nil {
		return batch, err
	}
	if len(plans) == 0 {
		return batch, errors.New("selected public conditions have no supported periods")
	}
	l.publicAlertStep(ctx, "Loading indicator runtime", source)
	l.manager.mu.Lock()
	profile, runtime := l.manager.profile, l.manager.runtime
	runtimeError := l.manager.enrichmentRuntimeError()
	l.manager.mu.Unlock()
	if runtimeError != "" {
		return batch, errors.New(runtimeError)
	}
	if asOf <= 0 {
		return batch, errors.New("public alert cutoff must be a UTC millisecond timestamp")
	}
	root := filepath.Join(profile, "screener-public-history", source)
	cacheDirectory := filepath.Join(root, "data")
	a, items, err := l.publicAlertCatalog(ctx, source)
	if err != nil && len(items) == 0 {
		return batch, err
	}
	if err != nil {
		batch.Failures["catalog"] = err
	}
	a = publicAlertReadAdapter{Adapter: a, data: data, source: source}
	l.publicAlertStep(ctx, "Preparing market history tasks", source)
	for _, dir := range []string{root, filepath.Join(root, "raw"), cacheDirectory} {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return batch, err
		}
		if err = checkHistoryDirectory(dir, false); err != nil {
			return batch, err
		}
	}
	selected := publicAlertSelectedAssets(conditions, source)
	seen := map[string]bool{}
	for _, item := range items {
		status := strings.ToLower(item.Availability)
		if (item.Market != "spot" && item.Market != "perpetual") || (status != "available" && status != "trading" && status != "online") {
			continue
		}
		if selected != nil && !selected[LiveAlertAssetRef{Market: item.Market, Symbol: item.NativeID}] {
			continue
		}
		symbol := publicAlertSymbol(item.Market, item.NativeID)
		if seen[symbol] {
			continue
		}
		seen[symbol] = true
		name := item.ProviderMetadata["displaySymbol"]
		if name == "" {
			name = item.NativeID
		}
		batch.Assets = append(batch.Assets, publicAlertAsset{Symbol: symbol, NativeID: item.NativeID, Market: item.Market, Name: name})
		if len(batch.Assets) > 20000 {
			return batch, errors.New("public asset discovery exceeds the supported 20,000-market bound")
		}
		if warning := item.ProviderMetadata["catalogWarning"]; warning != "" {
			issue := error(errors.New(warning))
			if item.ProviderMetadata["catalogRetryable"] == "true" {
				issue = &liveAlertReadIssue{issue}
			}
			batch.Failures["catalog"] = joinLiveAlertErrors(batch.Failures["catalog"], issue)
		}
	}
	if selected != nil {
		for asset := range selected {
			symbol := publicAlertSymbol(asset.Market, asset.Symbol)
			if !seen[symbol] {
				batch.Assets = append(batch.Assets, publicAlertAsset{Symbol: symbol, NativeID: asset.Symbol, Market: asset.Market, Name: asset.Symbol, Unavailable: "selected market is not in the source's active catalog"})
			}
		}
	}
	if len(batch.Assets) == 0 {
		return batch, errors.New("public source returned no active spot or perpetual markets")
	}
	sort.Slice(batch.Assets, func(i, j int) bool { return batch.Assets[i].Symbol < batch.Assets[j].Symbol })
	manifest, _ := json.Marshal(struct {
		Source string             `json:"source"`
		Assets []publicAlertAsset `json:"assets"`
	}{source, batch.Assets})
	if err = publicAlertAtomicWrite(filepath.Join(root, "assets.json"), append(manifest, '\n')); err != nil {
		return batch, err
	}
	orderedPeriods := make([]string, 0, len(plans))
	for period := range plans {
		orderedPeriods = append(orderedPeriods, period)
	}
	sort.Slice(orderedPeriods, func(i, j int) bool {
		return exchange.TimeframeSeconds(publicAlertIntervals[orderedPeriods[i]]) > exchange.TimeframeSeconds(publicAlertIntervals[orderedPeriods[j]])
	})
	snapshot, err := os.MkdirTemp(root, ".check-*")
	if err != nil {
		return batch, err
	}
	batch.Directory, batch.snapshot = snapshot, snapshot
	completedAssets := l.completedPublicAlertAssets(batch.Assets, conditions, periods, source, asOf, batch.Processed)
	type task struct {
		asset  publicAlertAsset
		period string
	}
	tasks := make([]task, 0, len(batch.Assets)*len(orderedPeriods))
	for _, asset := range batch.Assets {
		if completedAssets[asset.Symbol] {
			continue
		}
		for _, period := range orderedPeriods {
			if asset.Unavailable != "" {
				batch.Failures[asset.Symbol+"/"+period] = fmt.Errorf("%s %s %s: %s", asset.NativeID, asset.Market, period, asset.Unavailable)
			} else {
				tasks = append(tasks, task{asset, period})
			}
		}
	}
	if len(tasks) == 0 {
		return batch, nil
	}
	l.publicAlertStep(ctx, "Waiting for public data worker", source)
	releaseInitial, err := data.acquireSlot(ctx)
	if err != nil {
		return batch, err
	}
	l.publicAlertStep(ctx, "Starting indicator worker", source)
	worker, preparedPlans, err := startPublicAlertWorker(ctx, runtime, plans)
	if err != nil {
		releaseInitial()
		if ctx.Err() != nil {
			return batch, ctx.Err()
		}
		return batch, err
	}
	defer func() {
		if worker != nil {
			worker.close()
			releaseInitial()
		}
	}()
	plans = preparedPlans
	var resultMu sync.Mutex
	var next int
	progress := newPublicAlertPreparationProgress(l, ctx, len(tasks))
	var fatal error
	var wg sync.WaitGroup
	initial := worker
	worker = nil // The first task worker now owns the initial process and slot.
	for index := 0; index < min(publicAlertConcurrency, len(tasks)); index++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			defer progress.remove(index)
			current, release := initial, releaseInitial
			if index != 0 {
				progress.step(index, "Waiting for public data worker", source)
				var err error
				release, err = data.acquireSlot(ctx)
				if err != nil {
					return
				}
				current = nil
			}
			defer release()
			defer func() {
				if current != nil {
					current.close()
				}
			}()
			for {
				resultMu.Lock()
				if ctx.Err() != nil || next >= len(tasks) {
					resultMu.Unlock()
					return
				}
				job := tasks[next]
				next++
				resultMu.Unlock()
				assetLabel := source + " " + job.asset.Name + " " + job.asset.Market + " " + job.period
				report := func(phase string) { progress.step(index, phase, assetLabel, publicAlertProgressName(job.asset)) }
				if current == nil {
					report("Starting indicator worker")
					var err error
					current, _, err = startPublicAlertWorker(ctx, runtime, plans)
					if err != nil {
						if ctx.Err() != nil {
							return
						}
						resultMu.Lock()
						if fatal == nil {
							fatal = err
						}
						resultMu.Unlock()
						cancel()
						return
					}
				}
				report("Waiting for shared history")
				pair := job.asset.Symbol + "/" + job.period
				unlock, e := data.acquireKey(ctx, "series/"+source+"/"+pair)
				var name string
				if e == nil {
					name, e = preparePublicAlertSeries(ctx, a, current, root, cacheDirectory, source, job.asset, job.period, plans[job.period], asOf, report)
					if e == nil {
						report("Preparing evaluation snapshot")
						e = publicAlertSnapshot(filepath.Join(cacheDirectory, name), filepath.Join(snapshot, name))
					}
					unlock()
				}
				resultMu.Lock()
				if e != nil {
					batch.Failures[pair] = fmt.Errorf("%s %s %s: %w", job.asset.NativeID, job.asset.Market, job.period, e)
					if publicAlertProviderRefused(e) && fatal == nil {
						fatal = e
						cancel()
					}
				} else {
					batch.Files[pair] = name
				}
				resultMu.Unlock()
				progress.complete(index)
			}
		}(index)
	}
	wg.Wait()
	if fatal != nil {
		return batch, fatal
	}
	if err := ctx.Err(); err != nil {
		return batch, err
	}

	return batch, nil
}

// Cache publication always replaces files atomically. A hard link therefore pins
// the exact validated inode for evaluation; copy on filesystems without links.
func publicAlertSnapshot(source, target string) error {
	if err := os.Link(source, target); err == nil {
		return nil
	}
	data, err := publicAlertReadBounded(source, 128<<20)
	if err != nil {
		return err
	}
	return writeSyncedExclusive(target, data)
}

type publicAlertRawState struct {
	Source          string                            `json:"source"`
	Market          string                            `json:"market"`
	NativeID        string                            `json:"nativeId"`
	Period          string                            `json:"period"`
	Checksum        string                            `json:"checksum"`
	CheckedThrough  int64                             `json:"checkedThrough"`
	BackfillThrough int64                             `json:"backfillThrough,omitempty"`
	BackfillBars    int                               `json:"backfillBars,omitempty"`
	OlderBackfill   *publicAlertBackfillEvidence      `json:"olderBackfill,omitempty"`
	LatestMissing   *publicAlertMissingCandleEvidence `json:"latestMissing,omitempty"`
	HistoryRead     *publicAlertHistoryReadEvidence   `json:"historyRead,omitempty"`
}

func preparePublicAlertSeries(ctx context.Context, adapter exchange.Adapter, worker *publicAlertWorker, root, directory, source string, asset publicAlertAsset, period string, plan publicAlertPlan, asOf int64, reporters ...func(string)) (string, error) {
	report := func(phase string) {
		for _, reporter := range reporters {
			if reporter != nil {
				reporter(phase)
			}
		}
	}
	report("Validating cached history")
	interval := publicAlertIntervals[period]
	d := exchange.TimeframeSeconds(interval)
	key := domain.FeedKey{Exchange: source, Market: asset.Market, Instrument: asset.NativeID, Timeframe: interval}
	end := domain.CandleBucketStart(key, asOf/1000)
	latestOpen := domain.CandleBucketStart(key, end-1)
	if source == freeCryptoAPISource && period == "h4" {
		probe, e := adapter.History(ctx, key, asOf/1000-3*d, asOf/1000+1, 4)
		if e != nil {
			return "", e
		}
		found := false
		for _, bar := range probe {
			if bar.Closed && domain.CandleCloseTime(key, bar.Time) <= asOf/1000 && (!found || bar.Time > latestOpen) {
				latestOpen = bar.Time
				found = true
			}
		}
		if !found {
			return "", errLiveAlertsPendingBar
		}
		end = domain.CandleCloseTime(key, latestOpen)
	}
	from := max(int64(0), end-int64(plan.Bars)*d)
	if source == freeCryptoAPISource && period == "d1" {
		from = max(int64(0), freeCryptoAPIDailyPageStart(end, plan.Bars))
	}
	if err := key.Validate(); err != nil {
		return "", err
	}
	if source == "hyperliquid" {
		release, err := hyperliquidHistoryLock(ctx, root, asset, period)
		if err != nil {
			return "", err
		}
		defer release()
	}
	stem := asset.Symbol + "-" + period
	if source == freeCryptoAPISource {
		stem = "freecryptoapi-" + stem
	}
	rawPath := filepath.Join(root, "raw", stem+".csv")
	metadataPath := filepath.Join(root, "raw", stem+".json")
	state := publicAlertRawState{Source: source, Market: asset.Market, NativeID: asset.NativeID, Period: period}
	bars := map[int64]domain.Candle{}
	var raw []byte
	var err error
	if source == "hyperliquid" {
		var rows []domain.Candle
		rows, state, raw, err = readHyperliquidRaw(root, asset, period)
		if err != nil {
			return "", err
		}
		for _, c := range rows {
			bars[c.Time] = c
		}
	} else {
		if err := publicAlertRecoverRaw(rawPath, metadataPath, state); err != nil {
			return "", err
		}
		raw, err = publicAlertReadBounded(rawPath, 32<<20)
		if err == nil {
			if encoded, e := publicAlertReadBounded(metadataPath, 1<<20); e == nil {
				var previous publicAlertRawState
				if json.Unmarshal(encoded, &previous) != nil || previous.Source != source || previous.Market != asset.Market || previous.NativeID != asset.NativeID || previous.Period != period {
					return "", errors.New("saved public history identity is invalid; original preserved")
				}
				digest := sha256.Sum256(raw)
				if previous.Checksum != hex.EncodeToString(digest[:]) {
					return "", errors.New("saved public history changed outside its provider cache; original preserved")
				}
				state = previous
			} else if !errors.Is(e, os.ErrNotExist) {
				return "", e
			}
			rows, e := publicAlertReadRawForSource(raw, key)
			if e != nil {
				return "", fmt.Errorf("read saved public history: %w", e)
			}
			for _, c := range rows {
				bars[c.Time] = c
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	previousState := state
	// Weekly alerts reuse downloaded native daily bars even when Downloader
	// was used only for D1. Incomplete weeks remain provisional.
	if source == "hyperliquid" && period == "w1" {
		dailyKey := key
		dailyKey.Timeframe = "1d"
		daily, e := readHyperliquidHistory(ctx, filepath.Dir(filepath.Dir(root)), dailyKey, 0, end-1, 0)
		if e != nil {
			return "", e
		}
		for _, c := range hyperliquidWeeklyFromDaily(daily) {
			if c.Closed && c.Time < end {
				old, ok := bars[c.Time]
				if !ok || c.Quality == "authoritative" || old.Quality != "authoritative" {
					bars[c.Time] = c
				}
				if c.Quality == "authoritative" {
					state.CheckedThrough = max(state.CheckedThrough, domain.CandleCloseTime(key, c.Time))
				}
			}
		}
	}
	first := end
	for ts := range bars {
		first = min(first, ts)
	}
	preferRetained, _ := ctx.Value(publicAlertReuseClosedHistoryKey{}).(bool)
	// Use the start of inspection, so a slow warm-up search cannot turn a
	// near-midnight latest-candle probe into mature publication evidence.
	historyReadAt := publicAlertSeriesNow(ctx)
	cacheableRead := period == "d1" || period == "w1"
	reuseRead := false
	recheckLatest := false
	if preferRetained && cacheableRead {
		checksum, e := publicAlertBarsChecksum(bars)
		if e != nil {
			return "", e
		}
		now := publicAlertSeriesNow(ctx)
		evidence := state.HistoryRead
		if _, hasLatest := bars[latestOpen]; evidence == nil && !hasLatest && checksum == state.Checksum && state.LatestMissing.valid(end, d, now, source) {
			// Older builds already saved successful narrow absence checks. They
			// can avoid an upgrade re-download too; absent latest bars can never
			// be evaluated, regardless of the indicator warm-up requirement.
			evidence = &publicAlertHistoryReadEvidence{Cutoff: end, Bars: plan.Bars, CheckedAt: state.LatestMissing.CheckedAt, Checksum: checksum}
		}
		if latest, ok := bars[latestOpen]; evidence == nil && ok && latest.Quality == "authoritative" && checksum == state.Checksum && state.BackfillThrough == end && state.BackfillBars >= plan.Bars && state.BackfillBars <= 50000 {
			// Legacy short-listing caches already record the successful bounded
			// older-history search and have the real latest candle. Reuse that
			// search even if an incomplete first week prevented OlderBackfill.
			evidence = &publicAlertHistoryReadEvidence{Cutoff: end, Bars: state.BackfillBars, CheckedAt: now.UnixMilli(), Checksum: checksum}
		}
		reuseRead = evidence.reusable(end, plan.Bars, checksum, now)
		if latest, present := bars[latestOpen]; reuseRead && (!present || latest.Quality != "authoritative") {
			// A successful read is not proof that an unpublished closing bar
			// will stay absent. Keep the bounded absence pacing used by ordinary
			// checks; mature manual-read evidence must not suppress later actual
			// publication for the remainder of this daily/weekly cutoff.
			checkedAt := evidence.CheckedAt
			if state.LatestMissing.valid(end, d, now, source) {
				checkedAt = max(checkedAt, state.LatestMissing.CheckedAt)
			}
			if now.Sub(time.UnixMilli(checkedAt)) >= publicAlertMissingCandleCooldown(source, asset.Market, end, d, bars) {
				reuseRead, recheckLatest = false, true
			}
		}
		if reuseRead {
			report("Reusing saved closed-period history check")
		}
	}
	fetchedAuthoritative := true
	authoritativeHistory := func() bool {
		if !fetchedAuthoritative {
			return false
		}
		for ts, c := range bars {
			if ts < end && c.Quality != "authoritative" {
				return false
			}
		}
		return true
	}
	olderChecked := state.OlderBackfill.reusable(first, from, end, d, plan.Bars, authoritativeHistory(), source)
	latestReady := func() bool {
		latest, ok := bars[latestOpen]
		return ok && latest.Quality == "authoritative"
	}
	_, hasLatest := bars[latestOpen]
	missingCooldown := publicAlertMissingCandleCooldown(source, asset.Market, end, d, bars)
	missingMemo := !hasLatest && authoritativeHistory() && state.LatestMissing.valid(end, d, publicAlertSeriesNow(ctx), source)
	// Existing inactive/empty Hyperliquid spot caches predate absence memos.
	// Give those one narrow probe on upgrade; a normal one-bar advance retains
	// its overlap request so provider corrections remain observable.
	legacyInactive := raw != nil && !hasLatest && authoritativeHistory() && missingCooldown == 30*time.Minute
	latestOnly := !reuseRead && (recheckLatest || missingMemo || legacyInactive)
	if !reuseRead && missingMemo && publicAlertSeriesNow(ctx).Sub(time.UnixMilli(state.LatestMissing.CheckedAt)) < missingCooldown {
		report("Reusing known missing closed candle; waiting to recheck publication")
		return "", publicAlertMissingCandleError(end, d)
	}
	type span struct{ from, to int64 }
	ranges := []span{}
	if reuseRead {
		// Successful prior absence/partial reads remain unavailable; reuse their
		// saved inputs without claiming a complete candle or hiding its error.
	} else if len(bars) == 0 {
		ranges = append(ranges, span{from, end})
	} else {
		if first > from && !olderChecked {
			ranges = append(ranges, span{from, min(first, end)})
		}
		repairFrom := max(from, state.CheckedThrough-d)
		for _, c := range bars {
			if c.Time >= from && c.Time < end && c.Quality != "authoritative" {
				repairFrom = min(repairFrom, c.Time)
			}
		}
		latest, hasLatest := bars[latestOpen]
		if state.CheckedThrough < end || !hasLatest || latest.Quality != "authoritative" || repairFrom < max(from, state.CheckedThrough-d) {
			ranges = append(ranges, span{repairFrom, end})
		}
	}
	if len(ranges) == 2 && ranges[0].to >= ranges[1].from {
		ranges = []span{{min(ranges[0].from, ranges[1].from), max(ranges[0].to, ranges[1].to)}}
	}
	var deferredRanges []span
	if latestOnly {
		// The previous successful current-window read found no latest candle.
		// Retry that one bucket first instead of repeatedly downloading an empty
		// warm-up window; only actual publication can make this series useful.
		deferredRanges, ranges = ranges, nil
	}
	fetch := func(from, to int64) (bool, error) {
		var rows []domain.Candle
		var e error
		if source == "hyperliquid" && period == "w1" {
			rows, e = hyperliquidAlertWeeklyHistory(ctx, adapter, filepath.Dir(filepath.Dir(root)), asset, from, to)
		} else {
			rows, e = adapter.History(ctx, key, from, to, 1000)
		}
		if e != nil {
			return false, e
		}
		for _, c := range rows {
			if err := c.Validate(); err != nil || !domain.CandleTimeAligned(key, c.Time) {
				return false, errors.New("public provider returned invalid candle data")
			}
			if c.Time < from || c.Time >= to || !c.Closed || c.Quality != "authoritative" {
				fetchedAuthoritative = false
			}
			if c.Time >= from && c.Time < to && c.Closed && domain.CandleCloseTime(key, c.Time) <= end {
				bars[c.Time] = c
			}
		}
		return len(rows) == 0, nil
	}
	for _, r := range ranges {
		for cursor := r.from; cursor < r.to; {
			pageEnd := min(r.to, cursor+1000*d)
			if source == freeCryptoAPISource && period == "d1" {
				pageEnd = min(r.to, freeCryptoAPIDailyPageEnd(cursor, 1000))
			}
			report("Downloading history (provider pacing and network)")
			if _, e := fetch(cursor, pageEnd); e != nil {
				return "", e
			}
			cursor = pageEnd
		}
	}
	// Keep one narrow publication-race repair on the initial check. On later
	// checks an expired absence memo reaches this directly, with no full window
	// or older-history reads before the latest candle is actually available.
	if !reuseRead && !latestReady() {
		report("Downloading latest closed candle")
		empty, e := fetch(latestOpen, end)
		if e != nil {
			return "", e
		}
		_, present := bars[latestOpen]
		if empty && !present && authoritativeHistory() {
			state.LatestMissing = &publicAlertMissingCandleEvidence{Cutoff: end, CheckedAt: publicAlertSeriesNow(ctx).UnixMilli()}
		} else {
			state.LatestMissing = nil
		}
	} else if latestReady() {
		state.LatestMissing = nil
	}
	// Warm-up counts actual bars, not calendar slots. Sparse markets can need
	// a longer window. Probe older pages before enrichment, with a hard horizon
	// and a wide empty-page stop for newly listed/retention-limited assets.
	count := func() int {
		n := 0
		for ts := range bars {
			if ts < end {
				n++
			}
		}
		return n
	}
	if latestOnly && latestReady() {
		// Publishing the latest candle can coincide with older candles becoming
		// available or corrected. Resume the original repair/overlap ranges
		// before enrichment or any search farther back.
		for _, r := range deferredRanges {
			for cursor := r.from; cursor < r.to; {
				pageEnd := min(r.to, cursor+1000*d)
				if source == freeCryptoAPISource && period == "d1" {
					pageEnd = min(r.to, freeCryptoAPIDailyPageEnd(cursor, 1000))
				}
				report("Downloading history (provider pacing and network)")
				if _, e := fetch(cursor, pageEnd); e != nil {
					return "", e
				}
				cursor = pageEnd
			}
		}
	}
	// Imported older bars and newly corrected provisional bars can invalidate
	// the earliest-history anchor independently of the current close.
	first = end
	for ts := range bars {
		first = min(first, ts)
	}
	olderChecked = state.OlderBackfill.reusable(first, from, end, d, plan.Bars, authoritativeHistory(), source)
	if !reuseRead && latestReady() && count() < plan.Bars && !olderChecked {
		horizon := int64(50000)
		if source == "hyperliquid" {
			horizon = 5000
			if period == "w1" {
				horizon = 5000 / 7
			}
		}
		// An isolated older download must not jump over an unfetched gap
		// immediately before the current window. Search back from that window,
		// counting all retained actual bars as additional reusable context.
		cursor := from
		floor := max(int64(0), end-horizon*d)
		emptyFrom, emptyTo := int64(0), int64(0)
		for count() < plan.Bars && cursor > floor {
			start := max(floor, cursor-1000*d)
			if source == freeCryptoAPISource && period == "d1" {
				start = max(floor, freeCryptoAPIDailyPageStart(cursor, 1000))
			}
			before := count()
			report("Downloading older indicator warm-up history")
			empty, e := fetch(start, cursor)
			if e != nil {
				return "", e
			}
			if empty {
				emptyFrom, emptyTo = start, cursor
			}
			cursor = start
			if count() == before {
				break
			}
		}
		state.BackfillThrough, state.BackfillBars = end, plan.Bars
		if authoritativeHistory() {
			first = end
			for ts := range bars {
				first = min(first, ts)
			}
			// Imported islands can predate this empty span. They do not prove
			// the intervening gap absent, so retain only exact-cutoff evidence.
			if emptyTo > first {
				emptyFrom, emptyTo = 0, 0
			}
			state.OlderBackfill = &publicAlertBackfillEvidence{Cutoff: end, Bars: plan.Bars, First: first, EmptyFrom: emptyFrom, EmptyTo: emptyTo}
		}
	}
	// A successful empty/provisional response does not prove publication of
	// the closing candle. Keep the checkpoint behind its first unverified bar
	// so a retry at this same scheduled cutoff actually contacts the provider.
	provenThrough := end
	if latest, ok := bars[latestOpen]; !ok || latest.Quality != "authoritative" {
		provenThrough = latestOpen
	}
	for _, c := range bars {
		if c.Time >= from && c.Time < end && c.Quality != "authoritative" {
			provenThrough = min(provenThrough, c.Time)
		}
	}
	if latestOnly && !latestReady() {
		// A successful absence probe verifies just the latest bucket. It must
		// not invent coverage of an intervening gap in a legacy retained series.
		provenThrough = state.CheckedThrough
	}
	if !reuseRead {
		state.CheckedThrough = max(state.CheckedThrough, provenThrough)
	}
	ordered := make([]domain.Candle, 0, len(bars))
	for _, c := range bars {
		ordered = append(ordered, c)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Time < ordered[j].Time })
	encoded, err := publicAlertRawCSV(ordered, true)
	if err != nil {
		return "", err
	}
	if len(encoded) > 32<<20 {
		return "", errors.New("public history exceeds the 32 MiB per-series bound; previous history preserved")
	}
	digest := sha256.Sum256(encoded)
	state.Checksum = hex.EncodeToString(digest[:])
	if cacheableRead && !reuseRead {
		state.HistoryRead = &publicAlertHistoryReadEvidence{Cutoff: end, Bars: plan.Bars, CheckedAt: historyReadAt.UnixMilli(), Checksum: state.Checksum}
	}
	previousChecksum := ""
	if raw != nil {
		previous := sha256.Sum256(raw)
		previousChecksum = hex.EncodeToString(previous[:])
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if state != previousState || state.Checksum != previousChecksum {
		report("Saving verified candle history")
		if err = publicAlertPublishRaw(rawPath, metadataPath, encoded, state, previousChecksum); err != nil {
			return "", err
		}
	} else {
		report("Reusing verified candle history")
	}
	eligible := []domain.Candle{}
	for _, c := range ordered {
		if c.Time < end {
			eligible = append(eligible, c)
		}
	}
	if len(eligible) == 0 || eligible[len(eligible)-1].Time != latestOpen {
		return "", publicAlertMissingCandleError(end, d)
	}
	if eligible[len(eligible)-1].Quality != "authoritative" {
		return "", fmt.Errorf("%w; latest public candle is provisional", errLiveAlertsPendingBar)
	}
	if len(eligible) < plan.Bars {
		for _, c := range eligible {
			if c.Quality != "authoritative" {
				return "", errors.New("required public candles are provisional; awaiting authoritative history")
			}
		}
		if !authoritativeHistory() {
			return "", errors.New("older public history was incomplete or outside the requested range; awaiting authoritative history")
		}
		return "", &publicAlertInsufficientHistory{Required: plan.Bars, Available: len(eligible), Period: period}
	}
	for _, c := range eligible[len(eligible)-plan.Bars:] {
		if c.Quality != "authoritative" {
			return "", errors.New("required public candles are provisional; awaiting authoritative history")
		}
	}
	input, err := publicAlertRawCSV(eligible, false)
	if err != nil {
		return "", err
	}
	fromDate := time.Unix(eligible[0].Time, 0).UTC().Format("2006-01-02")
	toDate := time.Unix(end, 0).UTC().AddDate(0, 0, 1).Format("2006-01-02")
	name := stem + "-" + fromDate + "-" + toDate + ".csv"
	cachePath := filepath.Join(root, "raw", stem+".enriched.json")
	cacheKey := publicAlertEnrichmentKey(input, plan, worker.fingerprint)
	report("Checking reusable indicators")
	if publicAlertReuseEnriched(cachePath, filepath.Join(directory, name), cacheKey) {
		report("Reusing verified indicators")
		return name, ctx.Err()
	}
	work, err := os.MkdirTemp(root, ".prepare-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	inputPath, outputPath := filepath.Join(work, "input.csv"), filepath.Join(work, "enriched.csv")
	if err = writeSyncedExclusive(inputPath, input); err != nil {
		return "", err
	}
	report("Enriching indicators")
	if err = worker.enrich(period, inputPath, outputPath); err != nil {
		return "", err
	}
	report("Saving enriched history")
	output, err := publicAlertReadBounded(outputPath, 128<<20)
	if err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = publicAlertAtomicWrite(filepath.Join(directory, name), output); err != nil {
		return "", err
	}
	if err = publicAlertSaveEnriched(cachePath, cacheKey, output); err != nil {
		return "", err
	}
	// Only this application's previous derived snapshot is replaced. Raw venue
	// history remains durable, and files belonging to other assets are untouched.
	entries, _ := os.ReadDir(directory)
	for _, entry := range entries {
		if entry.Name() != name && strings.HasPrefix(entry.Name(), stem+"-") && downloadFilename.MatchString(entry.Name()) && entry.Type().IsRegular() {
			_ = os.Remove(filepath.Join(directory, entry.Name()))
		}
	}
	return name, nil
}

func publicAlertReadRawForSource(data []byte, key domain.FeedKey) ([]domain.Candle, error) {
	if key.Exchange == freeCryptoAPISource {
		bars, err := readFreeCryptoAPICSVBytes(data, true)
		if err != nil {
			return nil, err
		}
		for _, bar := range bars {
			if !domain.CandleTimeAligned(key, bar.Time) {
				return nil, errors.New("invalid cached FreeCryptoAPI candle alignment")
			}
		}
		return bars, nil
	}
	return publicAlertReadRaw(data, exchange.TimeframeSeconds(key.Timeframe))
}

func publicAlertReadRaw(data []byte, d int64) ([]domain.Candle, error) {
	r := csv.NewReader(bytes.NewReader(data))
	header, err := r.Read()
	if err != nil || strings.Join(header, ",") != "timestamp,open,high,low,close,volume,quality" {
		return nil, errors.New("invalid public history CSV header")
	}
	rows := []domain.Candle{}
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		ts, err := strconv.ParseInt(row[0], 10, 64)
		if err != nil || ts%1000 != 0 {
			return nil, errors.New("invalid cached public timestamp")
		}
		c, err := exchange.ParseCandle(ts/1000, row[1], row[2], row[3], row[4], row[5], true, row[6], 0)
		if err != nil {
			return nil, err
		}
		bar, err := c.Candle()
		if err != nil || exchange.BucketStart(bar.Time, d) != bar.Time {
			return nil, errors.New("invalid cached public candle")
		}
		if len(rows) > 0 && rows[len(rows)-1].Time >= bar.Time {
			return nil, errors.New("cached public candles are not strictly ordered")
		}
		rows = append(rows, bar)
	}
	return rows, nil
}

func publicAlertRawCSV(bars []domain.Candle, quality bool) ([]byte, error) {
	for _, bar := range bars {
		if bar.VolumeUnavailable {
			return freeCryptoAPICSV(bars, quality)
		}
	}
	var buffer bytes.Buffer
	w := csv.NewWriter(&buffer)
	header := []string{"timestamp", "open", "high", "low", "close", "volume"}
	if quality {
		header = append(header, "quality")
	}
	_ = w.Write(header)
	for _, c := range bars {
		row := []string{strconv.FormatInt(c.Time*1000, 10)}
		for _, v := range []float64{c.Open, c.High, c.Low, c.Close, c.Volume} {
			row = append(row, strconv.FormatFloat(v, 'g', -1, 64))
		}
		if quality {
			row = append(row, c.Quality)
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buffer.Bytes(), w.Error()
}

type publicAlertRawJournal struct {
	State            publicAlertRawState `json:"state"`
	PreviousChecksum string              `json:"previousChecksum"`
}

func publicAlertPublishRaw(rawPath, metadataPath string, data []byte, state publicAlertRawState, previousChecksum string) error {
	release, lockErr := publicHistoryPublications.acquireKey(context.Background(), rawPath)
	if lockErr != nil {
		return lockErr
	}
	defer release()
	current, err := publicAlertReadBounded(rawPath, 32<<20)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	currentChecksum := ""
	if current != nil {
		digest := sha256.Sum256(current)
		currentChecksum = hex.EncodeToString(digest[:])
	}
	if currentChecksum != previousChecksum {
		return errors.New("public history changed during preparation; original preserved")
	}
	journal := publicAlertRawJournal{State: state, PreviousChecksum: previousChecksum}
	encoded, _ := json.Marshal(journal)
	if err = publicAlertAtomicWrite(metadataPath+".pending", append(encoded, '\n')); err != nil {
		return err
	}
	if err = publicAlertAtomicWrite(rawPath, data); err != nil {
		return err
	}
	metadata, _ := json.Marshal(state)
	if err = publicAlertAtomicWrite(metadataPath, append(metadata, '\n')); err != nil {
		return err
	}
	return os.Remove(metadataPath + ".pending")
}

// A tiny write-ahead journal makes the raw CSV and its identity/checkpoint
// recoverable together. A crash between renames never poisons all future checks.
func publicAlertRecoverRaw(rawPath, metadataPath string, identity publicAlertRawState) error {
	encoded, err := publicAlertReadBounded(metadataPath+".pending", 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var journal publicAlertRawJournal
	if json.Unmarshal(encoded, &journal) != nil || journal.State.Source != identity.Source || journal.State.Market != identity.Market || journal.State.NativeID != identity.NativeID || journal.State.Period != identity.Period || len(journal.State.Checksum) != 64 {
		return errors.New("invalid public cache publication journal; original preserved")
	}
	current, err := publicAlertReadBounded(rawPath, 32<<20)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	checksum := ""
	if current != nil {
		digest := sha256.Sum256(current)
		checksum = hex.EncodeToString(digest[:])
	}
	if checksum == journal.State.Checksum {
		metadata, _ := json.Marshal(journal.State)
		if err = publicAlertAtomicWrite(metadataPath, append(metadata, '\n')); err != nil {
			return err
		}
	} else if checksum != journal.PreviousChecksum {
		return errors.New("public cache changed during interrupted publication; original preserved")
	}
	return os.Remove(metadataPath + ".pending")
}

func publicAlertReadBounded(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("saved public history must be a regular file within its bounded size; original preserved")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !os.SameFile(info, current) {
		return nil, errors.New("public history changed before reading")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("public history exceeded its bounded size while reading")
	}
	return data, err
}

func publicAlertAtomicWrite(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("public history destination must be a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".public-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(data)
	err = errors.Join(writeErr, f.Sync(), f.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	if parent, e := os.Open(filepath.Dir(path)); e == nil {
		_ = parent.Sync()
		_ = parent.Close()
	}
	return nil
}

type publicAlertWorker struct {
	cmd         *exec.Cmd
	in          io.WriteCloser
	encode      *json.Encoder
	decode      *json.Decoder
	stderr      tailBuffer
	fingerprint string
}

func startPublicAlertWorker(ctx context.Context, runtime workerRuntime, plans map[string]publicAlertPlan) (*publicAlertWorker, map[string]publicAlertPlan, error) {
	w := &publicAlertWorker{}
	w.fingerprint = publicAlertRuntimeFingerprint(runtime)
	w.cmd = exec.CommandContext(ctx, runtime.node, "-e", publicAlertWorkerScript, filepath.Dir(runtime.worker))
	configureProcess(w.cmd)
	in, err := w.cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	w.in, w.encode = in, json.NewEncoder(in)
	out, err := w.cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, nil, err
	}
	w.decode = json.NewDecoder(bufio.NewReaderSize(out, 65536))
	w.cmd.Stderr = &w.stderr
	if err = w.cmd.Start(); err != nil {
		in.Close()
		return nil, nil, err
	}
	if err = w.encode.Encode(map[string]any{"plans": plans}); err != nil {
		w.close()
		return nil, nil, err
	}
	var result struct {
		Plans map[string]publicAlertPlan `json:"plans"`
		Error string                     `json:"error"`
	}
	if err = w.decode.Decode(&result); err != nil {
		w.close()
		return nil, nil, fmt.Errorf("prepare public indicator runtime: %w %s", err, cleanMessage(w.stderr.String()))
	}
	if result.Error != "" {
		w.close()
		return nil, nil, errors.New(result.Error)
	}
	for period, plan := range result.Plans {
		if plan.Bars < 2 || plan.Bars > 50000 || plan.Bars < plan.Extra+1 {
			w.close()
			return nil, nil, fmt.Errorf("required %s warm-up exceeds the supported 50,000-bar bound", period)
		}
	}
	return w, result.Plans, nil
}

func (w *publicAlertWorker) enrich(period, input, output string) error {
	if err := w.encode.Encode(map[string]string{"period": period, "input": input, "output": output}); err != nil {
		return err
	}
	var result struct {
		Error string `json:"error"`
	}
	if err := w.decode.Decode(&result); err != nil {
		return fmt.Errorf("public indicator worker: %w", err)
	}
	if result.Error != "" {
		return errors.New(result.Error)
	}
	return nil
}

func (w *publicAlertWorker) close() { _ = w.in.Close(); _ = w.cmd.Wait() }

// Reuse the pinned production recipe recovery and calculators. Warm-up counts
// come from the installed constructors' getRequiredInputs(), including the
// extra signal smoothing required by MACD histogram/signal fields. Each batch
// owns a bounded set of cancellable children, shared across concurrent checks.
const publicAlertWorkerScript = `
'use strict';
const path=require('node:path'),fs=require('node:fs/promises'),readline=require('node:readline');
const root=process.argv[1],{calculator,line,writeAll}=require(path.join(root,'enrich-worker.cjs'));
const {recipesFor,records}=require(path.join(root,'refresh-worker.cjs'));
const base=['timestamp','open','high','low','close','volume'];
const emit=x=>process.stdout.write(JSON.stringify(x)+'\n');
async function required(recipe,fields,period){
 const api=await import(path.join(root,'node_modules/trading-signals/dist/index.js')),p=recipe.parameters,id=recipe.indicator;
 const {isCalendarRange,calendarRangeOffset}=await import(path.join(root,'calendar-ranges.mjs'));
 if(isCalendarRange(id)){const step={s1:1,m1:60,m5:300,m15:900,m30:1800,h1:3600,h4:14400}[period];return Math.ceil((id.includes('week')?7:1)*(calendarRangeOffset(id)+1)*86400/step)+1;}
 if(['weekday','hour'].includes(id))return 1;
 if(['low','high','tenkan','kijun'].includes(id))return p.period;
 if(id==='ichimoku')return Math.max(...fields.map(f=>f.startsWith('tenkan_')?p.conversion:f.startsWith('kijun_')?p.base:f.startsWith('senkou_a_')?Math.max(p.conversion,p.base):f.startsWith('senkou_b_')?p.spanB:f.startsWith('senkou_midpoint_')?Math.max(p.conversion,p.base,p.spanB):1));
 if(id==='macd')return p.slow+(fields.some(f=>/^macd_(signal|histogram)_/.test(f))?p.signal-1:0);
 const simple={sma:'SMA',ema:'EMA',wma:'WMA',wsma:'WSMA',rma:'RMA',dema:'DEMA',tema:'TEMA',trima:'TRIMA',zlema:'ZLEMA',hma:'HMA',kama:'KAMA',rsi:'RSI',roc:'ROC',mom:'MOM',cci:'CCI',adx:'ADX',adxr:'ADXR',dx:'DX',atr:'ATR',obv:'OBV',vwma:'VWMA',mfi:'MFI',cmf:'CMF',force:'ForceIndex',stochrsi:'StochasticRSI'};
 let indicator;
 if(simple[id])indicator=new api[simple[id]](p.period);
 else if(id==='alma')indicator=new api.ALMA(p.period,p.offset,p.sigma);
 else if(id==='bb'||id==='bbw')indicator=new api.BollingerBands(p.period,p.deviation);
 else if(id==='donchian')indicator=new api.DonchianChannels(p.period);
 else if(id==='stochastic')indicator=new api.StochasticOscillator({kPeriod:p.k,kSlowingPeriod:p.slowing,dPeriod:p.d});
 else if(id==='ao')indicator=new api.AO(p.fast,p.slow);
 else if(id==='ac')indicator=new api.AC(p.fast,p.slow,p.signal);
 else {const ctor={tr:'TR',vwap:'VWAP',ad:'AD',pvt:'PVT'}[id];if(ctor)indicator=new api[ctor]();}
 if(!indicator?.getRequiredInputs)throw Error('Cannot determine complete indicator warm-up for '+id);
 return indicator.getRequiredInputs();
}
(async()=>{
 let plans,recipes;
 for await(const text of readline.createInterface({input:process.stdin,crlfDelay:Infinity})){
  try{
   const request=JSON.parse(text);
   if(!plans){
    plans=request.plans;recipes={};
    for(const [period,plan]of Object.entries(plans)){
     recipes[period]=await recipesFor(base,[],plan.fields,period);
     let warm=1;for(const recipe of recipes[period])warm=Math.max(warm,await required(recipe,plan.fields,period));
     plan.bars=warm+plan.extra;
    }
    emit({plans});continue;
   }
   const plan=plans[request.period],calculators=[];
   let columns=[],positions=[];
   const handle=await fs.open(request.output,'wx',0o600);let count=0,tail=[],buffer='';
   try{
    for await(const row of records(request.input)){
     if(!count++){for(const recipe of recipes[request.period])calculators.push(await calculator(recipe,row,request.period));columns=[...new Set([...row,...calculators.flatMap(c=>c.columns)])];positions=plan.fields.map(f=>columns.indexOf(f));if(positions.some(p=>p<0))throw Error('Required public condition field is unavailable (this provider may not supply volume).');await writeAll(handle,line(columns));continue;}
     const values=[...row];
     for(const calculate of calculators){const derived=calculate.next(row,count);calculate.columns.forEach((column,i)=>{values[columns.indexOf(column)]=derived[i];});}
     tail.push(values);if(tail.length>plan.extra+1)tail.shift();
     buffer+=line(values);if(buffer.length>=131072){await writeAll(handle,buffer);buffer='';}
    }
    if(buffer)await writeAll(handle,buffer);await handle.sync();
   }finally{await handle.close();}
   if(count-1<plan.bars||tail.some(row=>positions.some(p=>row[p]===''||!Number.isFinite(Number(row[p])))))throw Error('Required indicator/rule history is still warming up or undefined; public bars were saved for reuse.');
   emit({ok:true});
  }catch(error){emit({error:String(error?.message||error).slice(0,4000)});if(!plans)break;}
 }
})().catch(error=>{emit({error:String(error?.message||error)});process.exitCode=1;});
`
