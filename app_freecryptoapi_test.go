package main

import (
	"context"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/freecryptoapi"
	"cryptodesk/internal/screener"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFreeCryptoAPISettingsFacadeNeverReturnsAPIKey(t *testing.T) {
	profile := t.TempDir()
	a := &App{freecryptoapi: freecryptoapi.New(profile)}
	info, err := a.GetFreeCryptoAPISettings()
	if err != nil || info.Configured {
		t.Fatal(info, err)
	}
	const key = "offline-test-private-freecryptoapi-key"
	info, err = a.ConfigureFreeCryptoAPI(key)
	if err != nil || !info.Configured {
		t.Fatal(info, err)
	}
	encoded, _ := json.Marshal(info)
	if strings.Contains(string(encoded), key) || strings.Contains(strings.ToLower(string(encoded)), "apikey") {
		t.Fatal("credentials crossed the settings read boundary")
	}
	mode, err := os.Stat(filepath.Join(profile, "freecryptoapi.json"))
	if err != nil || mode.Mode().Perm() != 0600 {
		t.Fatal("API key file is not private", err)
	}
	reopened := &App{freecryptoapi: freecryptoapi.New(profile)}
	if info, err = reopened.GetFreeCryptoAPISettings(); err != nil || !info.Configured {
		t.Fatal("key did not restore", info, err)
	}
	if info, err = reopened.ConfigureFreeCryptoAPI(""); err != nil || info.Configured {
		t.Fatal("explicit key removal failed", info, err)
	}
}

type freeCryptoRetainedAdapter struct{ rows []domain.Candle }

func (f freeCryptoRetainedAdapter) Instruments(context.Context) ([]domain.Instrument, error) {
	return []domain.Instrument{{NativeID: "BTC", Market: "spot", BaseAsset: "BTC", QuoteAsset: "USD", Availability: "available"}}, nil
}
func (f freeCryptoRetainedAdapter) History(_ context.Context, _ domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
	var out []domain.Candle
	for _, row := range f.rows {
		if row.Time >= from && row.Time < to {
			out = append(out, row)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}
func (freeCryptoRetainedAdapter) Stream(context.Context, domain.FeedKey, func([]domain.Candle, domain.Health)) error {
	return errors.New("offline retained-history test never subscribes")
}

type freeCryptoRankedAdapter struct {
	freeCryptoRetainedAdapter
	requested []int
}

func (*freeCryptoRankedAdapter) Instruments(context.Context) ([]domain.Instrument, error) {
	return []domain.Instrument{
		{NativeID: "BTC", Market: "spot", BaseAsset: "BTC", QuoteAsset: "USD", Availability: "available"},
		{NativeID: "BTC-OTHER", Market: "spot", BaseAsset: "BTC-OTHER", QuoteAsset: "USD", Availability: "available"},
	}, nil
}

func (a *freeCryptoRankedAdapter) MarketCapRankedSymbols(_ context.Context, limit int) ([]string, error) {
	a.requested = append(a.requested, limit)
	return []string{"BTC-OTHER", "BTC"}, nil
}

func TestFreeCryptoAPIMarketRanksUseCatalogAliasesInProviderOrder(t *testing.T) {
	adapter := &freeCryptoRankedAdapter{}
	manager := screener.NewWithProviders(t.TempDir(), nil, adapter)
	t.Cleanup(manager.Close)
	a := &App{screener: manager}
	catalog, err := a.GetScreenerCatalogForSource("freecryptoapi")
	if err != nil || len(catalog.Groups) != 1 || len(catalog.Groups[0].Instruments) != 2 || len(adapter.requested) != 0 {
		t.Fatal("loading the full catalog must not fetch ranks", catalog, err, adapter.requested)
	}
	ids := map[string]string{}
	for _, item := range catalog.Groups[0].Instruments {
		ids[item.NativeID] = item.ID
	}
	if _, err := a.GetFreeCryptoAPIMarketRanks(21); err == nil || len(adapter.requested) != 0 {
		t.Fatal("invalid preset was sent to the provider", err, adapter.requested)
	}
	got, err := a.GetFreeCryptoAPIMarketRanks(50)
	if err != nil || !slices.Equal(got, []string{ids["BTC-OTHER"], ids["BTC"]}) || !slices.Equal(adapter.requested, []int{50}) {
		t.Fatal("ranking did not preserve provider IDs and order", got, err, adapter.requested)
	}
}

func TestChartCacheReadsFreeCryptoAPIRetainedHistoryWithInclusiveAndLatestBounds(t *testing.T) {
	start := time.Now().UTC().Truncate(24 * time.Hour).Add(-48 * time.Hour)
	first := start.Unix()
	second := first + 3600
	adapter := freeCryptoRetainedAdapter{rows: []domain.Candle{
		{Time: first, Open: 1, High: 2, Low: 1, Close: 2, Closed: true, Quality: "authoritative", VolumeUnavailable: true},
		{Time: second, Open: 2, High: 3, Low: 2, Close: 3, Closed: true, Quality: "authoritative", VolumeUnavailable: true},
	}}
	manager := screener.NewWithProviders(t.TempDir(), nil, adapter)
	t.Cleanup(manager.Close)
	catalog, err := manager.CatalogForSource(context.Background(), "freecryptoapi")
	if err != nil {
		t.Fatal(err)
	}
	_, err = manager.Start(screener.Request{DataSource: "freecryptoapi", Symbols: []string{catalog.Groups[0].Instruments[0].ID}, Timeframe: "h1", From: start.Format("2006-01-02"), To: start.Add(24 * time.Hour).Format("2006-01-02")})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		info := manager.Info()
		if !info.Active {
			if len(info.Jobs) != 1 || info.Jobs[0].Status != "completed" {
				t.Fatal("download did not publish retained history", info)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("offline retained-history download timed out")
		}
		time.Sleep(time.Millisecond)
	}
	cache := chartCandleCache{screener: manager}
	key := domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1h"}
	for _, tt := range []struct {
		from, to int64
		want     int
	}{{0, 0, 2}, {0, first, 1}, {0, first - 1, 0}, {first + 1, second, 1}, {0, 1<<63 - 1, 2}} {
		rows, err := cache.Range(key, tt.from, tt.to, 100)
		if err != nil || len(rows) != tt.want {
			t.Fatalf("range [%d,%d]: got %v, %v", tt.from, tt.to, rows, err)
		}
		for _, row := range rows {
			if !row.Closed || !row.VolumeUnavailable {
				t.Fatal("retained source capabilities changed", row)
			}
		}
	}
}

func TestFreeCryptoAPIReferenceFeedCannotEnableTrading(t *testing.T) {
	a := &App{}
	status, err := a.GetTradingStatus(domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1h"})
	if err != nil || status.Enabled || status.CanBuy || status.CanSell || status.ProtectiveOrdersSupported {
		t.Fatal("reference data enabled an executable trading route", status, err)
	}
}
