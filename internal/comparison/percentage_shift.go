package comparison

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"

	"cryptodesk/internal/domain"
)

// Fixed, dated non-stablecoin market-cap universe used by the December 6
// report. This is not a live market-cap ranking or survivorship-free backtest.
var percentageShiftSymbols = []string{
	"BTC", "ETH", "BNB", "XRP", "SOL", "TRX", "HYPE", "ZEC", "LEO", "DOGE",
	"LINK", "WBT", "XMR", "ADA", "XLM", "NEAR", "BCH", "BTW", "CC", "LTC",
	"AVAX", "SUI", "UNI", "TON", "HBAR", "SHIB", "TAO", "CRO", "QNT", "RAIN",
}

// Preserve the research markets. Do not silently replace a missing fixed
// venue. Other rows prefer verified USD-quoted spot markets deterministically.
func percentageShiftMarket(symbol string, catalog Catalog) Asset {
	type preferredMarket struct{ exchange, market, native string }
	fixed := map[string]preferredMarket{
		"BTC":  {"coinbase", "spot", "BTC-USD"},
		"ETH":  {"binance", "spot", "ETHUSDT"},
		"HYPE": {"hyperliquid", "perpetual", "HYPE"},
		"ZEC":  {"binance", "spot", "ZECUSDT"},
		"NEAR": {"hyperliquid", "perpetual", "NEAR"},
		"XMR":  {"bybit", "perpetual", "XMRPERP"},
		"SUI":  {"binance", "spot", "SUIUSDC"},
		"TON":  {"coinbase", "spot", "TON-USD"},
		"QNT":  {"binance", "spot", "QNTUSDT"},
	}
	missing := Asset{ID: symbol, Symbol: symbol, Name: symbol}
	if p, ok := fixed[symbol]; ok {
		id := MarketID(p.exchange, p.market, p.native)
		for _, a := range catalog.Markets {
			if a.ID == id && a.Symbol == symbol && a.FeedKey != nil {
				return a
			}
		}
		missing.ID, missing.Exchange, missing.Market, missing.NativeID = id, p.exchange, p.market, p.native
		return missing
	}
	best, bestRank := missing, 100
	venues := map[string]int{"binance": 0, "bybit": 1, "coinbase": 2, "hyperliquid": 3}
	quotes := map[string]int{"USDT": 0, "USDC": 1, "USD": 2}
	for _, a := range catalog.Markets {
		if a.Symbol != symbol || a.Market != "spot" || a.FeedKey == nil || !usdQuote(a.QuoteAsset) {
			continue
		}
		v, venueOK := venues[a.Exchange]
		q, quoteOK := quotes[a.QuoteAsset]
		if !venueOK || !quoteOK {
			continue
		}
		rank := v*3 + q
		if rank < bestRank || rank == bestRank && a.ID < best.ID {
			best, bestRank = a, rank
		}
	}
	return best
}

// Review B is first-of-month midnight UTC. The signal is available at B-1d;
// its candle opens at B-2d. The baseline opens lookback calendar days earlier.
func percentageShiftTimes(year int) []int64 {
	times := make([]int64, 12)
	for i := range times {
		times[i] = time.Date(year, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC).Unix() - 2*day
	}
	return times
}

func percentageShiftPoints(times []int64, lookback int, now int64, bars []domain.Candle) []Point {
	prices := map[int64]float64{}
	seen := map[int64]bool{}
	for _, bar := range bars {
		if seen[bar.Time] {
			delete(prices, bar.Time)
			continue
		}
		seen[bar.Time] = true
		if bar.Time%day != 0 || bar.Validate() != nil || !bar.Closed || bar.Quality != "authoritative" || bar.Synthetic || bar.Approximate || bar.VolumeUnavailable || bar.Volume <= 0 {
			continue
		}
		prices[bar.Time] = bar.Close
	}
	points := make([]Point, len(times))
	today := now - now%day
	for i, end := range times {
		points[i].Time = end
		if end+2*day > today {
			continue
		}
		closePrice, ok := prices[end]
		if !ok {
			continue
		}
		points[i].Close = &closePrice
		start := end - int64(lookback)*day
		complete := true
		for at := start; at <= end; at += day {
			if _, ok := prices[at]; !ok {
				complete = false
				break
			}
		}
		if complete {
			pct := (closePrice/prices[start] - 1) * 100
			if !math.IsNaN(pct) && !math.IsInf(pct, 0) {
				points[i].Pct = &pct
			}
		}
	}
	return points
}

// Reuse Comparison's exact-market history/cache and cancellation. This
// analytical view does not modify saved chart selections or trade state.
func (m *Manager) PercentageDailyShift(parent context.Context, id string, year, lookback int) ([]Series, error) {
	now := m.opts.Now().UTC()
	if year < 2009 || year > now.Year() || lookback < 1 || lookback > 365 {
		return nil, fmt.Errorf("percentage daily shift requires a year from 2009 through %d and 1–365 lookback days", now.Year())
	}
	ctx, done, err := m.rotationOperation(parent, id, len(percentageShiftSymbols))
	if err != nil {
		return nil, err
	}
	defer done()
	catalog, err := m.loadCatalog(ctx)
	if err != nil {
		return nil, err
	}
	times := percentageShiftTimes(year)
	first, last := times[0]-int64(lookback)*day, times[0]
	today := now.Unix() - now.Unix()%day
	for _, at := range times {
		if at+2*day <= today {
			last = at
		}
	}
	rows := make([]Series, len(percentageShiftSymbols))
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, symbol := range percentageShiftSymbols {
		asset := percentageShiftMarket(symbol, catalog)
		rows[i] = Series{Asset: asset, Points: percentageShiftPoints(times, lookback, now.Unix(), nil)}
		if asset.FeedKey == nil {
			rows[i].Error = "Exact preferred market or supported USD-quoted spot market unavailable in the current catalog"
			continue
		}
		workers.Add(1)
		go func(index int, a Asset) {
			defer workers.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			bars, e := m.dailyHistory(ctx, fmt.Sprintf("%s/shift%d", id, index), a, first, last, true)
			if e != nil {
				rows[index].Error = e.Error()
				return
			}
			rows[index].Points = percentageShiftPoints(times, lookback, now.Unix(), bars)
		}(i, asset)
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return rows, nil
}
