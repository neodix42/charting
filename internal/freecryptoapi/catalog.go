package freecryptoapi

import (
	"context"
	"cryptodesk/internal/domain"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

var baseSymbol = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,79}$`)

func normalizeBaseSymbol(symbol string) string { return strings.ToUpper(strings.TrimSpace(symbol)) }

func validSymbol(symbol string) bool { return baseSymbol.MatchString(symbol) }

func cloneInstruments(items []domain.Instrument) []domain.Instrument {
	copy := make([]domain.Instrument, len(items))
	for i, item := range items {
		copy[i] = item
		copy[i].SupportedIntervals = append([]string{}, item.SupportedIntervals...)
		copy[i].ProviderMetadata = make(map[string]string, len(item.ProviderMetadata))
		for key, value := range item.ProviderMetadata {
			copy[i].ProviderMetadata[key] = value
		}
	}
	return copy
}

func (s *Service) Instruments(ctx context.Context) ([]domain.Instrument, error) {
	return s.instruments(ctx, false)
}

func (s *Service) instruments(ctx context.Context, force bool) ([]domain.Instrument, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case s.catalogGate <- struct{}{}:
		defer func() { <-s.catalogGate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	auth, err := s.credentials()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if !force && len(s.catalog) > 0 && s.now().Sub(s.catalogAt) < 30*time.Minute {
		items := cloneInstruments(s.catalog)
		s.mu.Unlock()
		return items, nil
	}
	s.mu.Unlock()
	var data json.RawMessage
	if err := s.get(ctx, auth, "/getCryptoList", nil, &data); err != nil {
		return nil, err
	}
	items, err := parseCatalog(data)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != auth.generation {
		return nil, changedSettings()
	}
	s.catalog, s.catalogAt = cloneInstruments(items), s.now()
	return items, nil
}

// The official getCryptoList endpoint deliberately has no response schema in
// OpenAPI 1.0.5. Accept explicit base-symbol records/lists under its common
// named envelopes; unknown output fails visibly rather than inventing assets.
// Exchange-qualified pairs are excluded: OHLC endpoints require base symbols.
func parseCatalog(data []byte) ([]domain.Instrument, error) {
	var root any
	if json.Unmarshal(data, &root) != nil {
		return nil, errors.New("FreeCryptoAPI returned an invalid cryptocurrency catalog")
	}
	found := map[string]string{}
	add := func(symbol, name string) {
		symbol = normalizeBaseSymbol(symbol)
		if !validSymbol(symbol) {
			return
		}
		name = strings.TrimSpace(name)
		if len(name) > 256 || strings.ContainsFunc(name, unicode.IsControl) {
			name = ""
		}
		if old, exists := found[symbol]; !exists || old == "" {
			found[symbol] = name
		}
	}
	var visit func(any, bool, int)
	visit = func(value any, symbolMap bool, depth int) {
		if depth > 5 || len(found) > 20000 {
			return
		}
		switch value := value.(type) {
		case string:
			add(value, "")
		case []any:
			for _, row := range value {
				visit(row, true, depth+1)
			}
		case map[string]any:
			for _, key := range []string{"type", "asset_type", "assetType", "category"} {
				kind, _ := value[key].(string)
				switch strings.ToLower(kind) {
				case "fiat", "forex", "metal", "stock", "equity", "cfd", "pair", "perpetual", "derivative":
					return
				}
			}
			if fiat, _ := value["is_fiat"].(bool); fiat {
				return
			}
			if crypto, exists := value["is_crypto"].(bool); exists && !crypto {
				return
			}
			for _, key := range []string{"symbol", "code", "ticker"} {
				if symbol, ok := value[key].(string); ok {
					name, _ := value["name"].(string)
					add(symbol, name)
					return
				}
			}
			named := false
			for _, key := range []string{"symbols", "result", "data", "coins", "currencies", "cryptocurrencies", "cryptos", "list"} {
				if child, exists := value[key]; exists {
					named = true
					visit(child, true, depth+1)
				}
			}
			if !named && symbolMap {
				for symbol, child := range value {
					if record, ok := child.(map[string]any); ok {
						_, hasSymbol := record["symbol"]
						_, hasCode := record["code"]
						_, hasTicker := record["ticker"]
						if hasSymbol || hasCode || hasTicker {
							visit(record, true, depth+1)
						} else if name, ok := record["name"].(string); ok {
							copy := make(map[string]any, len(record)+1)
							for key, value := range record {
								copy[key] = value
							}
							copy["symbol"], copy["name"] = symbol, name
							visit(copy, false, depth+1)
						}
					}
				}
			}
		}
	}
	visit(root, true, 0)
	if len(found) == 0 || len(found) > 20000 {
		return nil, errors.New("FreeCryptoAPI returned no supported base-cryptocurrency catalog; exchange pairs and non-crypto assets cannot be used for OHLC downloads")
	}
	items := make([]domain.Instrument, 0, len(found))
	for symbol, name := range found {
		if name == "" {
			name = symbol
		}
		items = append(items, domain.Instrument{NativeID: symbol, Market: "spot", BaseAsset: symbol, QuoteAsset: "USD", Availability: "available", SupportedIntervals: append([]string{}, domain.Intervals...), ProviderMetadata: map[string]string{
			"assetType": "crypto", "displaySymbol": symbol + "/USD", "description": name,
			"candleTimezone": "Europe/Istanbul", "timestampInterpretation": "Provider server time; naive intraday timestamps use the documented daily server timezone",
			"volumeUnit": "unavailable", "tradable": "false", "dataMode": "REST OHLC snapshots",
			"historyLimit": "Intraday: 15 days at 1m/5m/15m; one year at 1h/4h. Daily: 365 days per request. Weekly: complete UTC weeks from hourly history.",
		}})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].NativeID < items[j].NativeID })
	return items, nil
}
