package exchange

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"cryptodesk/internal/domain"
	"github.com/gorilla/websocket"
)

func bootstrapSnapshot(now, step int64) []domain.Candle {
	current := BucketStart(now, step)
	bars := make([]domain.Candle, 499)
	for i := range bars {
		bars[i] = domain.Candle{Time: current - int64(499-i)*step, Open: 100, High: 102, Low: 99, Close: 101, Volume: 1, Closed: true, Quality: "authoritative"}
	}
	return bars
}

func TestRestoredBootstrapRepairsFirstGapAndCurrentOverlap(t *testing.T) {
	for _, step := range []int64{60, 3600, 86400, 604800} {
		t.Run(strconv.FormatInt(step, 10), func(t *testing.T) {
			now := int64(1796136345)
			current := BucketStart(now, step)
			seed := bootstrapSnapshot(now, step)
			if got := initialRepairFrom(now, step, seed); got != current-step {
				t.Fatalf("redownloaded complete saved window: %d", got)
			}
			if got := initialRepairFrom(now, step, nil); got != current-499*step {
				t.Fatalf("first launch history target changed: %d", got)
			}
			for _, kind := range []string{"gap", "open", "provisional", "invalid", "synthetic", "approximate"} {
				bars := append([]domain.Candle(nil), seed...)
				missing := bars[123].Time
				switch kind {
				case "gap":
					bars = append(bars[:123], bars[124:]...)
				case "open":
					bars[123].Closed = false
				case "provisional":
					bars[123].Quality = "provisional"
				case "invalid":
					bars[123].Close = 0
				case "synthetic":
					bars[123].Synthetic = true
				case "approximate":
					bars[123].Approximate = true
				}
				if got := initialRepairFrom(now, step, bars); got != missing {
					t.Fatalf("%s suppressed required gap repair: %d want%d", kind, got, missing)
				}
			}
		})
	}
}

// Run the production socket/REST handover against local endpoints, proving the
// seed affects the actual HTTP bounds and never starts REST before subscription.
func TestSeededPublicStreamSubscribesBeforeRepairingOnlyLatestTail(t *testing.T) {
	current := BucketStart(time.Now().Unix(), 86400)
	seed := bootstrapSnapshot(current, 86400)
	subscribed := make(chan struct{})
	var once sync.Once
	upgrader := websocket.Upgrader{}
	requests := make(chan int64, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ws" {
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			for {
				var message struct {
					Method string
					Params []string
				}
				if conn.ReadJSON(&message) != nil {
					return
				}
				for _, topic := range message.Params {
					if message.Method == "SUBSCRIBE" && topic == "btcusdt@kline_1d" {
						once.Do(func() { close(subscribed) })
					}
				}
			}
		}
		if r.URL.Path == "/api/v3/klines" {
			select {
			case <-subscribed:
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
				t.Error("REST preceded subscription")
				return
			}
			start, _ := strconv.ParseInt(r.URL.Query().Get("startTime"), 10, 64)
			requests <- start
			fmt.Fprintf(w, `[[%d,"100","102","99","101","1",%d],[%d,"101","103","100","102","2",%d]]`, (current-86400)*1000, current*1000-1, current*1000, (current+86400)*1000-1)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	generic, _ := New("binance")
	adapter := generic.(*publicAdapter)
	adapter.base = server.URL
	adapter.ws = "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	prices := make(chan []domain.Candle, 4)
	go func() {
		done <- adapter.StreamWithSnapshot(ctx, domain.FeedKey{Exchange: "binance", Market: "spot", Instrument: "BTCUSDT", Timeframe: "1d"}, seed, func(bars []domain.Candle, _ domain.Health) {
			if len(bars) > 0 {
				select {
				case prices <- bars:
				case <-ctx.Done():
				}
			}
		})
	}()
	select {
	case start := <-requests:
		if start != (current-86400)*1000 {
			t.Fatalf("saved history was refetched: from%d want%d", start, (current-86400)*1000)
		}
	case err := <-done:
		t.Fatalf("stream failed: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("tail repair did not start")
	}
	select {
	case bars := <-prices:
		if len(bars) != 2 || bars[0].Time != current-86400 || !bars[0].Closed || bars[1].Time != current || bars[1].Closed {
			t.Fatal("incorrect current-tail handover", bars)
		}
	case <-time.After(time.Second):
		t.Fatal("tail repair was not published")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("seeded stream did not stop")
	}
}
