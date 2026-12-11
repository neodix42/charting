package freecryptoapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMarketCapRankedSymbolsCachesRequestedRanks(t *testing.T) {
	var calls atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/getCryptoList" {
			fmt.Fprint(w, `{"status":true,"symbols":["BTC"]}`)
			return
		}
		call := calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/getTop" || r.URL.RawQuery != "top=4" || r.Header.Get("Authorization") != "Bearer fixture-api-key" {
			t.Errorf("unexpected ranking request %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, `{"status":true,"result":[{"symbol":" sol ","rank":4},{"symbol":"btc","rank":"2"},{"symbol":"ETH","rank":1}]}`)
		if call > 2 {
			t.Errorf("unexpected ranking request count %d", call)
		}
	})
	ctx := context.Background()
	now := s.now()
	s.now = func() time.Time { return now }
	if _, err := s.Instruments(ctx); err != nil || calls.Load() != 0 {
		t.Fatalf("ordinary catalog fetched ranking, calls = %d, error = %v", calls.Load(), err)
	}
	if _, err := s.MarketCapRankedSymbols(ctx, 201); err == nil || calls.Load() != 0 {
		t.Fatalf("invalid limit reached provider, calls = %d, error = %v", calls.Load(), err)
	}
	first, err := s.MarketCapRankedSymbols(ctx, 4)
	if err != nil || !slices.Equal(first, []string{"ETH", "BTC", "SOL"}) {
		t.Fatalf("first ranking = %v, %v", first, err)
	}
	first[0] = "caller mutation"
	for _, limit := range []int{3, 4} {
		ranked, err := s.MarketCapRankedSymbols(ctx, limit)
		want := []string{"ETH", "BTC"}
		if limit == 4 {
			want = append(want, "SOL")
		}
		if err != nil || !slices.Equal(ranked, want) || calls.Load() != 1 {
			t.Fatalf("cached top %d = %v, calls = %d, error = %v", limit, ranked, calls.Load(), err)
		}
	}
	now = now.Add(30 * time.Minute)
	if _, err := s.MarketCapRankedSymbols(ctx, 4); err != nil || calls.Load() != 2 {
		t.Fatalf("expired ranking was reused, calls = %d, error = %v", calls.Load(), err)
	}
}

func TestMarketCapRankedSymbolsSharesConcurrentRequests(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{}, 1)
	defer close(release)
	var calls atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		fmt.Fprint(w, `{"status":true,"data":{"coins":[{"symbol":"SOL"},{"symbol":"BTC"}]}}`)
	})
	read := func(ctx context.Context) chan error {
		result := make(chan error, 1)
		go func() {
			got, err := s.MarketCapRankedSymbols(ctx, 2)
			if err == nil && !slices.Equal(got, []string{"SOL", "BTC"}) {
				err = fmt.Errorf("ranking = %v", got)
			}
			result <- err
		}()
		return result
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	first := read(ctx)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("first ranking did not start")
	}
	second := read(ctx)
	waiting, stopWaiting := context.WithTimeout(ctx, 20*time.Millisecond)
	defer stopWaiting()
	select {
	case err := <-read(waiting):
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("waiting ranking error = %v", err)
		}
	case <-ctx.Done():
		t.Fatal("waiting ranking did not honor its own deadline")
	}
	release <- struct{}{}
	for _, result := range []chan error{first, second} {
		if err := <-result; err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("duplicate ranking charged another request, calls = %d", calls.Load())
	}
}

func TestMarketCapRankedSymbolsFencesCredentialChanges(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{}, 1)
	defer close(release)
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		symbol := "ETH"
		if r.Header.Get("Authorization") == "Bearer fixture-api-key" {
			close(started)
			<-release
			symbol = "BTC"
		}
		fmt.Fprintf(w, `{"result":[{"symbol":%s}]}`, strconv.Quote(symbol))
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	first := make(chan error, 1)
	go func() { _, err := s.MarketCapRankedSymbols(ctx, 1); first <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("credentialed ranking did not start")
	}
	if _, err := s.Configure("new-fixture-key"); err != nil {
		t.Fatal(err)
	}
	release <- struct{}{}
	if err := <-first; err == nil || !strings.Contains(err.Error(), "settings changed") {
		t.Fatalf("retired credential ranking returned %v", err)
	}
	if got, err := s.MarketCapRankedSymbols(ctx, 1); err != nil || !slices.Equal(got, []string{"ETH"}) {
		t.Fatalf("ranking for new credentials = %v, %v", got, err)
	}
	if _, err := s.Configure(""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarketCapRankedSymbols(ctx, 1); err == nil || !strings.Contains(err.Error(), "Settings") {
		t.Fatalf("removed credential retained ranking, error = %v", err)
	}
}

func TestMarketCapRankedSymbolsDoesNotChargeReplacementCredentialForQueuedRequest(t *testing.T) {
	var calls atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"result":[{"symbol":"BTC"}]}`)
	})
	original, err := s.credentials()
	if err != nil {
		t.Fatal(err)
	}
	s.rankingGate <- struct{}{}
	// Simulate a key change on disk so the queued lookup's initial credential
	// capture is observable before ending the earlier ranking operation.
	if err := os.WriteFile(s.path, []byte(`{"version":1,"apiKey":"queued-fixture-key"}`), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := s.MarketCapRankedSymbols(ctx, 1); result <- err }()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for !s.current(credentials{key: "queued-fixture-key", generation: original.generation + 1}) {
		select {
		case <-ctx.Done():
			t.Fatal("ranking did not capture credentials before waiting")
		case <-ticker.C:
		}
	}
	if _, err := s.Configure("replacement-fixture-key"); err != nil {
		t.Fatal(err)
	}
	<-s.rankingGate
	if err := <-result; err == nil || !strings.Contains(err.Error(), "settings changed") || calls.Load() != 0 {
		t.Fatalf("queued request reached the replacement credential, calls = %d, error = %v", calls.Load(), err)
	}
}

func TestParseRankedCoinsRejectsInvalidRankings(t *testing.T) {
	for _, body := range []string{
		`{"data":{"BTC":1,"ETH":2}}`,
		`{"result":[{"symbol":"BTC/USDT"}]}`,
		`{"result":[{"symbol":"ETHBTC@binance"}]}`,
		`{"result":[{"symbol":"BTC"},{"symbol":"btc"}]}`,
		`{"result":[{"symbol":"BTC","rank":1},{"symbol":"ETH","rank":1}]}`,
		`{"result":[{"symbol":"BTC","rank":1},{"symbol":"ETH"}]}`,
		`{"result":[{"symbol":"BTC","rank":3}]}`,
		`{"result":[{"symbol":"BTC"},{"symbol":"ETH"},{"symbol":"SOL"}]}`,
	} {
		if _, err := parseRankedCoins([]byte(body), 2); err == nil {
			t.Errorf("accepted untrustworthy ranking %s", body)
		}
	}
}
