package main

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"cryptodesk/internal/candlestorage"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/jforex"
	"cryptodesk/internal/screener"
	"cryptodesk/internal/synthetic"
)

func (a *App) GetDucascopy() jforex.Info { return a.jforex.Info() }

func (a *App) RefreshDucascopyInstruments(force bool) ([]domain.Instrument, error) {
	ctx, cancel := a.ducascopyContext()
	defer cancel()
	items, err := a.jforex.RefreshInstruments(ctx, force)
	if err == nil && a.market != nil {
		a.market.InvalidateInstruments("dukascopy")
	}
	if err == nil {
		items = synthetic.Catalog(items, "")
	}
	return items, err
}

func (a *App) ConfigureDucascopy(settings jforex.Settings) (jforex.Info, error) {
	a.jforexMu.Lock()
	defer a.jforexMu.Unlock()
	before := a.jforex.Info()
	environment := strings.ToLower(strings.TrimSpace(settings.Environment))
	if environment == "" {
		environment = "demo"
	}
	changed := before.Username != strings.TrimSpace(settings.Username) || before.Environment != environment || settings.Password != "" || settings.ClearPassword
	firstSetup := !before.PasswordConfigured
	if changed && !firstSetup && a.market != nil && a.market.ProviderActive("dukascopy") {
		return before, errors.New("Close or reselect active Dukascopy charts before changing JForex credentials")
	}
	info, err := a.jforex.Configure(settings)
	if err == nil && changed && a.market != nil {
		if firstSetup {
			a.market.RestartUnconfiguredProvider("dukascopy")
		} else {
			a.market.ForgetProvider("dukascopy")
		}
	}
	return info, err
}

func (a *App) ducascopyContext() (context.Context, context.CancelFunc) {
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	// First connection may download the verified SDK dependencies before login.
	return context.WithTimeout(ctx, 5*time.Minute)
}

func (a *App) TestDucascopyConnection() (jforex.Info, error) {
	return a.TestDucascopyConnectionWithPIN("")
}

func (a *App) TestDucascopyConnectionWithPIN(pin string) (jforex.Info, error) {
	ctx, cancel := a.ducascopyContext()
	defer cancel()
	info, err := a.jforex.TestConnectionWithPIN(ctx, pin)
	if err == nil && a.market != nil {
		a.market.InvalidateInstruments("dukascopy")
	}
	return info, err
}

func (a *App) GetDucascopyLoginChallenge() (jforex.LoginChallenge, error) {
	ctx, cancel := a.ducascopyContext()
	defer cancel()
	return a.jforex.Challenge(ctx)
}

func (a *App) CancelDucascopyConnectionTest() jforex.Info { return a.jforex.CancelConnectionTest() }

// Public-provider candles always retain restart history and may also use a
// separate optional archive. JForex uses private chart/SDK caches scoped to the
// configured server/account, so demo/live snapshots never mix.
type chartCandleCache struct {
	manager      *candlestorage.Manager
	retained     *candlestorage.Manager
	ctx          context.Context
	forex        *jforex.Manager
	screener     *screener.Manager
	loadScreener func() (*screener.Manager, error)
}

func (cache chartCandleCache) Range(key domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
	if key.Exchange == "dukascopy" {
		if domain.IsCalculatedInstrument(key.Exchange, key.Instrument) {
			return []domain.Candle{}, nil
		}
		if cache.forex != nil {
			return cache.forex.CachedCandles(key, from, to, limit)
		}
		return []domain.Candle{}, nil
	}
	var retained []domain.Candle
	if (key.Exchange == "hyperliquid" || key.Exchange == "freecryptoapi") && (cache.screener != nil || cache.loadScreener != nil) {
		var err error
		scanner := cache.screener
		if cache.loadScreener != nil {
			scanner, err = cache.loadScreener()
			if err != nil {
				return nil, err
			}
		}
		if scanner != nil {
			if key.Exchange == "freecryptoapi" {
				// Cache ranges are inclusive and zero means unbounded; the
				// provider history reader follows exclusive adapter end bounds.
				exclusiveTo := to
				if to == 0 {
					exclusiveTo = 1<<63 - 1
				} else if to < 1<<63-1 {
					exclusiveTo++
				}
				retained, err = scanner.FreeCryptoAPIHistory(key, from, exclusiveTo, limit)
			} else {
				retained, err = scanner.HyperliquidHistory(key, from, to, limit)
			}
		}
		if err != nil {
			return nil, err
		}
	}
	var cached []domain.Candle
	ctx := cache.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	// Validation must finish before the first chart snapshot. Treating a pending
	// database as an empty cache starts provider downloads ahead of restoration.
	if cache.retained != nil {
		if err := cache.retained.WaitReady(ctx); err != nil {
			return nil, err
		}
		if _, message := cache.retained.StartupState(); message != "" {
			return nil, errors.New(message)
		}
		var err error
		cached, err = cache.retained.Range(key, from, to, limit)
		if err != nil {
			return nil, err
		}
	}
	if cache.manager != nil {
		if err := cache.manager.WaitReady(ctx); err != nil {
			return nil, err
		}
		var err error
		var archive []domain.Candle
		archive, err = cache.manager.Range(key, from, to, limit)
		if err != nil {
			return nil, err
		}
		// Automatic history holds the latest accepted updates; an optional
		// archive may contribute older rows without replacing newer snapshots.
		cached = mergeChartCandles(archive, cached, limit)
	}
	if len(retained) == 0 {
		return cached, nil
	}
	return mergeChartCandles(retained, cached, limit), nil
}

func mergeChartCandles(older, newer []domain.Candle, limit int) []domain.Candle {
	byTime := map[int64]domain.Candle{}
	for _, bar := range older {
		byTime[bar.Time] = bar
	}
	for _, bar := range newer {
		old, ok := byTime[bar.Time]
		if ok && (old.Closed && !bar.Closed || old.Closed && bar.Closed && old.Quality == "authoritative" && bar.Quality != "authoritative" && bar.Quality != "live") {
			continue
		}
		byTime[bar.Time] = bar
	}
	merged := make([]domain.Candle, 0, len(byTime))
	for _, bar := range byTime {
		merged = append(merged, bar)
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].Time < merged[j].Time })
	if limit > 0 && len(merged) > limit {
		merged = merged[len(merged)-limit:]
	}
	return merged
}

func (cache chartCandleCache) Put(key domain.FeedKey, bars []domain.Candle) {
	if key.Exchange == "dukascopy" {
		if domain.IsCalculatedInstrument(key.Exchange, key.Instrument) {
			return
		}
		if cache.forex != nil {
			native := make([]domain.Candle, 0, len(bars))
			for _, bar := range bars {
				if !bar.Synthetic && !bar.VolumeUnavailable {
					native = append(native, bar)
				}
			}
			if len(native) > 0 {
				cache.forex.StoreCandles(key, native)
			}
		}
		return
	}
	if cache.manager != nil {
		cache.manager.Put(key, bars)
	}
	if cache.retained != nil {
		cache.retained.Put(key, bars)
	}
}
