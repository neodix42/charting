package freecryptoapi

import (
	"context"
	"cryptodesk/internal/domain"
	"cryptodesk/internal/exchange"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClientUsesBearerOnlyAndConnectionTestBypassesCachedCatalog(t *testing.T) {
	var calls atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		expected := "Bearer fixture-api-key"
		if calls.Load() >= 2 {
			expected = "Bearer different-fixture-key"
		}
		if r.Header.Get("Authorization") != expected || strings.Contains(r.URL.String(), "fixture-api-key") || r.URL.Path != "/getCryptoList" {
			t.Error("credential escaped the header or wrong endpoint used", r.URL.Path)
		}
		calls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": true, "symbols": []string{"BTC", "ETH"}})
	})
	first, err := s.Instruments(context.Background())
	if err != nil || len(first) != 2 {
		t.Fatal(first, err)
	}
	first[0].ProviderMetadata["description"] = "caller mutation"
	second, err := s.Instruments(context.Background())
	if err != nil || calls.Load() != 1 || second[0].ProviderMetadata["description"] == "caller mutation" {
		t.Fatal("catalog cache ownership", second, err)
	}
	info, err := s.Test(context.Background())
	if err != nil || !info.Configured || calls.Load() != 2 || !strings.Contains(info.Message, "2 assets") {
		t.Fatal("explicit Test reused a cached network result", info, calls.Load(), err)
	}
	if _, err = s.Configure("different-fixture-key"); err != nil {
		t.Fatal(err)
	}
	// A new credential cannot reuse an old credential's catalog.
	if items, err := s.Instruments(context.Background()); err == nil && len(items) == 0 {
		t.Fatal("catalog was empty")
	}
	if calls.Load() != 3 {
		t.Fatal("catalog cache survived credential generation change", calls.Load())
	}
}

func TestClientErrorsAreBoundedTypedAndNeverEchoCredentials(t *testing.T) {
	for _, fixture := range []struct {
		status int
		body   string
		kind   string
		calls  int64
	}{
		{401, `{"error":"fixture-api-key rejected"}`, "restricted", 1},
		{403, `fixture-api-key`, "restricted", 1},
		{500, `fixture-api-key internal detail`, "unavailable", 3},
		{200, `{"status":false,"error":"No access. This endpoint requires yearly payment. fixture-api-key"}`, "restricted", 1},
		{200, `{"status":false,"error":"API token fixture-api-key invalid"}`, "restricted", 1},
		{200, `{"status":false,"error":"credit quota fixture-api-key"}`, "rateLimited", 1},
		{200, `invalid JSON fixture-api-key`, "offline", 1},
	} {
		t.Run(fmt.Sprintf("%d-%s", fixture.status, fixture.kind), func(t *testing.T) {
			var calls atomic.Int64
			s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(fixture.status)
				_, _ = w.Write([]byte(fixture.body))
			})
			_, err := s.Instruments(context.Background())
			if err == nil || strings.Contains(err.Error(), "fixture-api-key") || exchange.ErrorKind(err) != fixture.kind || calls.Load() != fixture.calls {
				t.Fatal("unsafe or incorrect provider failure", calls.Load(), err)
			}
		})
	}
}

func TestClientRateLimitHonorsRetryAfterWithoutRepeatingRequests(t *testing.T) {
	var calls atomic.Int64
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Retry-After", "37")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte("fixture-api-key"))
	})
	for attempt := 0; attempt < 2; attempt++ {
		_, err := s.Instruments(context.Background())
		if exchange.ErrorKind(err) != "rateLimited" || exchange.RetryAt(err) != s.now().Add(37*time.Second).Unix() || strings.Contains(err.Error(), "fixture-api-key") {
			t.Fatal("provider backoff lost", err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("rate-limited endpoint was retried before Retry-After", calls.Load())
	}
}

func TestClientNeverFollowsCredentialedRedirects(t *testing.T) {
	var forwarded atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	t.Cleanup(target.Close)
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) })
	if _, err := s.Instruments(context.Background()); err == nil || strings.Contains(err.Error(), "fixture-api-key") {
		t.Fatal("redirect accepted", err)
	}
	if forwarded.Load() != 0 {
		t.Fatal("credentialed request followed a redirect")
	}
}

func TestClientCredentialChangeFencesInflightResults(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_ = json.NewEncoder(w).Encode(map[string]any{"status": true, "symbols": []string{"BTC"}})
	})
	done := make(chan error, 1)
	go func() { _, err := s.Instruments(context.Background()); done <- err }()
	<-started
	if _, err := s.Configure("new-fixture-key"); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "settings changed") {
		t.Fatal("retired credential response was published", err)
	}
}

func TestCancellationWhileWaitingForSharedCatalogDoesNotBlockUntilOwnerReturns(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	s := fixtureService(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_ = json.NewEncoder(w).Encode(map[string]any{"status": true, "symbols": []string{"BTC"}})
	})
	first := make(chan error, 1)
	go func() { _, err := s.Instruments(context.Background()); first <- err }()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	second := make(chan error, 1)
	go func() { _, err := s.Instruments(ctx); second <- err }()
	select {
	case err := <-second:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Error("cancelled waiter was blocked by another network request")
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

func TestCancellationWhileWaitingForProviderSlotAndMissingSettings(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.History(context.Background(), domain.FeedKey{Exchange: "freecryptoapi", Market: "spot", Instrument: "BTC", Timeframe: "1d"}, 1, 100, 10); exchange.ErrorKind(err) != "unavailable" || !strings.Contains(err.Error(), "Settings") {
		t.Fatal("missing key silently used data", err)
	}
	if _, err := s.Configure("fixture-api-key"); err != nil {
		t.Fatal(err)
	}
	s.gate <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	auth, _ := s.credentials()
	if err := s.get(ctx, auth, "/getCryptoList", nil, new(json.RawMessage)); err != context.Canceled {
		t.Fatal("cancelled HTTP slot waiter did not stop", err)
	}
	<-s.gate
}
