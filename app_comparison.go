package main

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"cryptodesk/internal/comparison"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/market"
	"cryptodesk/internal/rotation"
)

type comparisonMarketSource struct {
	market   *market.Service
	services *serviceStartup
}

func (source comparisonMarketSource) Instruments(ctx context.Context, provider string) ([]domain.Instrument, error) {
	return source.market.Instruments(ctx, provider)
}
func (source comparisonMarketSource) History(ctx context.Context, id string, key domain.FeedKey, from, to int64, limit int) (market.History, error) {
	if key.Exchange == "hyperliquid" && source.services != nil {
		if err := source.services.wait(ctx, "screener"); err != nil {
			return market.History{}, err
		}
	}
	return source.market.HistorySnapshot(ctx, id, key, from, to, limit)
}

// Comparison is initialized only when its screen is requested. The existing
// market service owns provider discovery, pacing, retained candles and cleanup.
func (a *App) comparisonService() (*comparison.Manager, context.Context, error) {
	if err := a.awaitBootstrap(false); err != nil {
		return nil, nil, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	if a.comparisonClosed || ctx.Err() != nil {
		return nil, nil, context.Canceled
	}
	if a.store == nil {
		return nil, nil, errors.New("Comparison profile is unavailable")
	}
	if a.market == nil {
		return nil, nil, errors.New("Comparison market data is unavailable")
	}
	if a.comparison == nil {
		a.comparison = comparison.New(a.store.Directory(), comparisonMarketSource{market: a.market, services: a.services})
	}
	return a.comparison, ctx, nil
}
func (a *App) GetComparisonView() (comparison.View, error) {
	manager, _, err := a.comparisonService()
	if err != nil {
		return comparison.View{}, err
	}
	return manager.View()
}
func (a *App) SaveComparisonView(view comparison.View) (comparison.View, error) {
	manager, _, err := a.comparisonService()
	if err != nil {
		return comparison.View{}, err
	}
	return manager.SaveView(view)
}
func (a *App) GetComparisonCatalog() (comparison.Catalog, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return comparison.Catalog{}, err
	}
	return manager.Catalog(ctx)
}
func (a *App) GetComparisonPercentageDailyShift(requestID string, year, lookback, limit int) ([]comparison.Series, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return nil, err
	}
	return manager.PercentageDailyShift(ctx, requestID, year, lookback, limit)
}

func (a *App) GetComparisonDailyChanges(requestID string, view comparison.View) (comparison.Result, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return comparison.Result{}, err
	}
	return manager.DailyChanges(ctx, requestID, view)
}
func (a *App) GetComparisonOverview(requestID string, view comparison.View) (comparison.Overview, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return comparison.Overview{}, err
	}
	return manager.Overview(ctx, requestID, view)
}
func (a *App) GetComparisonOverviewAt(requestID string, view comparison.View, endTime int64) (comparison.Overview, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return comparison.Overview{}, err
	}
	return manager.OverviewAt(ctx, requestID, view, endTime)
}
func (a *App) GetComparisonDailyChangesAt(requestID string, view comparison.View, endTime int64) (comparison.Result, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return comparison.Result{}, err
	}
	return manager.DailyChangesAt(ctx, requestID, view, endTime)
}
func (a *App) CancelComparisonRequest(requestID string) {
	a.mu.Lock()
	manager := a.comparison
	a.mu.Unlock()
	if manager == nil && (strings.HasPrefix(requestID, "comparison-snapshot-") || strings.HasPrefix(requestID, "comparison-rotation-")) {
		// Retain cancellation even when it beats the export's lazy service setup.
		manager, _, _ = a.comparisonService()
	}
	if manager != nil {
		manager.Cancel(requestID)
	}
}

func (a *App) AnalyzeComparisonRotation(requestID string, selections []string, config rotation.Config) (rotation.Result, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return rotation.Result{}, err
	}
	return manager.AnalyzeRotation(ctx, requestID, selections, config)
}

func (a *App) GetComparisonRotationProgress(requestID string) (comparison.RotationProgress, error) {
	manager, _, err := a.comparisonService()
	if err != nil {
		return comparison.RotationProgress{}, err
	}
	if len(requestID) == 0 || len(requestID) > 96 {
		return comparison.RotationProgress{}, errors.New("Invalid rotation request identity")
	}
	return manager.RotationProgress(requestID), nil
}

func (a *App) GetComparisonSnapshotDirectory() (string, error) {
	manager, _, err := a.comparisonService()
	if err != nil {
		return "", err
	}
	return manager.SnapshotDirectory()
}
func (a *App) ConfigureComparisonSnapshotDirectory(directory string) (string, error) {
	manager, _, err := a.comparisonService()
	if err != nil {
		return "", err
	}
	return manager.ConfigureSnapshotDirectory(directory)
}
func (a *App) ExportComparisonSnapshots(panels []comparison.Result) ([]string, error) {
	manager, _, err := a.comparisonService()
	if err != nil {
		return nil, err
	}
	return manager.ExportSnapshots(panels)
}
func (a *App) ChooseComparisonSnapshotDirectory() (string, error) {
	manager, _, err := a.comparisonService()
	if err != nil {
		return "", err
	}
	directory, err := manager.SnapshotDirectory()
	if err != nil {
		return "", err
	}
	if st, e := os.Stat(directory); e != nil || !st.IsDir() {
		directory = a.store.Directory()
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "Choose Comparison snapshot folder", DefaultDirectory: directory, CanCreateDirectories: true})
}

func (a *App) ExportComparisonSnapshotPeriod(requestID string, view comparison.View, periods []int, endTime int64, days int) (comparison.SnapshotPeriodResult, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return comparison.SnapshotPeriodResult{}, err
	}
	return manager.ExportSnapshotPeriod(ctx, requestID, view, periods, endTime, days)
}

func (a *App) CheckComparisonSnapshotPeriod(requestID string, view comparison.View, periods []int, endTime int64, days int) (comparison.SnapshotPeriodCoverage, error) {
	manager, ctx, err := a.comparisonService()
	if err != nil {
		return comparison.SnapshotPeriodCoverage{}, err
	}
	return manager.CheckSnapshotPeriod(ctx, requestID, view, periods, endTime, days)
}
