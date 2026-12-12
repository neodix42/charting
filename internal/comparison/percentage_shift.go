package comparison

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	"cryptodesk/internal/domain"
)

// CoinGecko USD market-cap order as of 2026-12-12 08:41 UTC, excluding
// stablecoins, funds and tokenized gold. Keep the TON identity for the exact
// historical research venue after CoinGecko renamed the asset to GRAM.
var percentageShiftSymbols = []string{
	"BTC", "ETH", "BNB", "XRP", "SOL", "TRX", "HYPE", "ZEC", "LEO", "DOGE",
	"XMR", "WBT", "LINK", "ADA", "XLM", "BCH", "NEAR", "LTC", "BTW", "CC",
	"AVAX", "SUI", "UNI", "TON", "HBAR", "SHIB", "OKB", "CRO", "TAO", "QNT",
	"PEPE", "ENA", "AAVE", "RAIN", "PIEVERSE", "M", "JST", "HTX", "VVV", "ONDO",
	"ASTER", "SKY", "DOT", "BGB", "ALGO", "MORPHO", "ICP", "PUMP", "MNT", "WLD",
	"ETC", "GT", "ARB", "POL", "KAS", "NIGHT", "JUP", "PEARL", "PI", "KCS",
	"RENDER", "ATOM", "NEXO", "BDX", "INJ", "XDC", "币安人生", "LIT", "CAKE", "ZRO",
	"HASH", "STX", "FLR", "DASH", "BTT", "ETHFI", "VET", "FIL", "PYTH", "STRK",
	"APEPE", "DRV", "RAY", "APT", "BSV", "AERO", "STABLE", "SUN", "GRASS", "TRUMP",
	"TIA", "SPX", "OHM", "LUNC", "BTSE", "XTZ", "OZO", "PENGU", "CRV", "BEAM",
}

type percentageShiftMarketIdentity struct{ exchange, market, nativeID, symbol string }

// Preserve the exact research venues and resolve shared or renamed tickers
// only against verified market identities. The catalog still decides availability.
var percentageShiftExactMarkets = map[string][]percentageShiftMarketIdentity{
	"BTC":  {{"coinbase", "spot", "BTC-USD", "BTC"}},
	"ETH":  {{"binance", "spot", "ETHUSDT", "ETH"}},
	"HYPE": {{"hyperliquid", "perpetual", "HYPE", "HYPE"}},
	"ZEC":  {{"binance", "spot", "ZECUSDT", "ZEC"}},
	"NEAR": {{"hyperliquid", "perpetual", "NEAR", "NEAR"}},
	"XMR":  {{"bybit", "perpetual", "XMRPERP", "XMR"}},
	"SUI":  {{"binance", "spot", "SUIUSDC", "SUI"}},
	"TON":  {{"coinbase", "spot", "TON-USD", "TON"}},
	"QNT":  {{"binance", "spot", "QNTUSDT", "QNT"}},
	// The ranked Beam is the gaming chain. Binance uses BEAMX for this
	// token and formerly used BEAM for the unrelated privacy coin.
	"BEAM": {
		{"binance", "spot", "BEAMXUSDT", "BEAMX"},
		{"binance", "spot", "BEAMXUSDC", "BEAMX"},
		{"bybit", "spot", "BEAMUSDT", "BEAM"},
		{"coinbase", "spot", "BEAM-USD", "BEAM"},
	},
	// Ranked LIT is Lighter. The retired Binance LIT market was Litentry.
	"LIT": {
		{"bybit", "spot", "LITUSDT", "LIT"},
		{"coinbase", "spot", "LIGHTER-USD", "LIGHTER"},
	},
	// The ranked BitTorrent token trades as BTTC on Binance.
	"BTT": {
		{"binance", "spot", "BTTCUSDT", "BTTC"},
		{"bybit", "spot", "BTTUSDT", "BTT"},
	},
}

func percentageShiftMarket(symbol string, catalog Catalog) Asset {
	if exactMarkets, restricted := percentageShiftExactMarkets[symbol]; restricted {
		for _, target := range exactMarkets {
			id := MarketID(target.exchange, target.market, target.nativeID)
			for _, asset := range catalog.Markets {
				if asset.ID == id && asset.Symbol == target.symbol && asset.FeedKey != nil {
					asset.Symbol = symbol
					return asset
				}
			}
		}
		return Asset{}
	}
	var best Asset
	bestRank := 100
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

func percentageShiftPrices(bars []domain.Candle) map[int64]float64 {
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
	return prices
}

func percentageShiftPoint(end int64, lookback int, prices map[int64]float64) Point {
	point := Point{Time: end}
	closePrice, ok := prices[end]
	if !ok {
		return point
	}
	point.Close = &closePrice
	start := end - int64(lookback)*day
	for at := start; at < end; at += day {
		if _, ok := prices[at]; !ok {
			return point
		}
	}
	pct := (closePrice/prices[start] - 1) * 100
	if !math.IsNaN(pct) && !math.IsInf(pct, 0) {
		point.Pct = &pct
	}
	return point
}

func percentageShiftPoints(times []int64, lookback int, now int64, bars []domain.Candle) []Point {
	prices := percentageShiftPrices(bars)
	points := make([]Point, len(times))
	today := now - now%day
	for i, end := range times {
		points[i].Time = end
		if end+2*day > today {
			continue
		}
		points[i] = percentageShiftPoint(end, lookback, prices)
	}
	return points
}

// Reuse Comparison's exact-market history/cache and cancellation. This
// analytical view does not modify saved chart selections or trade state.
func (m *Manager) PercentageDailyShift(parent context.Context, id string, year, lookback, limit int) ([]Series, error) {
	now := m.opts.Now().UTC()
	if year < 2009 || year > now.Year() || lookback < 1 || lookback > 365 {
		return nil, fmt.Errorf("percentage daily shift requires a year from 2009 through %d and 1–365 lookback days", now.Year())
	}
	if limit == 0 {
		limit = 30
	}
	if limit != 30 && limit != 50 && limit != 100 {
		return nil, errors.New("percentage daily shift requires a Top 30, Top 50 or Top 100 universe")
	}
	ctx, done, err := m.rotationOperation(parent, id, limit)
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
	const latestLookback = 90
	latest := today - day
	latestFirst := latest - latestLookback*day
	for _, at := range times {
		if at+2*day <= today {
			last = at
		}
	}
	// A 90-day report also supplies strategy backtests. Include execution
	// and mark-to-market closes through year end (or the latest closed day).
	// Monthly signal dates remain unchanged.
	if lookback == 90 {
		last = min(time.Date(year+1, 1, 1, 0, 0, 0, 0, time.UTC).Unix()-day, latest)
	}
	// Share overlapping windows without filling the unused years between an
	// older report and the latest market data.
	shared := latestFirst <= last+day
	if shared {
		first, last = min(first, latestFirst), latest
	}
	rows := make([]Series, 0, limit)
	for i, symbol := range percentageShiftSymbols[:limit] {
		asset := percentageShiftMarket(symbol, catalog)
		if asset.FeedKey != nil {
			rows = append(rows, Series{Asset: asset, Rank: i + 1, Points: percentageShiftPoints(times, lookback, now.Unix(), nil)})
		}
	}
	var workers sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i := range rows {
		workers.Add(1)
		go func(row *Series) {
			defer workers.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			historyID := fmt.Sprintf("%s/shift%d", id, row.Rank)
			monthlyBars, monthlyErr := m.dailyHistory(ctx, historyID, row.Asset, first, last, true)
			if monthlyErr != nil {
				row.Error = monthlyErr.Error()
			} else {
				row.Points = percentageShiftPoints(times, lookback, now.Unix(), monthlyBars)
			}
			latestBars, latestErr := monthlyBars, monthlyErr
			if !shared {
				latestBars, latestErr = m.dailyHistory(ctx, historyID+"/latest", row.Asset, latestFirst, latest, true)
			}
			point := percentageShiftPoint(latest, latestLookback, percentageShiftPrices(latestBars))
			row.Latest = &point
			// The Strategies screen reuses the same validated closes, not rounded table percentages.
			if lookback == 90 {
				all := map[int64]float64{}
				if monthlyErr == nil {
					for at, price := range percentageShiftPrices(monthlyBars) {
						all[at] = price
					}
				}
				if latestErr == nil {
					for at, price := range percentageShiftPrices(latestBars) {
						all[at] = price
					}
				}
				row.StrategyCloses = make([]StrategyClose, 0, len(all))
				for at, price := range all {
					if at < today {
						row.StrategyCloses = append(row.StrategyCloses, StrategyClose{Time: at, Close: price})
					}
				}
				sort.Slice(row.StrategyCloses, func(i, j int) bool { return row.StrategyCloses[i].Time < row.StrategyCloses[j].Time })
			}
			if latestErr != nil {
				row.LatestError = latestErr.Error()
			}
		}(&rows[i])
	}
	workers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return rows, nil
}
