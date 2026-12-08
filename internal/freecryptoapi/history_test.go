package freecryptoapi

import (
	"context"
	"cryptodesk/internal/domain"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixtureService(t *testing.T, handler http.HandlerFunc) *Service {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	s := New(t.TempDir())
	s.base, s.pace = server.URL, 0
	s.now = func() time.Time { return time.Date(2026, 12, 8, 12, 30, 0, 0, time.UTC) }
	if _, err := s.Configure("fixture-api-key"); err != nil {
		t.Fatal(err)
	}
	return s
}

func responseBody(symbol, timeframe string, rows []map[string]any) map[string]any {
	return map[string]any{"status": true, "symbol": symbol, "timeframe": timeframe, "resultset_size": len(rows), "result": rows}
}

func row(close string, value float64) map[string]any {
	return map[string]any{"time_close": close, "open": value, "high": value + 2, "low": value - 1, "close": value + 1}
}

func decoded(t *testing.T, body map[string]any) candleResponse {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var response candleResponse
	if err := json.Unmarshal(encoded, &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func TestDailyPagesUseInclusiveProviderDatesAndPreserveNativeDayAndMissingVolume(t *testing.T) {
	var calls atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/getOHLC" || r.Header.Get("Authorization") != "Bearer fixture-api-key" {
			t.Error("unexpected endpoint/authentication", r.URL.Path)
		}
		start, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("start_date"), serverLocation)
		if err != nil {
			t.Error(err)
		}
		end, err := time.ParseInLocation("2006-01-02", r.URL.Query().Get("end_date"), serverLocation)
		if err != nil || end.After(start.AddDate(0, 0, 364)) || r.URL.Query().Has("days") {
			t.Error("daily request escaped inclusive 365-day limit", err)
		}
		rows := []map[string]any{}
		for day := start; !day.After(end); day = day.AddDate(0, 0, 1) {
			rows = append(rows, row(day.AddDate(0, 0, 1).Add(-time.Second).Format("2006-01-02 15:04:05"), 100))
		}
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(responseBody("BTC", "", rows))
	})
	from := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	to := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	bars, err := s.History(context.Background(), domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1d"}, from, to, 1000)
	if err != nil || len(bars) != 731 || calls.Load() != 3 {
		t.Fatal("daily pagination", len(bars), calls.Load(), err)
	}
	if bars[0].Time != from+21*3600 || bars[len(bars)-1].Time != to-3*3600 {
		t.Fatal("daily bars were relabelled into UTC-midnight buckets", bars[0], bars[len(bars)-1])
	}
	for _, bar := range bars {
		if !bar.Closed || !bar.VolumeUnavailable || bar.Volume != 0 || bar.Quality != "authoritative" {
			t.Fatal("provider history invented volume or closure", bar)
		}
	}
}

func TestDailyHistoricDSTUsesCalendarMidnightAndActualNextDayClosure(t *testing.T) {
	start := time.Date(2015, 11, 8, 0, 0, 0, 0, serverLocation)
	end := start.AddDate(0, 0, 1)
	if end.Sub(start) != 25*time.Hour {
		t.Fatal("fixture does not exercise historic Istanbul DST")
	}
	response := decoded(t, responseBody("BTC", "", []map[string]any{row("2015-11-08 23:59:59", 100)}))
	bars, err := parseCandles(response, "BTC", "1d", end.Add(-time.Minute), 1)
	if err != nil || len(bars) != 1 || bars[0].Time != start.Unix() || bars[0].Closed {
		t.Fatal("historic 25-hour native day shifted or closed too early", bars, err)
	}
	bars, err = parseCandles(response, "BTC", "1d", end, 2)
	if err != nil || !bars[0].Closed {
		t.Fatal("native day did not close at its actual next local midnight", bars, err)
	}
}

func TestIntradayExactTimezoneClosureRangeAndCachedPages(t *testing.T) {
	var calls atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/getOHLCIntraday" || r.URL.Query().Get("timeframe") != "1h" || r.URL.Query().Has("from") || r.URL.Query().Has("start_date") {
			t.Error("invented historical intraday pagination", r.URL.String())
		}
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(responseBody("BTC", "1h", []map[string]any{row("2026-12-08 14:59:59", 100), row("2026-12-08T12:59:59Z", 110)}))
	})
	key := domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1h"}
	from := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC).Unix()
	bars, err := s.History(context.Background(), key, from, from+2*3600, 1000)
	if err != nil || len(bars) != 2 || bars[0].Time != from || bars[1].Time != from+3600 || !bars[0].Closed || bars[1].Closed {
		t.Fatal("intraday timezone/range/closure", bars, err)
	}
	bars[0].Open = 2
	second, err := s.History(context.Background(), key, from, from+2*3600, 1)
	if err != nil || len(second) != 1 || second[0].Time != from+3600 || calls.Load() != 1 {
		t.Fatal("cached page/limit", second, calls.Load(), err)
	}
	third, _ := s.History(context.Background(), key, from, from+2*3600, 1000)
	if third[0].Open != 100 {
		t.Fatal("caller mutated shared cached history")
	}
}

func TestIntradayMaximumWindowAndOldRangeDoesNotInventHistory(t *testing.T) {
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("bars") != "21600" {
			t.Error("intraday retention maximum not capped", r.URL.Query())
		}
		_ = json.NewEncoder(w).Encode(responseBody("BTC", "1m", []map[string]any{row("2026-12-08 15:29:59", 100)}))
	})
	bars, err := s.History(context.Background(), domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1m"}, 1, 100000, 1000)
	if err != nil || len(bars) != 0 {
		t.Fatal("latest-only intraday bars were moved into the requested past", bars, err)
	}
}

func TestFourHourPreservesReportedAnchorAndRejectsInconsistentPhase(t *testing.T) {
	asOf := time.Date(2026, 12, 8, 12, 30, 0, 0, time.UTC)
	response := decoded(t, responseBody("BTC", "4h", []map[string]any{
		row("2026-12-08T04:59:59Z", 100),
		row("2026-12-08T08:59:59Z", 110),
	}))
	bars, err := parseCandles(response, "BTC", "4h", asOf, 1)
	if err != nil || len(bars) != 2 || bars[0].Time != time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC).Unix() {
		t.Fatal("valid non-UTC-zero four-hour anchor was changed or rejected", bars, err)
	}
	response = decoded(t, responseBody("BTC", "4h", []map[string]any{
		row("2026-12-08T04:59:59Z", 100),
		row("2026-12-08T07:59:59Z", 110),
	}))
	if bars, err := parseCandles(response, "BTC", "4h", asOf, 1); err == nil {
		t.Fatal("three-hour spacing accepted as four-hour candles", bars)
	}
}

func TestCandleResponsesRejectWrongIdentityOrderingMissingAndNonfiniteData(t *testing.T) {
	valid := responseBody("BTC", "1h", []map[string]any{row("2026-12-08 14:59:59", 100)})
	for _, change := range []func(map[string]any){
		func(body map[string]any) { body["symbol"] = "ETH" },
		func(body map[string]any) { body["timeframe"] = "4h" },
		func(body map[string]any) { body["resultset_size"] = 2 },
		func(body map[string]any) { body["result"].([]map[string]any)[0]["open"] = nil },
		func(body map[string]any) { body["result"].([]map[string]any)[0]["open"] = "NaN" },
		func(body map[string]any) { body["result"].([]map[string]any)[0]["high"] = 1 },
		func(body map[string]any) { body["result"].([]map[string]any)[0]["time_close"] = "2026-12-09 14:59:59" },
		func(body map[string]any) { body["result"].([]map[string]any)[0]["time_close"] = "2026-12-08 14:58:59" },
		func(body map[string]any) {
			body["result"] = []map[string]any{row("2026-12-08 14:59:59", 100), row("2026-12-08 13:59:59", 100)}
			body["resultset_size"] = 2
		},
	} {
		copy := responseBody("BTC", "1h", []map[string]any{row("2026-12-08 14:59:59", 100)})
		change(copy)
		data, _ := json.Marshal(copy)
		var response candleResponse
		if json.Unmarshal(data, &response) == nil {
			if bars, err := parseCandles(response, "BTC", "1h", time.Date(2026, 12, 8, 12, 30, 0, 0, time.UTC), 1); err == nil {
				t.Fatal("malformed candles accepted", bars, string(data))
			}
		}
	}
	if bars, err := parseCandles(decoded(t, valid), "BTC", "1h", time.Date(2026, 12, 8, 12, 30, 0, 0, time.UTC), 1); err != nil || len(bars) != 1 {
		t.Fatal("valid response failed", bars, err)
	}
}

func hoursForWeek(start int64, count int) []domain.Candle {
	rows := make([]domain.Candle, count)
	for i := range rows {
		rows[i] = domain.Candle{Time: start + int64(i)*3600, Open: 100 + float64(i), High: 102 + float64(i), Low: 99 + float64(i), Close: 101 + float64(i), VolumeUnavailable: true, Closed: true, Quality: "authoritative", SourceRevision: int64(i + 1)}
	}
	return rows
}

func TestWeeklyRequiresGenuineHourlyMondayCoverageAndNeverUsesNativeDaily(t *testing.T) {
	start := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC).Unix()
	rows := hoursForWeek(start, 168)
	asOf := time.Unix(start+168*3600, 0)
	weeks, err := weeklyFromHours(rows, asOf)
	if err != nil || len(weeks) != 1 || weeks[0].Time != start || weeks[0].Open != 100 || weeks[0].High != 269 || weeks[0].Low != 99 || weeks[0].Close != 268 || !weeks[0].Closed || !weeks[0].VolumeUnavailable {
		t.Fatal("actual UTC weekly aggregation", weeks, err)
	}
	for _, incomplete := range [][]domain.Candle{rows[:167], append(append([]domain.Candle{}, rows[:85]...), rows[86:]...)} {
		if _, err := weeklyFromHours(incomplete, asOf); err == nil {
			t.Fatal("incomplete week silently invented")
		}
	}
	partialRetention := append(hoursForWeek(start+3600, 167), hoursForWeek(start+7*86400, 168)...)
	weeks, err = weeklyFromHours(partialRetention, asOf.AddDate(0, 0, 7))
	if err != nil || len(weeks) != 1 || weeks[0].Time != start+7*86400 {
		t.Fatal("retention-cut leading partial week was not safely skipped", weeks, err)
	}
	var requested atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/getOHLCIntraday" || r.URL.Query().Get("timeframe") != "1h" {
			t.Error("weekly source must be actual hourly OHLC", r.URL.Path)
		}
		count, _ := strconv.Atoi(r.URL.Query().Get("bars"))
		if count > 8760 {
			t.Error("weekly download escaped native hourly retention")
		}
		requested.Add(1)
		data := []map[string]any{}
		for _, hour := range rows {
			data = append(data, row(time.Unix(hour.Time+3599, 0).UTC().Format(time.RFC3339), hour.Open))
		}
		_ = json.NewEncoder(w).Encode(responseBody("BTC", "1h", data))
	})
	bars, err := s.History(context.Background(), domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1w"}, start, start+7*86400, 1000)
	if err != nil || len(bars) != 1 || requested.Load() != 1 {
		t.Fatal("weekly provider route", bars, err)
	}
}

func TestCatalogRuntimeShapesCryptoFilteringAndUnknownSchemaErrors(t *testing.T) {
	for _, data := range []string{
		`{"status":true,"symbols":[{"symbol":"btc","name":"Bitcoin"},{"symbol":"BTC"},{"symbol":"ETH","name":"Ether"},{"symbol":"USD","type":"fiat"},{"symbol":"AAPL","type":"stock"},{"symbol":"BTCUSDT@binance"}]}`,
		`{"status":true,"result":{"BTC":{"name":"Bitcoin"},"ETH":{"name":"Ether"},"USD":{"name":"US Dollar","type":"fiat"},"AAPL":{"name":"Apple","is_crypto":false}}}`,
		`["BTC","ETH","BTCUSDT@binance"]`,
	} {
		items, err := parseCatalog([]byte(data))
		if err != nil || len(items) != 2 || items[0].NativeID != "BTC" || items[1].NativeID != "ETH" || items[0].QuoteAsset != "USD" || items[0].ProviderMetadata["tradable"] != "false" {
			t.Fatal("catalog parsing", items, err)
		}
	}
	for _, data := range []string{`{"unexpected":true}`, `{"symbols":["BTC@binance","BTC/USD"]}`, `{"symbols":[{"symbol":"USD","is_crypto":false}]}`} {
		if _, err := parseCatalog([]byte(data)); err == nil {
			t.Fatal("unsupported/qualified/noncrypto catalog accepted", data)
		}
	}
}

func TestStreamCancellationStopsPollingAndDoesNotInventQuotes(t *testing.T) {
	var calls atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(responseBody("BTC", "", []map[string]any{row("2026-12-07 23:59:59", 100)}))
	})
	s.poll = time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := s.Stream(ctx, domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1d"}, func(bars []domain.Candle, health domain.Health) {
		if len(bars) != 1 || health.Quote != nil || health.LastTradeAt != 0 || !strings.Contains(health.Reason, "REST OHLC") {
			t.Error("polled source invented a live trade/quote", bars, health)
		}
		cancel()
	})
	if err != context.Canceled || calls.Load() != 1 {
		t.Fatal("polling was not stopped by its owner", calls.Load(), err)
	}
}

func TestStreamWeeklyBudgetDoesNotRepurchaseHundredsOfHoursEveryMinute(t *testing.T) {
	start := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC).Unix()
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		rows := []map[string]any{}
		for _, bar := range hoursForWeek(start, 36) {
			rows = append(rows, row(time.Unix(bar.Time+3599, 0).UTC().Format(time.RFC3339), bar.Open))
		}
		_ = json.NewEncoder(w).Encode(responseBody("BTC", "1h", rows))
	})
	ctx, cancel := context.WithCancel(context.Background())
	err := s.Stream(ctx, domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1w"}, func(_ []domain.Candle, health domain.Health) {
		if !strings.Contains(health.Reason, "polled hourly") {
			t.Error("weekly rate not explicit", fmt.Sprint(health))
		}
		cancel()
	})
	if err != context.Canceled {
		t.Fatal(err)
	}
}
