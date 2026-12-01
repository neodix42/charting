package candlestorage

import (
	"bytes"
	"context"
	"cryptodesk/internal/candlecache"
	"cryptodesk/internal/domain"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestAutomaticRetentionRestoresLatestWithoutArchiveOrPreferenceChanges(t *testing.T) {
	profile := t.TempDir()
	archive := New(profile, nil)
	directory := filepath.Join(t.TempDir(), "optional-archive")
	if _, err := archive.Configure(false, directory); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(profile, "candle-storage.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := NewRetention(profile, nil, false)
	key := managerKey()
	bars := []domain.Candle{managerBar(0), managerBar(1)}
	bars[0].Closed, bars[0].Quality = true, "authoritative"
	m.Put(key, bars)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m = NewRetention(profile, nil, true)
	defer m.Close()
	<-m.Ready()
	got, err := m.Range(key, 0, 0, 100)
	if err != nil || !reflect.DeepEqual(got, bars) {
		t.Fatal("latest accepted candles lost on restart", got, err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("automatic retention changed optional preferences", err)
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatal("disabled archive was written", err)
	}
	if _, err := m.Configure(false, directory); err == nil {
		t.Fatal("private retention accepted archive reconfiguration")
	}
}

func TestRetentionWaitsForActualValidationAndHonorsCancellation(t *testing.T) {
	profile := t.TempDir()
	entered, release := make(chan struct{}), make(chan struct{})
	m := newWithPreferences(profile, nil, true, func(ctx context.Context, directory string) (*candlecache.Store, error) {
		close(entered)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return candlecache.OpenContext(ctx, directory)
		}
	}, preferences{Enabled: true, Directory: filepath.Join(profile, "chart-history")}, "", true)
	defer m.Close()
	<-entered
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { done <- m.WaitReady(ctx) }()
	select {
	case err := <-done:
		t.Fatal("unvalidated history became an empty cache", err)
	case <-time.After(20 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("validation wait ignored cancellation")
	}
	close(release)
	if err := m.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
}
