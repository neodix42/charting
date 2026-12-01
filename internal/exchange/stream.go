package exchange

import (
	"context"
	"cryptodesk/internal/domain"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"
)

// ParseNative decodes documented cumulative kline envelopes, including Binance's
// combined wrapper. Synthetic documentation-shaped fixtures test this exact parser.
func ParseNative(provider string, data []byte, k domain.FeedKey) ([]domain.Candle, error) {
	var out []domain.Candle
	switch provider {
	case "binance":
		var e struct {
			Data      json.RawMessage `json:"data"`
			Event     string          `json:"e"`
			EventTime int64           `json:"E"`
			Symbol    string          `json:"s"`
			K         struct {
				Start            int64           `json:"t"`
				End              int64           `json:"T"`
				LastTrade        json.RawMessage `json:"L"`
				TakerVolume      json.RawMessage `json:"V"`
				Interval         string          `json:"i"`
				Open             string          `json:"o"`
				High             string          `json:"h"`
				Low              string          `json:"l"`
				Close            string          `json:"c"`
				Volume           string          `json:"v"`
				QuoteVolume      string          `json:"q"`
				TakerQuoteVolume json.RawMessage `json:"Q"`
				Closed           bool            `json:"x"`
			} `json:"k"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return nil, err
		}
		if len(e.Data) > 0 {
			return ParseNative(provider, e.Data, k)
		}
		if e.Event != "kline" {
			return nil, nil
		}
		if e.Symbol != k.Instrument || e.K.Interval != k.Timeframe {
			return nil, fmt.Errorf("kline selection mismatch")
		}
		if e.K.Start%1000 != 0 {
			return nil, fmt.Errorf("invalid millisecond kline start")
		}
		volume := e.K.Volume
		if marketCategory(k) == "inverse" {
			volume = e.K.QuoteVolume // COIN-M q is base-asset volume; v is contracts.
		}
		c, err := ParseCandle(e.K.Start/1000, e.K.Open, e.K.High, e.K.Low, e.K.Close, volume, e.K.Closed, "live", e.EventTime)
		if err != nil {
			return nil, err
		}
		v, err := c.Candle()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	case "bybit":
		var e struct {
			Topic     string `json:"topic"`
			Timestamp int64  `json:"ts"`
			Data      []struct {
				Start                                    int64  `json:"start"`
				Interval                                 string `json:"interval"`
				Open, High, Low, Close, Volume, Turnover string
				Confirm                                  bool  `json:"confirm"`
				Timestamp                                int64 `json:"timestamp"`
			} `json:"data"`
		}
		if err := json.Unmarshal(data, &e); err != nil {
			return nil, err
		}
		if e.Topic != "kline."+bybitIntervals[k.Timeframe]+"."+k.Instrument {
			return nil, fmt.Errorf("kline selection mismatch")
		}
		for _, v := range e.Data {
			if v.Interval != bybitIntervals[k.Timeframe] || v.Start%1000 != 0 {
				return nil, fmt.Errorf("kline interval or timestamp mismatch")
			}
			revision := e.Timestamp
			if revision == 0 {
				revision = v.Timestamp
			}
			volume := v.Volume
			if marketCategory(k) == "inverse" {
				volume = v.Turnover // Inverse volume is quote coin; turnover is base coin.
			}
			c, err := ParseCandle(v.Start/1000, v.Open, v.High, v.Low, v.Close, volume, v.Confirm, "live", revision)
			if err != nil {
				return nil, err
			}
			rendered, err := c.Candle()
			if err != nil {
				return nil, err
			}
			out = append(out, rendered)
		}
	case "hyperliquid":
		return parseHyperliquidCandle(data, k, time.Now())
	default:
		return nil, fmt.Errorf("provider does not expose arbitrary native intervals")
	}
	return Normalize(out, TimeframeSeconds(k.Timeframe))
}
func ParseTrades(data []byte, product string) ([]Trade, error) {
	var e struct {
		Channel string `json:"channel"`
		Events  []struct {
			Type   string `json:"type"`
			Trades []struct {
				ID                string `json:"trade_id"`
				Product           string `json:"product_id"`
				Price, Size, Time string
			} `json:"trades"`
		} `json:"events"`
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, err
	}
	if e.Channel != "market_trades" {
		return nil, nil
	}
	var out []Trade
	for _, event := range e.Events {
		for _, v := range event.Trades {
			if v.Product != product {
				continue
			}
			if len(v.Price) > 100 || len(v.Size) > 100 {
				return nil, fmt.Errorf("trade decimal field too long")
			}
			p, err := decimal.NewFromString(v.Price)
			if err != nil {
				return nil, err
			}
			size, err := decimal.NewFromString(v.Size)
			if err != nil {
				return nil, err
			}
			if p.Exponent() < -100 || p.Exponent() > 100 || size.Exponent() < -100 || size.Exponent() > 100 {
				return nil, fmt.Errorf("trade decimal exponent outside supported range")
			}
			t, err := time.Parse(time.RFC3339Nano, v.Time)
			if err != nil {
				return nil, err
			}
			out = append(out, Trade{ID: v.ID, Time: t, Price: p, Size: size})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return tradeBefore(out[i], out[j]) })
	return out, nil
}

func (a *publicAdapter) Stream(ctx context.Context, k domain.FeedKey, emit func([]domain.Candle, domain.Health)) error {
	return a.stream(ctx, k, nil, emit)
}

// StreamWithSnapshot reuses accepted restored candles for initial coverage.
// The socket listener is still installed before REST starts; cached prices
// neither establish live health nor manufacture missing/finished candles.
func (a *publicAdapter) StreamWithSnapshot(ctx context.Context, k domain.FeedKey, snapshot []domain.Candle, emit func([]domain.Candle, domain.Health)) error {
	return a.stream(ctx, k, snapshot, emit)
}

func (a *publicAdapter) stream(ctx context.Context, k domain.FeedKey, snapshot []domain.Candle, emit func([]domain.Candle, domain.Health)) error {
	if err := a.validate(k); err != nil {
		return err
	}
	topic := k.Instrument
	if a.provider == "binance" {
		topic = lower(k.Instrument) + "@kline_" + k.Timeframe
	} else if a.provider == "bybit" {
		topic = "kline." + bybitIntervals[k.Timeframe] + "." + k.Instrument
	} else if a.provider == "hyperliquid" {
		interval := k.Timeframe
		if interval == "1w" {
			interval = "1d" // Native Hyperliquid weeks begin on Thursday, not Monday UTC.
		}
		topic = hyperliquidCandleTopic(k.Instrument, interval)
	}
	messages, unsubscribe := a.socketFor(k).subscribe(topic)
	defer unsubscribe()
	var quoteMessages <-chan wireEvent
	var quoteHub *socketHub
	if a.provider == "hyperliquid" {
		var unsubscribeQuotes func()
		quoteHub = a.socketFor(k)
		quoteMessages, unsubscribeQuotes = quoteHub.subscribe(hyperliquidBookTopic(k.Instrument))
		defer unsubscribeQuotes()
	} else if topic := publicQuoteTopic(a.provider, k.Instrument); topic != "" {
		var unsubscribeQuotes func()
		quoteHub = a.quoteSocketFor(k)
		quoteMessages, unsubscribeQuotes = quoteHub.subscribe(topic)
		defer unsubscribeQuotes()
	}
	duration := TimeframeSeconds(k.Timeframe)
	localRevision := time.Now().UnixMilli()
	var quoteEpoch uint64
	send := func(bars []domain.Candle, h domain.Health) {
		if h.Quote != nil && quoteHub != nil && !quoteHub.currentQuoteEpoch(quoteEpoch) {
			h.Quote = nil
		}
		if a.provider == "coinbase" {
			localRevision = max(localRevision+1, time.Now().UnixMilli())
			for i := range bars {
				bars[i].SourceRevision = localRevision
			}
		}
		emit(bars, h)
	}
	native := NewNativeSeries(512)
	for _, c := range snapshot {
		if validBootstrapCandle(c, duration) {
			c.SourceRevision = 0 // Previous transport/process revisions are incomparable.
			native.Apply(c)
		}
	}
	trades := NewTradeAggregator(duration, time.Now().Unix())
	health := domain.Health{State: "connecting", Reason: "Opening public " + k.Market + " stream"}
	send(nil, health)
	type historyResult struct {
		bars    []domain.Candle
		err     error
		started int64
		initial bool
		clipped bool
	}
	history := make(chan historyResult, 1)
	fetching := false
	initial := true
	repairFrom := int64(0)
	lastFetch := time.Time{}
	fetch := func() {
		if fetching {
			return
		}
		fetching = true
		lastFetch = time.Now()
		start := lastFetch.UnixMilli()
		first := initial
		initial = false
		from := repairFrom
		if first {
			from = initialRepairFrom(lastFetch.Unix(), duration, snapshot)
		}
		if from == 0 {
			from = BucketStart(lastFetch.Unix(), duration) - 3*duration
		}
		go func() {
			bars, clipped, err := a.reconcileHistory(ctx, k, from, time.Now().Unix()+1)
			select {
			case history <- historyResult{bars: bars, err: err, started: start, initial: first, clipped: clipped}:
			case <-ctx.Done():
			}
		}()
	}
	timer := time.NewTicker(30 * time.Second)
	defer timer.Stop()
	var buffered []domain.Candle
	ready := false
	connected := false
	lastHealthEmit := time.Time{}
	var lastWeeklyDay domain.Candle
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			if connected {
				fetch()
			}
		case message := <-quoteMessages:
			if message.err != nil || message.state == "disconnected" || message.state == "offline" || message.state == "connecting" || message.state == "reconciling" {
				health.Quote = nil
				send(nil, health)
				continue
			}
			if !quoteHub.currentQuoteEpoch(message.quoteEpoch) {
				continue
			}
			if message.state == "quote" {
				if message.quote == nil {
					health.Quote = nil
					if message.reason != "" {
						health.Reason = message.reason
					}
				} else if health.Quote == nil || message.quote.Time >= health.Quote.Time {
					health.Quote = message.quote
					quoteEpoch = message.quoteEpoch
				}
				health.LastMessageAt = time.Now().Unix()
				send(nil, health)
				continue
			}
			if len(message.data) == 0 {
				continue
			}
			quote, err := parseHyperliquidBook(message.data, k.Instrument)
			if err != nil {
				health.Quote = nil
				health.Reason = "Invalid Hyperliquid order book; waiting for the next snapshot"
				send(nil, health)
				continue
			}
			if health.Quote == nil || quote.Time >= health.Quote.Time {
				health.Quote = quote
				quoteEpoch = message.quoteEpoch
				health.LastMessageAt = time.Now().Unix()
				send(nil, health)
			}
		case result := <-history:
			fetching = false
			if result.err != nil {
				health.State = ErrorKind(result.err)
				health.Reason = result.err.Error()
				send(nil, health)
				if health.State == "restricted" || health.State == "unknownInstrument" {
					return result.err
				}
				continue
			}
			bars := make([]domain.Candle, 0, len(result.bars)+len(buffered))
			for _, c := range result.bars {
				if a.provider == "coinbase" {
					c.SourceRevision = result.started
					c = trades.Reconcile(c)
				} else {
					// REST has no exchange event watermark. Never let an old buffered open-bar
					// snapshot overwrite it. Later received native snapshots replace cumulatively.
					c.SourceRevision = result.started
					if a.provider == "hyperliquid" && k.Timeframe == "1w" && !c.Closed && lastWeeklyDay.SourceRevision >= result.started && BucketStart(lastWeeklyDay.Time, duration) == c.Time {
						c = mergeHyperliquidWeek(c, lastWeeklyDay)
						c.SourceRevision = lastWeeklyDay.SourceRevision
					}
					if old, ok := native.values[c.Time]; ok && old.SourceRevision >= result.started {
						if a.provider != "hyperliquid" || k.Timeframe != "1w" {
							continue
						}
						// Daily live updates preserve the previous weekly volume. Refresh
						// that total even when another price arrived during the request.
						if !c.Closed {
							c = mergeHyperliquidWeek(c, old)
						}
						c.SourceRevision = old.SourceRevision
					}
					native.Apply(c)
				}
				bars = append(bars, c)
			}
			if a.provider != "coinbase" {
				for _, c := range buffered {
					if c.SourceRevision >= result.started && native.Apply(c) {
						bars = append(bars, c)
					}
				}
			}
			buffered = nil
			ready = true
			repairFrom = 0
			health.State = "live"
			health.Reason = "Public " + k.Market + " data; current bucket may be provisional"
			if a.provider == "coinbase" {
				health.Reason = "Live trades; partial bucket volume is the last REST snapshot or observed-only"
			}
			if a.provider == "hyperliquid" && k.Timeframe == "1w" {
				health.Reason = "Monday UTC weeks from daily candles; live prices with provisional volume until REST reconciliation"
			}
			if result.clipped {
				health.Reason = "Recent outage repaired; older data outside 10,000-bar repair window must be loaded with chart history"
				if a.provider == "hyperliquid" {
					health.Reason = "Recent outage repaired; Hyperliquid serves only the latest 5,000 candles per interval"
				}
			}
			if !connected {
				health.State = "offline"
				health.Reason = "Public history repaired; waiting for stream reconnection"
			}
			normalized, err := Normalize(bars, duration)
			if err != nil {
				return err
			}
			send(normalized, health)
		case message := <-messages:
			now := time.Now()
			if message.err != nil {
				health.Quote = nil
				health.State = ErrorKind(message.err)
				health.Reason = message.err.Error()
				send(nil, health)
				return message.err
			}
			if message.state != "" {
				if message.state == "heartbeat" {
					health.LastMessageAt = now.Unix()
					if now.Sub(lastHealthEmit) > 5*time.Second {
						send(nil, health)
						lastHealthEmit = now
					}
					continue
				}
				if message.state == "subscribed" {
					connected = true
					health.State = "reconciling"
					health.Reason = "Subscribed; loading overlapping public history"
					fetch()
				} else {
					health.State = message.state
					if message.state == "connecting" || message.state == "offline" || message.state == "disconnected" {
						connected = false
						health.Quote = nil
					}
					if message.state == "disconnected" {
						health.State = "reconciling"
					}
					health.Reason = message.reason
				}
				if message.state == "reconciling" || message.state == "offline" || message.state == "disconnected" {
					trades.Discontinuity(now.Unix())
					if repairFrom == 0 {
						repairFrom = BucketStart(now.Unix(), duration) - 2*duration
					}
					if message.state == "reconciling" && now.Sub(lastFetch) > 2*time.Second {
						fetch()
					}
				}
				send(nil, health)
				continue
			}
			health.LastMessageAt = now.Unix()
			var updates []domain.Candle
			if a.provider == "coinbase" {
				events, err := ParseTrades(message.data, k.Instrument)
				if err != nil {
					health.State = "reconciling"
					health.Reason = err.Error()
					trades.Discontinuity(now.Unix())
					send(nil, health)
					fetch()
					continue
				}
				for _, event := range events {
					if event.Time.Unix() > health.LastTradeAt {
						health.LastTradeAt = event.Time.Unix()
					}
					c, changed, err := trades.Apply(event)
					if err != nil {
						health.State = "reconciling"
						health.Reason = err.Error()
						send(nil, health)
						fetch()
						continue
					}
					if changed {
						updates = append(updates, c)
					}
				}
			} else {
				streamKey := k
				if a.provider == "hyperliquid" && k.Timeframe == "1w" {
					streamKey.Timeframe = "1d"
				}
				candles, err := ParseNative(a.provider, message.data, streamKey)
				if err != nil {
					health.State = "reconciling"
					health.Reason = "Invalid stream candle; requesting overlap"
					send(nil, health)
					fetch()
					continue
				}
				for _, c := range candles {
					if a.provider == "hyperliquid" {
						// Hyperliquid candles have no event timestamp or sequence. The
						// ordered socket's receive revision is local, never a provider watermark.
						localRevision = max(localRevision+1, now.UnixMilli())
						c.SourceRevision = localRevision
					}
					if a.provider == "hyperliquid" && k.Timeframe == "1w" {
						if lastWeeklyDay.Time > c.Time {
							continue
						}
						if c.Volume > 0 && (c.Time != lastWeeklyDay.Time || c.Volume != lastWeeklyDay.Volume) {
							health.LastTradeAt = now.Unix()
						}
						lastWeeklyDay = c
						baseline, ok := native.values[BucketStart(c.Time, duration)]
						if !ready || !ok {
							if now.Sub(lastFetch) > 2*time.Second {
								fetch()
							}
							continue // History establishes the week's real open and cumulative volume.
						}
						c = mergeHyperliquidWeek(baseline, c)
						c.SourceRevision = lastWeeklyDay.SourceRevision
					}
					previous, known := native.values[c.Time]
					if c.Volume > 0 && (!known || previous.Volume != c.Volume) {
						health.LastTradeAt = now.Unix()
					}
					if !ready {
						if len(buffered) >= 512 {
							buffered = nil
							health.State = "reconciling"
							health.Reason = "Initial candle buffer overflow; repairing overlap"
							send(nil, health)
							continue
						}
						buffered = append(buffered, c)
					} else if native.Apply(c) {
						updates = append(updates, c)
					}
				}
			}
			if len(updates) > 0 {
				if ready && health.State != "reconciling" {
					health.State = "live"
				}
				updates, err := Normalize(updates, duration)
				if err != nil {
					return err
				}
				send(updates, health)
			}
		}
	}
}

func validBootstrapCandle(c domain.Candle, duration int64) bool {
	return duration > 0 && c.Validate() == nil && BucketStart(c.Time, duration) == c.Time && c.Closed &&
		(c.Quality == "authoritative" || c.Quality == "live") && !c.Synthetic && !c.Approximate
}

// initialRepairFrom retains the normal 500-bucket visible-history target, but
// skips its already accepted contiguous prefix. Gaps, provisional observations
// and old/sparse viewports do not prove coverage. The last closed/current pair
// remains an overlap to reconcile the live handover without refetching 500 bars.
func initialRepairFrom(now, duration int64, snapshot []domain.Candle) int64 {
	current := BucketStart(now, duration)
	first := max(int64(0), current-499*duration)
	covered := make(map[int64]bool, len(snapshot))
	for _, c := range snapshot {
		if validBootstrapCandle(c, duration) {
			covered[c.Time] = true
		}
	}
	for at := first; at < current; at += duration {
		if !covered[at] {
			return at
		}
	}
	return max(first, current-duration)
}
func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
