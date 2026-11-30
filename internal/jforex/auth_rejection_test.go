package jforex

import (
	"context"
	"cryptodesk/internal/exchange"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func protocolConnects(t *testing.T, trace string) int {
	t.Helper()
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "connect\n")
}

func TestAuthenticationRejectionStopsQueuedDownloadsUntilExplicitConnectionTest(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "operations")
	t.Setenv("CRYPTODESK_JFOREX_PROTOCOL_TRACE", trace)
	m, starts := testManager(t, "authentication-once")
	before, err := os.ReadFile(m.path)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the production download entry point with workers waiting at the
	// shared login gate. The fake bridge would accept a second login, so every
	// rejected result proves the first rejection stopped implicit retries.
	const workers = 12
	results := make(chan error, workers)
	var group sync.WaitGroup
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := m.DownloadHourlyHistory(context.Background(), forexKey(), 1704067200, 1704153600, 24, true)
			results <- err
		}()
	}
	group.Wait()
	close(results)
	for err := range results {
		var providerError *exchange.Error
		if !errors.As(err, &providerError) || providerError.Kind != "restricted" || !strings.Contains(err.Error(), "Rejected") {
			t.Fatalf("download lost typed authentication rejection: %v", err)
		}
		if strings.Contains(err.Error(), testUsername) || strings.Contains(err.Error(), testPassword) {
			t.Fatalf("authentication rejection leaked a secret: %v", err)
		}
	}
	if protocolConnects(t, trace) != 1 || starts.Load() != 1 {
		t.Fatal("queued downloads retried rejected credentials")
	}
	// Opening the security image alone must not permit background retries.
	if _, err := m.Challenge(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.begin(context.Background(), true, ""); err == nil || protocolConnects(t, trace) != 1 {
		t.Fatal("security-image lookup cleared the rejected-login fence")
	}
	if _, err := m.TestConnection(context.Background()); err != nil || !m.Info().Connected {
		t.Fatalf("explicit connection test did not recover: %v", err)
	}
	p, release, err := m.begin(context.Background(), true, "")
	if err != nil || p == nil {
		t.Fatalf("successful explicit test did not unblock later work: %v", err)
	}
	release()
	if protocolConnects(t, trace) != 2 || starts.Load() != 1 {
		t.Fatal("explicit recovery replaced the retained session or logged in again")
	}
	after, err := os.ReadFile(m.path)
	if err != nil || string(after) != string(before) {
		t.Fatal("authentication failure/recovery changed stored credentials")
	}
}

func TestAuthenticationRejectionSurvivesProcessExitAndClearsForChangedCredentials(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "operations")
	t.Setenv("CRYPTODESK_JFOREX_PROTOCOL_TRACE", trace)
	m, starts := testManager(t, "error")
	if _, _, err := m.begin(context.Background(), true, ""); err == nil {
		t.Fatal("fixture did not reject authentication")
	}
	m.mu.Lock()
	p := m.process
	m.mu.Unlock()
	p.finish(errors.New("Explicit fixture process exit"))
	<-p.exited
	if _, _, err := m.begin(context.Background(), true, ""); err == nil || starts.Load() != 1 || protocolConnects(t, trace) != 1 {
		t.Fatal("process exit allowed automatic resubmission of rejected credentials")
	}
	if _, err := m.Configure(Settings{Username: testUsername, Password: "new-private-password", Environment: "demo"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.begin(context.Background(), true, ""); err == nil || starts.Load() != 2 || protocolConnects(t, trace) != 2 {
		t.Fatal("changed credentials did not permit a fresh authentication attempt")
	}
}

func TestNonAuthenticationLoginFailuresRemainRetryable(t *testing.T) {
	for _, scenario := range []string{"offline-once", "restricted-once"} {
		t.Run(scenario, func(t *testing.T) {
			trace := filepath.Join(t.TempDir(), "operations")
			t.Setenv("CRYPTODESK_JFOREX_PROTOCOL_TRACE", trace)
			m, starts := testManager(t, scenario)
			if _, _, err := m.begin(context.Background(), true, ""); err == nil {
				t.Fatal("fixture did not fail the initial connection")
			}
			p, release, err := m.begin(context.Background(), true, "")
			if err != nil || p == nil {
				t.Fatalf("non-authentication failure incorrectly blocked retry: %v", err)
			}
			release()
			if protocolConnects(t, trace) != 2 || starts.Load() != 1 || !m.Info().Connected {
				t.Fatal("transient recovery did not reuse its connection")
			}
		})
	}
}
