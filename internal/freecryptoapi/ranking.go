package freecryptoapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"time"
)

const maxRankedCoins = 200

type rankedCoin struct {
	symbol string
	rank   int
}

type cachedRanking struct {
	coins []rankedCoin
	limit int
	at    time.Time
}

func (r cachedRanking) symbols(limit int) []string {
	symbols := make([]string, 0, min(limit, len(r.coins)))
	for _, coin := range r.coins {
		if coin.rank > limit {
			break
		}
		symbols = append(symbols, coin.symbol)
	}
	return symbols
}

// MarketCapRankedSymbols is an explicit provider request. FreeCryptoAPI charges
// one credit per coin, so ordinary catalog discovery does not call it.
func (s *Service) MarketCapRankedSymbols(ctx context.Context, limit int) ([]string, error) {
	if limit < 1 || limit > maxRankedCoins {
		return nil, errors.New("FreeCryptoAPI ranking count must be between 1 and 200")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	auth, err := s.credentials()
	if err != nil {
		return nil, err
	}
	select {
	case s.rankingGate <- struct{}{}:
		defer func() { <-s.rankingGate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.generation != auth.generation {
		s.mu.Unlock()
		return nil, changedSettings()
	}
	if s.ranking.limit >= limit && s.now().Sub(s.ranking.at) < 30*time.Minute {
		symbols := s.ranking.symbols(limit)
		s.mu.Unlock()
		return symbols, nil
	}
	s.mu.Unlock()
	var data json.RawMessage
	if err := s.get(ctx, auth, "/getTop", url.Values{"top": {strconv.Itoa(limit)}}, &data); err != nil {
		return nil, err
	}
	coins, err := parseRankedCoins(data, limit)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != auth.generation {
		return nil, changedSettings()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.ranking = cachedRanking{coins: coins, limit: limit, at: s.now()}
	return s.ranking.symbols(limit), nil
}

// OpenAPI 1.0.5 documents the ranked endpoint and count but leaves the response
// shape unspecified. Only an ordered array of coin rows is accepted. If the
// provider supplies explicit ranks, those determine the order and cutoff.
func parseRankedCoins(data json.RawMessage, limit int) ([]rankedCoin, error) {
	rows := rankedRows(data, 0)
	if len(rows) == 0 || len(rows) > limit {
		return nil, errors.New("FreeCryptoAPI returned an empty or invalid market-cap ranking")
	}
	coins := make([]rankedCoin, 0, len(rows))
	symbols, ranks := map[string]bool{}, map[int]bool{}
	explicitRanks := 0
	for i, raw := range rows {
		var row struct {
			Symbol        string          `json:"symbol"`
			Rank          json.RawMessage `json:"rank"`
			MarketCapRank json.RawMessage `json:"market_cap_rank"`
		}
		if json.Unmarshal(raw, &row) != nil {
			return nil, errors.New("FreeCryptoAPI returned an invalid ranked coin")
		}
		symbol := normalizeBaseSymbol(row.Symbol)
		if !validSymbol(symbol) || symbols[symbol] {
			return nil, errors.New("FreeCryptoAPI returned an invalid or duplicate ranked symbol")
		}
		symbols[symbol] = true
		rank := i + 1
		suppliedRank := row.MarketCapRank
		if len(suppliedRank) == 0 {
			suppliedRank = row.Rank
		}
		if len(suppliedRank) > 0 {
			explicitRanks++
			var err error
			rank, err = parseMarketCapRank(suppliedRank)
			if err != nil || rank < 1 || rank > limit || ranks[rank] {
				return nil, errors.New("FreeCryptoAPI returned an invalid or duplicate market-cap rank")
			}
			ranks[rank] = true
		}
		coins = append(coins, rankedCoin{symbol: symbol, rank: rank})
	}
	if explicitRanks == 0 {
		return coins, nil
	}
	if explicitRanks != len(coins) {
		return nil, errors.New("FreeCryptoAPI returned an incomplete set of market-cap ranks")
	}
	sort.Slice(coins, func(i, j int) bool { return coins[i].rank < coins[j].rank })
	return coins, nil
}

func parseMarketCapRank(data json.RawMessage) (int, error) {
	var rank int
	if err := json.Unmarshal(data, &rank); err == nil {
		return rank, nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return 0, err
	}
	return strconv.Atoi(text)
}

func rankedRows(data json.RawMessage, depth int) []json.RawMessage {
	var rows []json.RawMessage
	if json.Unmarshal(data, &rows) == nil {
		return rows
	}
	if depth == 2 {
		return nil
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(data, &envelope) != nil {
		return nil
	}
	for _, key := range []string{"data", "symbols", "coins", "result", "top"} {
		if children, exists := envelope[key]; exists {
			if rows := rankedRows(children, depth+1); len(rows) > 0 {
				return rows
			}
		}
	}
	return nil
}
