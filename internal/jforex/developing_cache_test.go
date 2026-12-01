package jforex

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cryptodesk/internal/candlecache"
	"cryptodesk/internal/domain"
)

func developingCacheFixture(t *testing.T) (*Manager, *chartHistoryCache) {
	t.Helper()
	m, _ := testManager(t, "")
	m.mu.Lock()
	c, err := m.chartCacheLocked()
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// Tests drive the real flush body explicitly, independent of wall-clock
	// scheduler timing. Normal shutdown must drain even this delayed timer.
	c.mu.Lock()
	c.snapshotInterval = time.Hour
	c.mu.Unlock()
	return m, c
}
func flushDevelopingCache(c *chartHistoryCache) {
	c.mu.Lock()
	if c.snapshotTimer != nil {
		c.snapshotTimer.Stop()
		c.snapshotTimer = nil
	}
	c.mu.Unlock()
	c.flushSnapshots()
}
func developingBar(at int64) domain.Candle {
	bar := cacheBar(at)
	bar.Closed = false
	bar.Quality = "provisional"
	return bar
}

func TestDevelopingSnapshotCoalescesAndSurvivesNormalManagerRestart(t *testing.T) {
	m, c := developingCacheFixture(t)
	key := forexKey()
	closed := cacheBar(historyCacheStart)
	open := developingBar(historyCacheStart + 3600)
	if err := m.StoreCandles(key, []domain.Candle{closed, open}); err != nil {
		t.Fatal(err)
	}
	if err := m.RecordHistoryCoverage(key, historyCacheStart, historyCacheStart+3600); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	timer := c.snapshotTimer
	writes := c.writes
	c.mu.Unlock()
	for i := 1; i <= 100; i++ {
		open.Close = 1.5 + float64(i)/1000
		open.Volume = float64(i)
		open.SourceRevision = int64(100 + i)
		if err := m.StoreCandles(key, []domain.Candle{open}); err != nil {
			t.Fatal(err)
		}
	}
	c.mu.Lock()
	if timer == nil || timer != c.snapshotTimer || c.pendingCount != 1 || c.writes != writes {
		t.Fatal("quote snapshots were not coalesced behind a single flush", c.pendingCount, c.writes, writes)
	}
	c.mu.Unlock()
	bars, err := m.CachedCandles(key, 0, 0, 10)
	if err != nil || len(bars) != 2 || bars[1].Close != open.Close || bars[1].Volume != open.Volume || bars[1].Closed || bars[1].Quality != open.Quality {
		t.Fatal("latest buffered snapshot unavailable to restore", bars, err)
	}
	profile := filepath.Dir(m.path)
	m.Close()
	restored := newManager(profile, bridgeRuntime{}, nil)
	defer restored.Close()
	bars, err = restored.CachedCandles(key, 0, 0, 10)
	if err != nil || len(bars) != 2 || bars[1].Close != open.Close || bars[1].Volume != open.Volume || bars[1].Closed || bars[1].Quality != open.Quality || bars[1].SourceRevision != 0 {
		t.Fatal("shutdown lost or promoted latest developing snapshot", bars, err)
	}
	if anchor, err := restored.HistoryAnchor(key); err != nil || anchor != historyCacheStart {
		t.Fatal("developing snapshot advanced proven history", anchor, err)
	}
	if covered, err := restored.History(context.Background(), key, historyCacheStart, historyCacheStart+3600, 10); err != nil || len(covered) != 1 {
		t.Fatal("prior proven history required a connection", covered, err)
	}
	// The latest value remains provisional even if its wall-clock interval has
	// elapsed by restart. Only a real provider close can complete it.
	if bars, err = restored.CachedCandles(key, open.Time, open.Time, 1); err != nil || len(bars) != 1 || bars[0].Closed {
		t.Fatal(bars, err)
	}
}

func TestDevelopingSnapshotFlushCannotRewindAcceptedClosedCandle(t *testing.T) {
	m, c := developingCacheFixture(t)
	key := forexKey()
	open := developingBar(historyCacheStart)
	if err := m.StoreCandles(key, []domain.Candle{open}); err != nil {
		t.Fatal(err)
	}
	closed := open
	closed.Closed = true
	closed.Quality = "authoritative"
	closed.Close = 1.8
	closed.Volume = 7
	if err := m.StoreCandles(key, []domain.Candle{closed}); err != nil {
		t.Fatal(err)
	}
	flushDevelopingCache(c)
	open.Close = 1.2
	open.SourceRevision = 1000
	open.Quality = "authoritative"
	if err := m.StoreCandles(key, []domain.Candle{open}); err != nil {
		t.Fatal(err)
	}
	flushDevelopingCache(c)
	bars, err := m.CachedCandles(key, 0, 0, 10)
	if err != nil || len(bars) != 1 || !bars[0].Closed || bars[0].Close != closed.Close || bars[0].Volume != closed.Volume || bars[0].Quality != "authoritative" {
		t.Fatal("partial snapshot rewound a proven close", bars, err)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pendingCount != 0 {
		t.Fatal("closed candle retained a queued partial")
	}
}

func TestHistoryDevelopingCollectionIsRetainedWithoutClaimingClosedCoverage(t *testing.T) {
	directory := t.TempDir()
	c := testHistoryCache(t, directory)
	c.snapshotInterval = time.Hour
	key := forexKey()
	current := historyCacheStart + 24*3600
	open := developingBar(current)
	closed := cacheBar(current - 3600)
	first, err := c.history(context.Background(), key, current-3600, current+3600, 10, func(context.Context, int64, int64, int) ([]domain.Candle, error) {
		return []domain.Candle{closed, open}, nil
	})
	if err != nil || len(first) != 2 || first[1].Closed {
		t.Fatal(first, err)
	}
	flushDevelopingCache(c)
	if err = c.store.Close(); err != nil {
		t.Fatal(err)
	}
	restored := testHistoryCache(t, directory)
	restored.mu.Lock()
	bars, err := restored.cachedRangeLocked(key, 0, 0, 10)
	spans, proofErr := restored.validCoverageLocked(key, current-3600, current+3600)
	restored.mu.Unlock()
	if err != nil || proofErr != nil || len(bars) != 2 || bars[1].Closed || len(spans) != 1 || spans[0].To != current {
		t.Fatal("partial native collection lost or certified", bars, spans, err, proofErr)
	}
	// Once wall clock advances, the stored partial row still cannot establish
	// completed coverage, including an otherwise empty historical response.
	restored.mu.Lock()
	err = restored.recordCoverageLocked(key, current, current+3600)
	spans, proofErr = restored.validCoverageLocked(key, current, current+3600)
	restored.mu.Unlock()
	if err != nil || proofErr != nil || len(spans) != 0 {
		t.Fatal("elapsed partial became covered history", spans, err, proofErr)
	}
}

func TestSlowHistoryCannotReplaceNewerBufferedOrFlushedDevelopingSnapshot(t *testing.T) {
	for _, flushed := range []bool{false, true} {
		t.Run(map[bool]string{false: "pending", true: "already-flushed"}[flushed], func(t *testing.T) {
			m, c := developingCacheFixture(t)
			key := forexKey()
			open := developingBar(historyCacheStart)
			if err := m.StoreCandles(key, []domain.Candle{open}); err != nil {
				t.Fatal(err)
			}
			entered, finish := make(chan struct{}), make(chan struct{})
			result := make(chan []domain.Candle, 1)
			failure := make(chan error, 1)
			go func() {
				bars, err := c.history(context.Background(), key, open.Time, open.Time+3600, 10, func(context.Context, int64, int64, int) ([]domain.Candle, error) {
					close(entered)
					<-finish
					return []domain.Candle{open}, nil
				})
				result <- bars
				failure <- err
			}()
			<-entered
			newer := open
			newer.Close = 1.9
			newer.Volume = 13
			newer.SourceRevision++
			if err := m.StoreCandles(key, []domain.Candle{newer}); err != nil {
				t.Fatal(err)
			}
			if flushed {
				flushDevelopingCache(c)
			}
			close(finish)
			bars, err := <-result, <-failure
			if err != nil || len(bars) != 1 || bars[0].Close != newer.Close || bars[0].Volume != newer.Volume || bars[0].Closed {
				t.Fatal("late REST snapshot repainted newer accepted values", bars, err)
			}
			flushDevelopingCache(c)
			if anchor, err := m.HistoryAnchor(key); err != nil || anchor != 0 {
				t.Fatal("partial snapshot created a catch-up checkpoint", anchor, err)
			}
		})
	}
}

func TestDevelopingSnapshotWriteFailuresRemainVisibleAndRetryWithoutDataLoss(t *testing.T) {
	m, c := developingCacheFixture(t)
	key := forexKey()
	open := developingBar(historyCacheStart)
	if err := m.StoreCandles(key, []domain.Candle{open}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	err := c.store.Close()
	c.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	flushDevelopingCache(c)
	if !strings.Contains(m.Info().Error, "local history") {
		t.Fatal("background persistence error was hidden", m.Info())
	}
	c.mu.Lock()
	if c.pendingCount != 1 {
		t.Fatal("failed write dropped its pending candle")
	}
	c.store, err = candlecache.Open(filepath.Dir(c.path))
	c.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	flushDevelopingCache(c)
	if strings.Contains(m.Info().Error, "local history") {
		t.Fatal("successful persistence retry retained stale error", m.Info())
	}
	bars, err := c.store.Range(key, 0, 0, 10)
	if err != nil || len(bars) != 1 || bars[0].Close != open.Close || bars[0].Closed {
		t.Fatal("retry failed to commit original partial", bars, err)
	}
}
