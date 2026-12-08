package domain

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestFreeCryptoAPISpotWorkspaceAndDrawingsRoundTrip(t *testing.T) {
	w := NewWorkspace()
	chart := &w.Tabs[0].Charts[0]
	chart.Exchange, chart.Market, chart.Instrument = "freecryptoapi", "spot", "BTC"
	chart.Drawings = []Drawing{{ID: "99999999-0000-4000-8000-000000000001", Type: "horizontal", Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Points: []DrawingPoint{{Time: 1796684400, Price: 95000}}}}
	if err := Validate(w); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(w)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := DecodeWorkspace(encoded)
	if err != nil || !reflect.DeepEqual(w, restored) {
		t.Fatal("FreeCryptoAPI workspace changed on restart", err)
	}
	for _, market := range []string{"perpetual", "forex", "metal", "cfd"} {
		chart.Market = market
		if Validate(w) == nil {
			t.Fatal("non-spot FreeCryptoAPI market accepted", market)
		}
	}
	chart.Market = "spot"
	for _, instrument := range []string{"BTC@binance", "BTC/USD", "https://example.com", "btc", "БTC", "₿TC"} {
		if (FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: instrument, Timeframe: "1h"}).Validate() == nil {
			t.Fatal("unsafe or qualified asset accepted", instrument)
		}
		chart.Instrument = instrument
		if Validate(w) == nil {
			t.Fatal("invalid persisted FreeCryptoAPI asset accepted", instrument)
		}
	}
}

func TestFreeCryptoAPICandleCalendarPreservesProviderDays(t *testing.T) {
	key := FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1d"}
	for _, date := range []struct {
		day   string
		hours int64
	}{{"2026-12-08", 24}, {"2015-03-29", 23}, {"2015-11-08", 25}} {
		open, err := time.ParseInLocation("2006-01-02", date.day, freeCryptoAPILocation)
		if err != nil {
			t.Fatal(err)
		}
		if !CandleTimeAligned(key, open.Unix()) || CandleBucketStart(key, open.Add(time.Hour).Unix()) != open.Unix() {
			t.Fatal("provider midnight was relabelled", date.day)
		}
		if CandleCloseTime(key, open.Unix())-open.Unix() != date.hours*3600 {
			t.Fatal("provider day duration changed", date.day)
		}
		if CandleTimeAligned(key, open.Add(time.Hour).Unix()) {
			t.Fatal("intraday price became a daily candle")
		}
	}
	key.Timeframe = "4h"
	if !CandleTimeAligned(key, 3600) || CandleTimeAligned(key, 3660) {
		t.Fatal("unknown provider four-hour anchor was fabricated")
	}
	key.Timeframe = "1w"
	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC).Unix()
	if !CandleTimeAligned(key, monday) || CandleTimeAligned(key, monday-3*3600) {
		t.Fatal("weekly UTC boundary changed")
	}
}
