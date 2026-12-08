package domain

import (
	"time"
	_ "time/tzdata" // Provider calendar validation must also work on Windows.
)

var freeCryptoAPILocation, _ = time.LoadLocation("Europe/Istanbul")

var candleSeconds = map[string]int64{"1m": 60, "5m": 300, "15m": 900, "1h": 3600, "4h": 14400, "1d": 86400, "1w": 604800}

// CandleTimeAligned validates provider timestamps without moving observations.
// FreeCryptoAPI documents local Istanbul daily closes; its intraday four-hour
// aggregation anchor is unspecified, so only an actual whole-hour start is known.
func CandleTimeAligned(key FeedKey, timestamp int64) bool {
	if key.Exchange == "freecryptoapi" {
		if key.Timeframe == "1d" {
			if freeCryptoAPILocation == nil {
				return false
			}
			local := time.Unix(timestamp, 0).In(freeCryptoAPILocation)
			return local.Hour() == 0 && local.Minute() == 0 && local.Second() == 0
		}
		if key.Timeframe == "4h" {
			return timestamp%3600 == 0
		}
	}
	step := candleSeconds[key.Timeframe]
	offset := int64(0)
	if key.Timeframe == "1w" {
		offset = 345600
	}
	return step > 0 && (timestamp-offset)%step == 0
}

// CandleCloseTime preserves local-day duration across historical DST changes.
func CandleCloseTime(key FeedKey, opening int64) int64 {
	if key.Exchange == "freecryptoapi" && key.Timeframe == "1d" && freeCryptoAPILocation != nil {
		return time.Unix(opening, 0).In(freeCryptoAPILocation).AddDate(0, 0, 1).Unix()
	}
	return opening + candleSeconds[key.Timeframe]
}

func CandleBucketStart(key FeedKey, timestamp int64) int64 {
	if key.Exchange == "freecryptoapi" && key.Timeframe == "1d" && freeCryptoAPILocation != nil {
		local := time.Unix(timestamp, 0).In(freeCryptoAPILocation)
		return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, freeCryptoAPILocation).Unix()
	}
	step := candleSeconds[key.Timeframe]
	if step <= 0 {
		return timestamp
	}
	offset := int64(0)
	if key.Timeframe == "1w" {
		offset = 345600
	}
	remainder := (timestamp - offset) % step
	if remainder < 0 {
		remainder += step
	}
	return timestamp - remainder
}
