package screener

import (
	"context"
	"crypto/sha256"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// Legacy overlapping files use the same publication journal and indicator
// replay as downloads, without requiring credentials or a provider request.
func (m *Manager) consolidateFreeCryptoAPIHistory(ctx context.Context, directory, originalName, work string, job Job, plan downloadPlan, originals map[string]os.FileInfo, progress func(string)) (string, error) {
	key := domain.FeedKey{Exchange: freeCryptoAPISource, Market: "spot", Timeframe: publicAlertIntervals[job.Timeframe]}
	step := exchange.TimeframeSeconds(key.Timeframe)
	if step <= 0 {
		return originalName, errors.New("invalid FreeCryptoAPI consolidation timeframe")
	}
	all := map[int64]domain.Candle{}
	recipes := []EnrichmentRequest{}
	for _, source := range plan.Inputs {
		if err := ctx.Err(); err != nil {
			return originalName, err
		}
		bars, err := readFreeCryptoAPIVerifiedCSV(directory, source.Name, step, job.AsOf)
		if err != nil {
			return originalName, err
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
	if len(all) == 0 {
		return originalName, errors.New("FreeCryptoAPI histories have no OHLC rows to consolidate")
	}
	ordered := make([]domain.Candle, 0, len(all))
	for _, bar := range all {
		ordered = append(ordered, bar)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Time < ordered[j].Time })
	coverage := []dataRange{}
	for _, bar := range ordered {
		if bar.Closed && bar.Quality == "authoritative" {
			coverage = append(coverage, dataRange{From: bar.Time * 1000, To: domain.CandleCloseTime(key, bar.Time) * 1000})
		}
	}
	data, err := freeCryptoAPICSV(ordered, false)
	if err != nil {
		return originalName, err
	}
	output := filepath.Join(work, "consolidated.csv")
	if err = publicAlertAtomicWrite(output, data); err != nil {
		return originalName, err
	}
	if progress != nil {
		progress("Consolidating local FreeCryptoAPI OHLC history and indicators")
	}
	data, recipes, err = m.replayHyperliquidIndicators(ctx, work, output, job.Timeframe, plan.Inputs, recipes)
	if err != nil {
		return originalName, err
	}
	digest := sha256.Sum256(data)
	metadata, err := downloadedMetadata(output, workerEvent{Coverage: hyperliquidUnionRanges(coverage), Rows: int64(len(ordered)), FirstTimestamp: ordered[0].Time * 1000, LastTimestamp: ordered[len(ordered)-1].Time * 1000, Checksum: hex.EncodeToString(digest[:]), Recipes: recipes})
	if err != nil {
		return originalName, err
	}
	for _, source := range plan.Inputs {
		if !source.Metadata.Verified || source.Metadata.Checksum == "" || !metadataMatches(source.Metadata, originals[source.Input]) {
			metadata.Verified = false
			break
		}
	}
	canonical, err := canonicalHistoryName(job.Symbol, job.Timeframe, job.From, job.To, plan.Inputs, metadata, directory)
	if err != nil {
		return originalName, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return originalName, err
	}
	if _, err = publishHistory(directory, canonical, output, plan.Inputs, originals, metadata); err != nil {
		return originalName, err
	}
	m.recordHistoryRenameLocked(directory, canonical, plan.Inputs)
	return canonical, nil
}
