package freecryptoapi

import (
	"context"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
	"net/http"
	"path/filepath"
	"sync"
	"time"
)

const providerBase = "https://api.freecryptoapi.com/v1"

type cachedHistory struct {
	count int
	at    time.Time
	bars  []domain.Candle
}

type Service struct {
	mu          sync.Mutex
	catalogGate chan struct{}
	rankingGate chan struct{}
	historyGate chan struct{}
	path, base  string
	client      *http.Client
	now         func() time.Time
	pace, poll  time.Duration
	gate        chan struct{}
	nextRequest time.Time
	blocked     time.Time
	key         string
	generation  uint64
	revision    int64
	catalog     []domain.Instrument
	catalogAt   time.Time
	ranking     cachedRanking
	history     map[string]cachedHistory
}

func New(profile string) *Service {
	return &Service{path: filepath.Join(profile, "freecryptoapi.json"), base: providerBase,
		client: &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		now:    time.Now, pace: 250 * time.Millisecond, poll: time.Minute, gate: make(chan struct{}, 1), catalogGate: make(chan struct{}, 1), rankingGate: make(chan struct{}, 1), historyGate: make(chan struct{}, 1), history: map[string]cachedHistory{}}
}

func (s *Service) replaceKeyLocked(key string) {
	if key == s.key {
		return
	}
	s.key, s.generation = key, s.generation+1
	s.catalog, s.catalogAt = nil, time.Time{}
	s.ranking = cachedRanking{}
	s.history = map[string]cachedHistory{}
	s.blocked, s.nextRequest = time.Time{}, time.Time{}
}

type credentials struct {
	key        string
	generation uint64
}

func (s *Service) credentials() (credentials, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings, err := s.readSettingsLocked()
	if err != nil {
		return credentials{}, err
	}
	s.replaceKeyLocked(settings.APIKey)
	if s.key == "" {
		return credentials{}, &exchange.Error{Kind: "unavailable", Message: "Configure the FreeCryptoAPI API key in Settings before requesting data"}
	}
	return credentials{key: s.key, generation: s.generation}, nil
}

func (s *Service) current(auth credentials) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation == auth.generation && s.key == auth.key
}

func changedSettings() error {
	return &exchange.Error{Kind: "unavailable", Message: "FreeCryptoAPI settings changed while data was loading; retry the request"}
}

func (s *Service) Test(ctx context.Context) (SettingsInfo, error) {
	items, err := s.instruments(ctx, true)
	if err != nil {
		info, _ := s.Settings()
		return info, err
	}
	return SettingsInfo{Configured: true, Message: "FreeCryptoAPI connection verified; cryptocurrency catalog is available (" + countText(len(items)) + " assets)"}, nil
}

// Stream polls real OHLC snapshots. It never substitutes live prices for OHLC,
// invents a websocket feed, or supplies executable bid/ask quotes.
func (s *Service) Stream(ctx context.Context, key domain.FeedKey, emit func([]domain.Candle, domain.Health)) error {
	if err := validateKey(key); err != nil {
		return err
	}
	poll := s.poll
	reason := "FreeCryptoAPI REST OHLC snapshots, polled once per minute; no live trade or bid/ask stream"
	if key.Timeframe == "1w" {
		// Each requested H1 bar consumes a credit. Rebuilding a weekly window
		// every minute would spend millions of credits without new closed H1s.
		poll = max(poll, time.Hour)
		reason = "FreeCryptoAPI UTC weekly candles from actual H1 history, polled hourly; no live trade or bid/ask stream"
	}
	timer := time.NewTicker(poll)
	defer timer.Stop()
	for {
		now := s.now()
		step := exchange.TimeframeSeconds(key.Timeframe)
		bars, err := s.History(ctx, key, now.Unix()-step*2, now.Unix()+1, 3)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			emit(nil, domain.Health{State: "unavailable", Reason: err.Error(), LastMessageAt: now.UnixMilli()})
			return err
		}
		emit(bars, domain.Health{State: "live", Reason: reason, LastMessageAt: now.UnixMilli()})
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
	}
}

var _ exchange.Adapter = (*Service)(nil)
