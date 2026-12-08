package market

import (
	"context"
	"strings"
	"testing"
	"time"

	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
)

func TestFreeCryptoAPICachedDailyPageUsesNativeDaysAcrossDST(t *testing.T) {
	location, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		t.Fatal(err)
	}
	key := domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1d"}
	start := time.Date(2015, 3, 28, 0, 0, 0, 0, location)
	bars := []domain.Candle{}
	for day := 0; day < 3; day++ {
		bars = append(bars, domain.Candle{Time: start.AddDate(0, 0, day).Unix(), Closed: true, Quality: "authoritative"})
	}
	if !completeCachedPage(key, start.Unix(), start.AddDate(0, 0, 3).Unix(), 100, bars) {
		t.Fatal("genuine provider-local daily page did not establish coverage")
	}
	if !completeCachedPage(key, start.Unix(), start.AddDate(0, 0, 3).Unix(), 2, bars[1:]) {
		t.Fatal("latest bounded daily window changed")
	}
	if completeCachedPage(key, start.Unix(), start.AddDate(0, 0, 3).Unix(), 100, bars[1:]) {
		t.Fatal("missing prior day became complete coverage")
	}
	key.Exchange = "binance"
	if completeCachedPage(key, start.Unix(), start.AddDate(0, 0, 3).Unix(), 100, bars) {
		t.Fatal("provider-local boundaries leaked into UTC exchange coverage")
	}
}

func TestFreeCryptoAPIKeyChangeRejectsOldHistoryResponse(t *testing.T) {
	adapter := &fakeAdapter{historyStarted: make(chan struct{}), historyContinue: make(chan struct{})}
	service := New(Options{Factory: func(string) (exchange.Adapter, error) { return adapter, nil }})
	t.Cleanup(service.Close)
	key := domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1m"}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := service.History(ctx, "free-old-key", key, 1699999900, 1700000100, 10); done <- err }()
	select {
	case <-adapter.historyStarted:
	case <-ctx.Done():
		t.Fatal("provider history semaphore was not initialized")
	}
	service.RestartPublicProvider("freecryptoapi")
	close(adapter.historyContinue)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "settings changed") {
		t.Fatal("late credentials response was accepted", err)
	}
}
