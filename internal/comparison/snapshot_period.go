package comparison

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"cryptodesk/internal/domain"
)

const MaxSnapshotDays = 366
const MaxSnapshotHistoryDays = 3650

type SnapshotPeriodResult struct {
	Directory       string `json:"directory"`
	RequestedDays   int    `json:"requestedDays"`
	ExportedDays    int    `json:"exportedDays"`
	FileCount       int    `json:"fileCount"`
	CommonStartTime int64  `json:"commonStartTime"`
	FirstEndTime    int64  `json:"firstEndTime"`
	LastEndTime     int64  `json:"lastEndTime"`
}

type snapshotPeriodPlan struct {
	view            View
	now, from, last int64
	maxWeeks        int
}

func (m *Manager) planSnapshotPeriod(id string, value View, periods []int, endTime int64, days, maxDays int) (snapshotPeriodPlan, error) {
	var plan snapshotPeriodPlan
	view, err := normalizeView(value)
	if err != nil {
		return plan, err
	}
	if days < 1 || days > maxDays {
		return plan, fmt.Errorf("Snapshot period requires 1–%d whole days", maxDays)
	}
	if len(id) == 0 || len(id) > 96 || len(view.Assets) == 0 {
		return plan, errors.New("Snapshot period requires a request identity and at least one asset")
	}
	if len(periods) != 1 && len(periods) != 4 {
		return plan, errors.New("Snapshot period requires one chart or the four overview periods")
	}
	maxWeeks := 0
	for i, weeks := range periods {
		if weeks < 1 || weeks > MaxWeeks || len(periods) == 4 && weeks != []int{2, 4, 8, 12}[i] {
			return plan, errors.New("Invalid Snapshot period chart lengths")
		}
		if weeks > maxWeeks {
			maxWeeks = weeks
		}
	}
	now := m.opts.Now().UTC().Unix()
	latest := now - now%day - day
	if endTime < 0 || endTime%day != 0 || endTime > latest {
		return plan, errors.New("Snapshot period end date must be a completed UTC day")
	}
	last := endTime
	if last == 0 {
		last = latest
	}
	from := last - int64(maxWeeks*7+days-1)*day
	if from < 0 {
		return plan, errors.New("Snapshot period cannot extend before 1970-01-01 UTC")
	}
	plan = snapshotPeriodPlan{view: view, now: now, from: from, last: last, maxWeeks: maxWeeks}
	return plan, nil
}

// snapshotOperation shares cancellation ownership between checks and exports.
// It does not inspect the Snapshot folder, so checks require no writable storage.
func (m *Manager) snapshotOperation(parent context.Context, id string) (context.Context, context.CancelFunc, func(), error) {
	if parent == nil {
		parent = context.Background()
	}
	m.mu.Lock()
	if at, cancelled := m.snapshotCancelled[id]; cancelled && m.opts.Now().Sub(at) <= 10*time.Minute {
		m.mu.Unlock()
		return nil, nil, nil, context.Canceled
	}
	if m.closed {
		m.mu.Unlock()
		return nil, nil, nil, errors.New("comparison is closed")
	}
	if len(m.snapshotRequests) != 0 {
		m.mu.Unlock()
		return nil, nil, nil, errors.New("A Snapshot period export or history check is already running")
	}
	// Public history uses existing provider pacing and cancellation. Allow one
	// bounded five-minute batch rather than restarting a deadline for each day.
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	stop := context.AfterFunc(m.ctx, cancel)
	current := &request{cancel: cancel}
	m.snapshotRequests[id] = current
	m.wg.Add(1)
	m.mu.Unlock()
	return ctx, cancel, func() {
		stop()
		cancel()
		m.mu.Lock()
		if m.snapshotRequests[id] == current {
			delete(m.snapshotRequests, id)
		}
		m.mu.Unlock()
		m.wg.Done()
	}, nil
}

func snapshotEndpointAvailable(history map[int64]domain.Candle, end int64, periods []int) bool {
	if _, ok := history[end]; !ok {
		return false
	}
	for _, weeks := range periods {
		if _, ok := history[end-int64(weeks*7)*day]; !ok {
			return false
		}
	}
	return true
}

// ExportSnapshotPeriod freezes sources and reads the union of all requested
// windows once, then rebases each shifted window from actual daily closes.
func (m *Manager) ExportSnapshotPeriod(parent context.Context, id string, value View, periods []int, endTime int64, days int) (SnapshotPeriodResult, error) {
	var result SnapshotPeriodResult
	plan, err := m.planSnapshotPeriod(id, value, periods, endTime, days, MaxSnapshotDays)
	if err != nil {
		return result, err
	}
	ctx, cancel, done, err := m.snapshotOperation(parent, id)
	if err != nil {
		return result, err
	}
	defer done()
	directory, err := m.SnapshotDirectory()
	if err != nil {
		return result, err
	}
	view, now, from, last, maxWeeks := plan.view, plan.now, plan.from, plan.last, plan.maxWeeks
	catalog, err := m.loadCatalog(ctx)
	if err != nil {
		return result, err
	}
	available := map[string]Asset{}
	for _, asset := range catalog.Assets {
		available[asset.ID] = asset
	}
	for _, asset := range catalog.Markets {
		available[asset.ID] = asset
	}
	assets := make([]Asset, len(view.Assets))
	seen := map[domain.FeedKey]bool{}
	for i, selection := range view.Assets {
		asset, found := available[selection]
		if !found || asset.FeedKey == nil {
			return result, fmt.Errorf("Snapshot period source unavailable for %s; choose an available market", selection)
		}
		if seen[*asset.FeedKey] {
			return result, errors.New("Snapshot period contains duplicate source markets")
		}
		seen[*asset.FeedKey] = true
		assets[i] = cloneAssets([]Asset{asset})[0]
	}
	histories := make([]map[int64]domain.Candle, len(assets))
	var workers sync.WaitGroup
	var firstErr error
	var errorMu sync.Mutex
	slots := make(chan struct{}, 4)
	for i, asset := range assets {
		workers.Add(1)
		go func(i int, asset Asset) {
			defer workers.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			bars, e := m.snapshotHistory(ctx, fmt.Sprintf("%s/%d", id, i), asset, from, last)
			if e != nil {
				errorMu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("%s: %w", asset.Symbol, e)
					cancel()
				}
				errorMu.Unlock()
				return
			}
			histories[i] = bars
		}(i, asset)
	}
	workers.Wait()
	if firstErr != nil {
		return result, firstErr
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	// Only export endpoints and all active baselines that genuinely overlap.
	// Missing interior observations remain NA, exactly as in ordinary Snapshot.
	ends := []int64{}
	for offset := 0; offset < days; offset++ {
		end := last - int64(offset)*day
		valid := true
		for _, history := range histories {
			if !snapshotEndpointAvailable(history, end, periods) {
				valid = false
				break
			}
		}
		if valid {
			ends = append(ends, end)
		}
	}
	if len(ends) == 0 {
		return result, errors.New("No requested snapshot dates have a completed endpoint and shared starting candle for every selected asset and chart period")
	}
	result = SnapshotPeriodResult{Directory: directory, RequestedDays: days, ExportedDays: len(ends), FileCount: len(ends) * len(periods), CommonStartTime: ends[len(ends)-1] - int64(maxWeeks*7)*day, FirstEndTime: ends[len(ends)-1], LastEndTime: ends[0]}
	_, err = publishSnapshotTables(ctx, directory, result.FileCount, func(index int) (Result, []byte, error) {
		end, weeks := ends[index/len(periods)], periods[index%len(periods)]
		panel := Result{RequestID: id, Weeks: weeks, BaselineTime: end - int64(weeks*7)*day, LastClosedTime: end, AsOf: now, Series: make([]Series, len(assets))}
		for i, asset := range assets {
			panel.Series[i] = seriesFromCloses(asset, histories[i], panel.BaselineTime, end)
			if panel.Series[i].Error != "" {
				return panel, nil, errors.New(panel.Series[i].Error)
			}
		}
		table, e := snapshotTable(panel)
		return panel, table, e
	})
	if err != nil {
		return SnapshotPeriodResult{}, err
	}
	return result, nil
}

func (m *Manager) snapshotHistory(ctx context.Context, id string, asset Asset, from, last int64) (map[int64]domain.Candle, error) {
	bars, err := m.dailyHistory(ctx, id, asset, from, last, false)
	if err != nil {
		return nil, err
	}
	result := make(map[int64]domain.Candle, len(bars))
	for _, bar := range bars {
		result[bar.Time] = bar
	}
	return result, nil
}

// dailyHistory shares retrieval, paging and complete-page caching. Rotation
// retains rejected observations for precise diagnostics; snapshot/export callers
// keep their strict validation contract. Rejected pages never establish cache
// completeness, and no provisional/invalid row is silently repaired.
func (m *Manager) dailyHistory(ctx context.Context, id string, asset Asset, from, last int64, observed bool) ([]domain.Candle, error) {
	result := []domain.Candle{}
	for start := from; start <= last; {
		end := start + 1000*day
		if end > last+day {
			end = last + day
		}
		key := pageKey{Feed: *asset.FeedKey, From: start, To: end}
		m.mu.Lock()
		var cached []domain.Candle
		for candidate, p := range m.pages {
			if candidate.Feed == key.Feed && candidate.From <= start && candidate.To >= end {
				for _, bar := range p.Bars {
					if bar.Time >= start && bar.Time < end {
						cached = append(cached, bar)
					}
				}
				break
			}
		}
		m.mu.Unlock()
		bars := cached
		reused := len(cached) == int((end-start)/day)
		if !reused {
			history, err := m.opts.Source.History(ctx, fmt.Sprintf("%s/%d", id, (start-from)/(1000*day)), *asset.FeedKey, start, end, int((end-start)/day))
			if err != nil {
				return nil, err
			}
			bars = history.Bars
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		valid := []domain.Candle{}
		complete := true
		seen := map[int64]bool{}
		for _, bar := range bars {
			if bar.Time < start || bar.Time >= end {
				continue
			}
			if observed {
				result = append(result, bar)
			}
			if bar.Time%day != 0 || bar.Validate() != nil {
				if !observed {
					return nil, errors.New("Provider returned an invalid daily candle")
				}
				complete = false
				continue
			}
			if seen[bar.Time] {
				if !observed {
					return nil, errors.New("Provider returned duplicate daily candles")
				}
				complete = false
				continue
			}
			seen[bar.Time] = true
			if !bar.Closed || bar.Quality != "authoritative" {
				continue
			}
			if !observed {
				result = append(result, bar)
			}
			valid = append(valid, bar)
		}
		if !reused && complete && len(valid) == int((end-start)/day) {
			m.mu.Lock()
			if ctx.Err() == nil && !m.closed {
				if len(m.pages) >= 40 {
					var oldest pageKey
					var at time.Time
					for k, p := range m.pages {
						if at.IsZero() || p.At.Before(at) {
							oldest, at = k, p.At
						}
					}
					delete(m.pages, oldest)
				}
				m.pages[key] = page{Bars: append([]domain.Candle(nil), valid...), At: m.opts.Now()}
			}
			m.mu.Unlock()
		}
		start = end
	}
	return result, nil
}
