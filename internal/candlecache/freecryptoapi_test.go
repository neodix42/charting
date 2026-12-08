package candlecache

import (
	"cryptodesk/internal/domain"
	"testing"
	"time"
)

func TestFreeCryptoAPICachePreservesNativeOpeningAndMissingVolume(t *testing.T) {
	key := domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1d"}
	open := time.Date(2026, 12, 7, 21, 0, 0, 0, time.UTC).Unix()
	bar := domain.Candle{Time: open, Open: 10, High: 12, Low: 9, Close: 11, VolumeUnavailable: true, Closed: true, Quality: "authoritative"}
	store := openTest(t, t.TempDir())
	if err := store.Upsert(key, []domain.Candle{bar}); err != nil {
		t.Fatal(err)
	}
	got := readTest(t, store, key, 0, 0, 10)
	if len(got) != 1 || got[0].Time != open || !got[0].VolumeUnavailable || !got[0].Closed {
		t.Fatalf("provider OHLC changed through storage: %+v", got)
	}
	wrong := bar
	wrong.Time = time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC).Unix()
	if err := store.Upsert(key, []domain.Candle{wrong}); err == nil {
		t.Fatal("native daily candle was silently shifted to UTC midnight")
	}
	key.Exchange = "binance"
	if err := store.Upsert(key, []domain.Candle{bar}); err == nil {
		t.Fatal("new provider calendar weakened public exchange validation")
	}
}
