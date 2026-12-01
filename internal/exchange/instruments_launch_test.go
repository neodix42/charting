package exchange

import (
	"context"
	"cryptodesk/internal/domain"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Public schema references reviewed 2026-12-01:
// https://developers.binance.com/docs/derivatives/usds-margined-futures/market-data/rest-api/Exchange-Information
// https://developers.binance.com/docs/derivatives/coin-margined-futures/market-data/rest-api/Exchange-Information
// https://bybit-exchange.github.io/docs/v5/market/instrument
func TestPerpetualCatalogLaunchDayMetadata(t *testing.T) {
	cases := []struct {
		name, binance, bybit, day string
	}{
		{"leap-day-last-millisecond", `1709251199999`, `"1709251199999"`, "2024-02-29"},
		{"next-UTC-midnight", `1709251200000`, `"1709251200000"`, "2024-03-01"},
		{"positive-epoch-millisecond", `1`, `"1"`, "1970-01-01"},
		{"last-four-digit-year", `253402300799999`, `"253402300799999"`, "9999-12-31"},
		{"missing", ``, ``, ""},
		{"null", `null`, `null`, ""},
		{"zero", `0`, `"0"`, ""},
		{"negative", `-1`, `"-1"`, ""},
		{"fractional", `1709251200000.5`, `"1709251200000.5"`, ""},
		{"exponent", `1.7092512e12`, `"1.7092512e12"`, ""},
		{"wrong-wire-type", `"1709251200000"`, `1709251200000`, ""},
		{"text", `"unknown"`, `"unknown"`, ""},
		{"boolean", `true`, `true`, ""},
		{"array", `[]`, `[]`, ""},
		{"object", `{}`, `{}`, ""},
		{"out-of-date-range", `253402300800000`, `"253402300800000"`, ""},
		{"integer-overflow", `9223372036854775808`, `"9223372036854775808"`, ""},
		{"empty-string", `""`, `""`, ""},
		{"whitespace-string", `" 1709251200000 "`, `" 1709251200000 "`, ""},
		{"signed-string", `"+1709251200000"`, `"+1709251200000"`, ""},
	}
	for _, provider := range []string{"binance", "bybit"} {
		for _, category := range []string{"spot", "linear", "inverse"} {
			t.Run(provider+"/"+category, func(t *testing.T) {
				rows := make([]map[string]any, 0, len(cases))
				for index, test := range cases {
					row := map[string]any{"symbol": fmt.Sprintf("ASSET%dUSDT", index)}
					field, value := "onboardDate", test.binance
					if provider == "binance" {
						row["baseAsset"], row["quoteAsset"], row["marginAsset"] = "ASSET", "USDT", "USDT"
						row["status"], row["contractType"], row["isSpotTradingAllowed"] = "TRADING", "PERPETUAL", true
						row["filters"] = []map[string]string{{"filterType": "PRICE_FILTER", "tickSize": "0.01"}}
					} else {
						field, value = "launchTime", test.bybit
						row["baseCoin"], row["quoteCoin"], row["settleCoin"] = "ASSET", "USDT", "USDT"
						row["status"], row["contractType"] = "Trading", "LinearPerpetual"
						if category == "inverse" {
							row["contractType"] = "InversePerpetual"
						}
						row["priceFilter"] = map[string]string{"tickSize": "0.01"}
					}
					if value != "" {
						row[field] = json.RawMessage(value)
					}
					rows = append(rows, row)
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if provider == "binance" {
						_ = json.NewEncoder(w).Encode(map[string]any{"symbols": rows})
					} else {
						_ = json.NewEncoder(w).Encode(map[string]any{"retCode": 0, "result": map[string]any{"list": rows}})
					}
				}))
				defer server.Close()
				generic, _ := New(provider)
				a := generic.(*publicAdapter)
				a.base, a.futuresBase, a.inverseBase = server.URL, server.URL, server.URL
				var items []domain.Instrument
				var err error
				if provider == "binance" {
					items, err = a.binanceInstruments(context.Background(), category)
				} else {
					items, err = a.bybitInstruments(context.Background(), category)
				}
				if err != nil || len(items) != len(cases) {
					t.Fatalf("optional launch metadata discarded valid instruments: count=%d error=%v", len(items), err)
				}
				for index, test := range cases {
					want := test.day
					if category == "spot" {
						want = ""
					}
					metadata := items[index].ProviderMetadata
					got, present := metadata["firstDailyCandleUTC"]
					if got != want || present != (want != "") {
						t.Errorf("%s: launch day = %q (present=%v), want %q", test.name, got, present, want)
					}
					if metadata["category"] != category || metadata["settleCoin"] != "USDT" || items[index].PriceIncrement != "0.01" {
						t.Errorf("launch parsing changed unrelated instrument metadata: %+v", items[index])
					}
				}
			})
		}
	}
}
