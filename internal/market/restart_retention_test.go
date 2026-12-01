package market

import (
	"context"
	"reflect"
	"testing"
	"time"

	"cryptodesk/internal/candlecache"
	"cryptodesk/internal/domain"
)

// Exercise the actual SQLite file across independent service/store lifetimes.
// A developing candle is a saved observation, never proof that its bucket closed.
func TestRestartRestoresLatestDevelopingCandleWithoutInventingAClosingBar(t *testing.T) {
	directory := t.TempDir()
	store, err := candlecache.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	cache := &recordingDiskCache{store: store}
	adapter := &diskHistoryAdapter{}
	first := cacheTestBar(0)
	partial := cacheTestBar(1)
	partial.Closed, partial.Quality, partial.Close = false, "provisional", 101.5
	service := newDiskTestService(t, cache, adapter, partial.Time+30)
	_, err = service.Attach("before-restart", 1, key(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool { return started(&adapter.fakeAdapter, 1) })
	adapter.emit(first, partial)
	service.Close()
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}

	store, err = candlecache.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cache = &recordingDiskCache{store: store}
	adapter = &diskHistoryAdapter{}
	// The process restarts after a boundary. That cannot turn the last saved
	// partial observation into a finished candle without provider evidence.
	service = newDiskTestService(t, cache, adapter, partial.Time+180)
	restored, err := service.Attach("after-restart", 1, key(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	first.SourceRevision, partial.SourceRevision = 0, 0
	if restored.Health.State != "cached" || !reflect.DeepEqual(restored.Bars, []domain.Candle{first, partial}) {
		t.Fatalf("restart lost or changed latest downloaded observations: %+v", restored)
	}
	if len(cache.written(t)) != 0 || adapter.calls() != 0 {
		t.Fatal("restored prices were redownloaded or re-saved as new data")
	}
	service.Close()
}

type seededRestartAdapter struct {
	diskHistoryAdapter
	seeds chan []domain.Candle
}

func (a *seededRestartAdapter) StreamWithSnapshot(ctx context.Context, key domain.FeedKey, seed []domain.Candle, emit func([]domain.Candle, domain.Health)) error {
	a.seeds <- append([]domain.Candle(nil), seed...)
	if len(seed) > 0 {
		seed[0].Close = seed[0].Low
	} // Must not alias the service's feed.
	return a.fakeAdapter.Stream(ctx, key, emit)
}

func TestRestartPassesImmutableStoredWindowIntoSeedAwareStream(t *testing.T) {
	directory := t.TempDir()
	store, err := candlecache.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	bars := make([]domain.Candle, 500)
	for i := range bars {
		bars[i] = cacheTestBar(i)
	}
	bars[len(bars)-1].Closed = false
	bars[len(bars)-1].Quality = "provisional"
	if err = store.Upsert(key(), bars); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = candlecache.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	cache := &recordingDiskCache{store: store}
	adapter := &seededRestartAdapter{seeds: make(chan []domain.Candle, 1)}
	service := newDiskTestService(t, cache, adapter, bars[len(bars)-1].Time+30)
	restored, err := service.Attach("stored", 1, key(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case seed := <-adapter.seeds:
		if !reflect.DeepEqual(seed, restored.Bars) || len(seed) != 500 || seed[len(seed)-1].Closed {
			t.Fatal("stream seed lost genuine stored prices", seed)
		}
	case <-time.After(time.Second):
		t.Fatal("cached window was not passed into the seed-aware stream")
	}
	eventually(t, func() bool { return started(&adapter.fakeAdapter, 1) })
	snapshot, err := service.Snapshot(restored.LeaseID)
	if err != nil || !reflect.DeepEqual(snapshot.Bars, restored.Bars) {
		t.Fatal("provider seed mutated retained chart state", snapshot, err)
	}
	service.Close()
	if service.Diagnostics().Sockets != 0 {
		t.Fatal("seeded restart retained a stream", service.Diagnostics())
	}
}

func TestRestartClosedCandlesRejectReopeningSnapshotsButAcceptClosedCorrections(t *testing.T) {
	directory := t.TempDir()
	store, err := candlecache.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	closed := cacheTestBar(0)
	if err = store.Upsert(key(), []domain.Candle{closed}); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = candlecache.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	cache := &recordingDiskCache{store: store}
	adapter := &diskHistoryAdapter{}
	service := newDiskTestService(t, cache, adapter, closed.Time+600)
	initial, err := service.Attach("restored", 1, key(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed.SourceRevision = 0
	eventually(t, func() bool { return started(&adapter.fakeAdapter, 1) })
	stale := closed
	stale.Closed, stale.Quality, stale.Close, stale.SourceRevision = false, "authoritative", 100, 100
	adapter.emit(stale)
	snapshot, _ := service.Snapshot(initial.LeaseID)
	if !reflect.DeepEqual(snapshot.Bars, []domain.Candle{closed}) || len(cache.written(t)) != 0 {
		t.Fatalf("an authoritative open snapshot reopened saved closed history: %+v", snapshot)
	}
	next := cacheTestBar(1)
	adapter.historyBars = []domain.Candle{stale, next}
	// The extra missing bucket forces the provider read rather than an exact
	// complete disk-page hit, exercising REST merge after restoration as well.
	history, err := service.HistorySnapshot(context.Background(), "restore-REST", key(), closed.Time, next.Time+60, 2)
	if err != nil || len(history.Bars) != 2 || history.Bars[0] != closed {
		t.Fatalf("REST reopened saved closed history: %+v %v", history, err)
	}
	correction := closed
	correction.Close, correction.Volume, correction.SourceRevision = 100.25, 2.25, 0
	adapter.emit(correction)
	snapshot, _ = service.Snapshot(initial.LeaseID)
	if snapshot.Bars[0] != correction {
		t.Fatal("valid closed provider correction was frozen", snapshot)
	}
	service.Close()
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = candlecache.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	got, err := store.Range(key(), 0, 0, 100)
	if err != nil || !reflect.DeepEqual(got, []domain.Candle{correction, next}) {
		t.Fatalf("accepted correction was not durable: %+v %v", got, err)
	}
}
