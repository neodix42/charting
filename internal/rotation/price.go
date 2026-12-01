package rotation

import "cryptodesk/internal/domain"

// ValidatePriceCandle checks timestamp and OHLC integrity for a price-only
// strategy. Volume is irrelevant to momentum, conversion prices and modeled
// exits. Validate a copy so provider observations and shared chart caches retain
// their original volume fields and their stricter validation contract.
func ValidatePriceCandle(bar domain.Candle) error {
	bar.Volume = 0
	return bar.Validate()
}
