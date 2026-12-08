package freecryptoapi

import (
	"context"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

// Reviewed official OpenAPI 1.0.5:
// https://www.freecryptoapi.com/documentation/fca117.yaml
// Intraday accepts only the latest N bars, not historical date pagination.
var intradayLimits = map[string]int{"1m": 21600, "5m": 4320, "15m": 1440, "1h": 8760, "4h": 2190}

var serverLocation = func() *time.Location {
	location, err := time.LoadLocation("Europe/Istanbul")
	if err != nil {
		panic("embedded Europe/Istanbul timezone is unavailable")
	}
	return location
}()

func validateKey(key domain.FeedKey) error {
	if key.Exchange != "freecryptoapi" || key.Market != "spot" || !validSymbol(key.Instrument) {
		return &exchange.Error{Kind: "unknownInstrument", Message: "Choose a FreeCryptoAPI base cryptocurrency (USD aggregate); exchange pairs and non-crypto markets are unsupported"}
	}
	if _, ok := intradayLimits[key.Timeframe]; !ok && key.Timeframe != "1d" && key.Timeframe != "1w" {
		return &exchange.Error{Kind: "unsupportedInterval", Message: "FreeCryptoAPI supports 1m, 5m, 15m, 1h, 4h, 1d and UTC weekly candles derived from hourly data"}
	}
	return nil
}

type rawCandle struct {
	TimeClose string       `json:"time_close"`
	Open      *json.Number `json:"open"`
	High      *json.Number `json:"high"`
	Low       *json.Number `json:"low"`
	Close     *json.Number `json:"close"`
}

type candleResponse struct {
	Status        *bool       `json:"status"`
	Symbol        string      `json:"symbol"`
	Timeframe     string      `json:"timeframe"`
	ResultsetSize *int        `json:"resultset_size"`
	Result        []rawCandle `json:"result"`
}

func parseClose(value string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, value, serverLocation); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, errors.New("FreeCryptoAPI returned an invalid candle closing timestamp")
}

func (s *Service) nextRevision(asOf time.Time) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revision = max(s.revision+1, asOf.UnixMilli())
	return s.revision
}

func parseCandles(response candleResponse, symbol, timeframe string, asOf time.Time, revision int64) ([]domain.Candle, error) {
	if response.Status == nil || !*response.Status || !strings.EqualFold(response.Symbol, symbol) || timeframe != "1d" && response.Timeframe != timeframe || response.ResultsetSize != nil && *response.ResultsetSize != len(response.Result) {
		return nil, errors.New("FreeCryptoAPI returned inconsistent candle identity or result counts")
	}
	step := exchange.TimeframeSeconds(timeframe)
	bars := make([]domain.Candle, 0, len(response.Result))
	for _, raw := range response.Result {
		closedAt, err := parseClose(raw.TimeClose)
		if err != nil || closedAt.Nanosecond() != 0 {
			return nil, errors.New("FreeCryptoAPI returned an invalid candle closing timestamp")
		}
		end := closedAt.Add(time.Second)
		start := end.Add(-time.Duration(step) * time.Second)
		if timeframe == "1d" {
			// Native days follow the server's local calendar, including historic
			// Istanbul DST transitions. Never relabel them as UTC midnight bars.
			local := closedAt.In(serverLocation)
			start = time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, serverLocation)
			if !end.Equal(start.AddDate(0, 0, 1)) {
				return nil, errors.New("FreeCryptoAPI returned a daily close outside its documented server-day boundary")
			}
		} else {
			// Intraday naive timestamp timezone is not separately specified in
			// OpenAPI; use its documented server timezone and label that inference.
			// 4h aggregation anchor is unspecified, so preserve its actual hours.
			alignment := step
			if timeframe == "4h" {
				alignment = 3600
			}
			if end.Unix()%alignment != 0 {
				return nil, errors.New("FreeCryptoAPI returned a misaligned intraday close")
			}
		}
		bar := domain.Candle{Time: start.Unix(), VolumeUnavailable: true, Closed: !end.After(asOf), SourceRevision: revision, Quality: "authoritative"}
		if !bar.Closed {
			bar.Quality = "provisional"
		}
		if start.After(asOf) {
			return nil, errors.New("FreeCryptoAPI returned a candle beginning in the future")
		}
		for i, number := range []*json.Number{raw.Open, raw.High, raw.Low, raw.Close} {
			if number == nil {
				return nil, errors.New("FreeCryptoAPI returned a candle without every OHLC value")
			}
			number, err := number.Float64()
			if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
				return nil, errors.New("FreeCryptoAPI returned a nonfinite OHLC value")
			}
			*[]*float64{&bar.Open, &bar.High, &bar.Low, &bar.Close}[i] = number
		}
		if err := bar.Validate(); err != nil {
			return nil, errors.New("FreeCryptoAPI returned invalid OHLC values")
		}
		if len(bars) > 0 && bar.Time <= bars[len(bars)-1].Time {
			return nil, errors.New("FreeCryptoAPI candle timestamps must be unique and ascending")
		}
		if timeframe == "4h" && len(bars) > 0 && (bar.Time-bars[0].Time)%step != 0 {
			return nil, errors.New("FreeCryptoAPI returned inconsistent four-hour candle boundaries")
		}
		bars = append(bars, bar)
	}
	return bars, nil
}

func filterBars(bars []domain.Candle, from, to int64, limit int) []domain.Candle {
	out := make([]domain.Candle, 0, min(limit, len(bars)))
	for _, bar := range bars {
		if bar.Time >= from && bar.Time < to {
			out = append(out, bar)
		}
	}
	if len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}

func (s *Service) History(ctx context.Context, key domain.FeedKey, from, to int64, limit int) ([]domain.Candle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := validateKey(key); err != nil {
		return nil, err
	}
	if from < 0 || limit < 1 || limit > 1000 || to < 0 || to != 0 && from >= to {
		return nil, errors.New("FreeCryptoAPI history requires an increasing UTC range and a limit from 1 to 1000")
	}
	auth, err := s.credentials()
	if err != nil {
		return nil, err
	}
	asOf := s.now()
	if to == 0 || to > asOf.Unix()+1 {
		to = asOf.Unix() + 1
	}
	if from >= to {
		return []domain.Candle{}, nil
	}
	if key.Timeframe == "1d" {
		return s.dailyHistory(ctx, auth, key.Instrument, from, to, limit, asOf)
	}
	if key.Timeframe == "1w" {
		return s.weeklyHistory(ctx, auth, key.Instrument, from, to, limit, asOf)
	}
	return s.intradayHistory(ctx, auth, key.Instrument, key.Timeframe, from, to, limit, asOf)
}

func (s *Service) dailyHistory(ctx context.Context, auth credentials, symbol string, from, to int64, limit int, asOf time.Time) ([]domain.Candle, error) {
	localFrom, localTo := time.Unix(from, 0).In(serverLocation), time.Unix(to-1, 0).In(serverLocation)
	first := time.Date(localFrom.Year(), localFrom.Month(), localFrom.Day(), 0, 0, 0, 0, serverLocation)
	last := time.Date(localTo.Year(), localTo.Month(), localTo.Day(), 0, 0, 0, 0, serverLocation)
	// Adapter history returns the newest limit bars. Do not purchase years of
	// discarded daily data just because a caller used from=0.
	if minimum := last.AddDate(0, 0, -limit-1); first.Before(minimum) {
		first = minimum
	}
	all := []domain.Candle{}
	for cursor := first; !cursor.After(last); {
		end := cursor.AddDate(0, 0, 364)
		if end.After(last) {
			end = last
		}
		query := url.Values{"symbol": {symbol}, "start_date": {cursor.Format("2006-01-02")}, "end_date": {end.Format("2006-01-02")}}
		var response candleResponse
		if err := s.get(ctx, auth, "/getOHLC", query, &response); err != nil {
			return nil, err
		}
		bars, err := parseCandles(response, symbol, "1d", asOf, s.nextRevision(asOf))
		if err != nil {
			return nil, err
		}
		for _, bar := range bars {
			local := time.Unix(bar.Time, 0).In(serverLocation)
			if local.Before(cursor) || !local.Before(end.AddDate(0, 0, 1)) {
				return nil, errors.New("FreeCryptoAPI daily response escaped the requested date range")
			}
		}
		if len(all) > 0 && len(bars) > 0 && bars[0].Time <= all[len(all)-1].Time {
			return nil, errors.New("FreeCryptoAPI daily pages overlap or are out of order")
		}
		all = append(all, bars...)
		cursor = end.AddDate(0, 0, 1)
	}
	if !s.current(auth) {
		return nil, changedSettings()
	}
	return filterBars(all, from, to, limit), nil
}

func (s *Service) intradayHistory(ctx context.Context, auth credentials, symbol, timeframe string, from, to int64, limit int, asOf time.Time) ([]domain.Candle, error) {
	maximum := intradayLimits[timeframe]
	step := exchange.TimeframeSeconds(timeframe)
	count := int(min(int64(maximum), max(int64(1), (asOf.Unix()-from+step-1)/step+2)))
	select {
	case s.historyGate <- struct{}{}:
		defer func() { <-s.historyGate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if !s.current(auth) {
		return nil, changedSettings()
	}
	cacheKey := symbol + ":" + timeframe
	s.mu.Lock()
	cached, exists := s.history[cacheKey]
	s.mu.Unlock()
	if exists && cached.count >= count && asOf.Sub(cached.at) >= 0 && asOf.Sub(cached.at) < 30*time.Second {
		return filterBars(cached.bars, from, to, limit), nil
	}
	query := url.Values{"symbol": {symbol}, "timeframe": {timeframe}, "bars": {strconv.Itoa(count)}}
	var response candleResponse
	if err := s.get(ctx, auth, "/getOHLCIntraday", query, &response); err != nil {
		return nil, err
	}
	if len(response.Result) > count {
		return nil, errors.New("FreeCryptoAPI returned more intraday candles than requested")
	}
	bars, err := parseCandles(response, symbol, timeframe, asOf, s.nextRevision(asOf))
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.generation != auth.generation {
		return nil, changedSettings()
	}
	// Bound cached assets as well as each native window (maximum 21,600 bars).
	if len(s.history) >= 20 {
		oldestKey, oldest := "", asOf
		for key, history := range s.history {
			if !history.at.After(oldest) {
				oldestKey, oldest = key, history.at
			}
		}
		delete(s.history, oldestKey)
	}
	s.history[cacheKey] = cachedHistory{count: count, at: asOf, bars: bars}
	return filterBars(bars, from, to, limit), nil
}

func monday(timestamp int64) int64 {
	date := time.Unix(timestamp, 0).UTC()
	day := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	return day.AddDate(0, 0, -(int(day.Weekday())+6)%7).Unix()
}

func (s *Service) weeklyHistory(ctx context.Context, auth credentials, symbol string, from, to int64, limit int, asOf time.Time) ([]domain.Candle, error) {
	first := monday(from)
	if from == 0 {
		first = monday(asOf.Unix() - int64(min(limit, 53))*7*86400)
	}
	end := monday(to-1) + 7*86400
	end = min(end, asOf.Unix()+1)
	hours, err := s.intradayHistory(ctx, auth, symbol, "1h", first, end, intradayLimits["1h"], asOf)
	if err != nil {
		return nil, err
	}
	weeks, err := weeklyFromHours(hours, asOf)
	if err != nil {
		return nil, err
	}
	return filterBars(weeks, from, to, limit), nil
}

func weeklyFromHours(hours []domain.Candle, asOf time.Time) ([]domain.Candle, error) {
	groups := map[int64][]domain.Candle{}
	keys := []int64{}
	for _, bar := range hours {
		week := monday(bar.Time)
		if _, exists := groups[week]; !exists {
			keys = append(keys, week)
		}
		groups[week] = append(groups[week], bar)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	weeks := []domain.Candle{}
	for i, week := range keys {
		rows := groups[week]
		if i == 0 && rows[0].Time != week && week+7*86400 <= asOf.Unix() {
			// Latest-only retention commonly cuts the first week. Never invent
			// its absent opening hours; only complete subsequent weeks qualify.
			continue
		}
		complete := week+7*86400 <= asOf.Unix()
		if rows[0].Time != week || complete && len(rows) != 168 {
			return nil, errors.New("FreeCryptoAPI weekly candles require complete hourly coverage from Monday 00:00 UTC; retained hourly data is insufficient")
		}
		bar := domain.Candle{Time: week, Open: rows[0].Open, High: rows[0].High, Low: rows[0].Low, Close: rows[len(rows)-1].Close, VolumeUnavailable: true, Closed: complete, Quality: "provisional"}
		for index, row := range rows {
			if row.Time != week+int64(index)*3600 || complete && !row.Closed {
				return nil, errors.New("FreeCryptoAPI weekly candles cannot bridge missing or unfinished hourly bars")
			}
			bar.High, bar.Low = math.Max(bar.High, row.High), math.Min(bar.Low, row.Low)
			bar.SourceRevision = max(bar.SourceRevision, row.SourceRevision)
		}
		if complete {
			bar.Quality = "authoritative"
		}
		weeks = append(weeks, bar)
	}
	if len(hours) > 0 && len(weeks) == 0 {
		return nil, fmt.Errorf("FreeCryptoAPI has no complete UTC week in the available hourly range")
	}
	return weeks, nil
}
