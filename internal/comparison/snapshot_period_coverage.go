package comparison

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"cryptodesk/internal/domain"
)

// SnapshotAssetCoverage describes only the requested range. FirstAvailableTime
// is the first observed candle in that range, never a claimed listing date.
// If Error is set, coverage counts are unknown and must not be shown as zero gaps.
type SnapshotAssetCoverage struct {
	Asset              Asset  `json:"asset"`
	AvailableDays      int    `json:"availableDays"`
	MissingDays        int    `json:"missingDays"`
	ExcludedDays       int    `json:"excludedDays"`
	FirstAvailableTime int64  `json:"firstAvailableTime,omitempty"`
	LastAvailableTime  int64  `json:"lastAvailableTime,omitempty"`
	Error              string `json:"error,omitempty"`
}

type SnapshotPeriodCoverage struct {
	RequestedDays     int                     `json:"requestedDays"`
	RequiredStartTime int64                   `json:"requiredStartTime"`
	LastEndTime       int64                   `json:"lastEndTime"`
	ChartWeeks        int                     `json:"chartWeeks"`
	EligibleDays      int                     `json:"eligibleDays"`
	Assets            []SnapshotAssetCoverage `json:"assets"`
}

// CheckSnapshotPeriod reads genuine provider/cache candles without exporting
// files. It reports every selected source, including failures, so one unavailable
// asset cannot hide the remaining assets that need history.
func (m *Manager) CheckSnapshotPeriod(parent context.Context, id string, value View, periods []int, endTime int64, days int) (SnapshotPeriodCoverage, error) {
	var result SnapshotPeriodCoverage
	plan, err := m.planSnapshotPeriod(id, value, periods, endTime, days, MaxSnapshotHistoryDays)
	if err != nil {
		return result, err
	}
	ctx, _, done, err := m.snapshotOperation(parent, id)
	if err != nil {
		return result, err
	}
	defer done()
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
	result = SnapshotPeriodCoverage{
		RequestedDays: days, RequiredStartTime: plan.from, LastEndTime: plan.last, ChartWeeks: plan.maxWeeks,
		Assets: make([]SnapshotAssetCoverage, len(plan.view.Assets)),
	}
	histories := make([]map[int64]domain.Candle, len(result.Assets))
	seen := map[domain.FeedKey]bool{}
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, selection := range plan.view.Assets {
		asset, found := available[selection]
		if !found || asset.FeedKey == nil {
			message := "No matching market is available in the verified provider catalog; choose another source"
			if !strings.Contains(selection, "|") && catalog.AutoError != "" {
				message = catalog.AutoError
			}
			result.Assets[i] = SnapshotAssetCoverage{Asset: unavailableSelection(selection), Error: message}
			continue
		}
		asset = cloneAssets([]Asset{asset})[0]
		result.Assets[i].Asset = asset
		if seen[*asset.FeedKey] {
			result.Assets[i].Error = "This source and market is already selected; remove the duplicate"
			continue
		}
		seen[*asset.FeedKey] = true
		workers.Add(1)
		go func(i int, asset Asset) {
			defer workers.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			history, err := m.snapshotHistory(ctx, fmt.Sprintf("%s/%d", id, i), asset, plan.from, plan.last)
			if err != nil {
				result.Assets[i].Error = err.Error()
				return
			}
			histories[i] = history
			coverage := &result.Assets[i]
			coverage.AvailableDays = len(history)
			coverage.MissingDays = int((plan.last-plan.from)/day) + 1 - len(history)
			first := true
			for at := range history {
				if first || at < coverage.FirstAvailableTime {
					coverage.FirstAvailableTime = at
				}
				if first || at > coverage.LastAvailableTime {
					coverage.LastAvailableTime = at
				}
				first = false
			}
			for offset := 0; offset < days; offset++ {
				if !snapshotEndpointAvailable(history, plan.last-int64(offset)*day, periods) {
					coverage.ExcludedDays++
				}
			}
		}(i, asset)
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return SnapshotPeriodCoverage{}, err
	}
	for offset := 0; offset < days; offset++ {
		valid := true
		for _, history := range histories {
			if !snapshotEndpointAvailable(history, plan.last-int64(offset)*day, periods) {
				valid = false
				break
			}
		}
		if valid {
			result.EligibleDays++
		}
	}
	return result, nil
}
