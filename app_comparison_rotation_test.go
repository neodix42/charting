package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"cryptodesk/internal/comparison"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
	"cryptodesk/internal/market"
	"cryptodesk/internal/rotation"
	"cryptodesk/internal/storage"
)

type rotationAppAdapter struct {
	provider       string
	streams, reads *atomic.Int32
}

func (a rotationAppAdapter) Instruments(context.Context) ([]domain.Instrument, error) {
	if a.provider != "coinbase" {
		return nil, nil
	}
	return []domain.Instrument{{NativeID: "ONE-USD", Market: "spot", BaseAsset: "ONE", QuoteAsset: "USD", Availability: "available", SupportedIntervals: []string{"1d"}}}, nil
}
func (a rotationAppAdapter) History(ctx context.Context, key domain.FeedKey, from, to int64, n int) ([]domain.Candle, error) {
	a.reads.Add(1)
	if key.Exchange != "coinbase" || key.Market != "spot" || key.Instrument != "ONE-USD" || key.Timeframe != "1d" {
		return nil, errors.New("rotation changed its exact market")
	}
	last := time.Now().Unix()/86400*86400 - 86400
	rows := []domain.Candle{}
	for at := from; at < to; at += 86400 {
		price := 100 + float64((at-(last-90*86400))/86400)
		rows = append(rows, domain.Candle{Time: at, Open: price, High: price, Low: price, Close: price, Volume: 2, Closed: true, Quality: "authoritative"})
	}
	return rows, ctx.Err()
}
func (a rotationAppAdapter) Stream(context.Context, domain.FeedKey, func([]domain.Candle, domain.Health)) error {
	a.streams.Add(1)
	return errors.New("rotation must not open live streams")
}

func TestComparisonRotationFacadeIsReadOnlyAndUsesPublicHistory(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var streams, reads atomic.Int32
	service := market.New(market.Options{Factory: func(provider string) (exchange.Adapter, error) {
		return rotationAppAdapter{provider, &streams, &reads}, nil
	}})
	defer service.Close()
	app := &App{store: store, market: service, ctx: context.Background()}
	result, err := app.AnalyzeComparisonRotation("comparison-rotation-facade", []string{comparison.MarketID("coinbase", "spot", "ONE-USD")}, rotation.DefaultConfig())
	if app.comparison != nil {
		defer app.comparison.Close()
	}
	if err != nil || result.Recommendation.Action != "BUY" || result.Assets[0].Return90d == nil || *result.Assets[0].Return90d < 89.99 {
		t.Fatal(result, err)
	}
	progress, err := app.GetComparisonRotationProgress("comparison-rotation-facade")
	if err != nil || progress.Completed != 1 || progress.Total != 1 {
		t.Fatal(progress, err)
	}
	if streams.Load() != 0 || reads.Load() != 1 || service.Diagnostics().ActiveLeases != 0 || app.jforex != nil {
		t.Fatal("read-only rotation opened a live session", service.Diagnostics())
	}
}

func TestComparisonRotationFacadeRetainsCancellationBeforeLazyInitialization(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "workspace.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var factories atomic.Int32
	service := market.New(market.Options{Factory: func(string) (exchange.Adapter, error) {
		factories.Add(1)
		return nil, errors.New("early cancellation must not reach providers")
	}})
	defer service.Close()
	app := &App{store: store, market: service, ctx: context.Background()}
	app.CancelComparisonRequest("comparison-rotation-early")
	if app.comparison == nil {
		t.Fatal("early cancellation was not recorded")
	}
	defer app.comparison.Close()
	_, err = app.AnalyzeComparisonRotation("comparison-rotation-early", []string{comparison.MarketID("coinbase", "spot", "ONE-USD")}, rotation.DefaultConfig())
	if !errors.Is(err, context.Canceled) || factories.Load() != 0 {
		t.Fatal("cancelled analysis requested providers", err)
	}
}
