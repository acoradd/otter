package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
)

// safeClock is fixedClock for sends running at once.
func safeClock() func() time.Time {
	var mu sync.Mutex
	clock := fixedClock()
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock()
	}
}

// burstServer answers 200, and 503 to every third request, after a pause;
// it counts the requests and how many ran at once at most.
func burstServer(t *testing.T) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var total, running, peak atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := total.Add(1)
		now := running.Add(1)
		defer running.Add(-1)
		for {
			p := peak.Load()
			if now <= p || peak.CompareAndSwap(p, now) {
				break
			}
		}
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
			return
		}
		time.Sleep(30 * time.Millisecond)
		if n%3 == 0 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		fmt.Fprintf(w, "answer %d", n)
	}))
	t.Cleanup(srv.Close)
	return srv, &total, &peak
}

func TestSendBurst(t *testing.T) {
	srv, total, peak := burstServer(t)
	f := newSendFixture(t, srv.URL)
	f.s.now = safeClock()

	b, err := f.s.SendBurst(ctx, f.ws, f.req, f.draft, 12, 4)
	if err != nil {
		t.Fatal(err)
	}
	if total.Load() != 12 || peak.Load() != 4 {
		t.Errorf("sent %d, at most %d at once; want 12, 4", total.Load(), peak.Load())
	}
	if b.Count != 12 || b.Concurrency != 4 || b.Cancelled || len(b.Runs) != 12 {
		t.Fatalf("burst = %+v", b)
	}
	for i, r := range b.Runs {
		if r.Index != i || r.Error != "" || (r.Status != 200 && r.Status != 503) {
			t.Errorf("run %d = %+v", i, r)
		}
	}
	want := []BurstCount{{Status: 200, Count: 8}, {Status: 503, Count: 4}}
	if fmt.Sprint(b.Counts) != fmt.Sprint(want) {
		t.Errorf("counts = %+v, want %+v", b.Counts, want)
	}
	// The shared clock moves at each reading: durations are only ordered.
	if b.MinMS <= 0 || b.MinMS > b.MedianMS || b.MedianMS > b.P95MS || b.P95MS > b.MaxMS || b.TotalMS <= 0 || b.PerSecond <= 0 {
		t.Errorf("stats = %+v", b)
	}
	// Nothing goes to the history; each response can be opened.
	if list := must(f.s.GetHistory(ctx, f.req)); len(list) != 0 {
		t.Errorf("history = %+v", list)
	}
	v := must(f.s.GetBurstResponse(f.req, 5))
	if v.Status == 0 || v.BodyKind != BodyText || v.Body == "" || v.ID != 0 || v.Saveable {
		t.Errorf("run 5 = %+v", v)
	}
	if _, err := f.s.GetBurstResponse(f.req, 12); apperr.CodeOf(err) != apperr.NotFound {
		t.Errorf("past the runs: %v", err)
	}
	last := f.rec.events[len(f.rec.events)-1]
	if last.Name != EventBurstProgress || last.Data != (BurstProgress{Key: f.req, Done: 12, Total: 12}) {
		t.Errorf("last event = %+v", last)
	}
}

func TestSendBurstOfADraft(t *testing.T) {
	srv, total, _ := burstServer(t)
	f := newSendFixture(t, srv.URL)
	f.s.now = safeClock()
	b, err := f.s.SendBurst(ctx, f.ws, -3, f.draft, 3, 10)
	if err != nil {
		t.Fatal(err)
	}
	if total.Load() != 3 || b.Concurrency != 3 || len(b.Runs) != 3 {
		t.Errorf("burst = %+v, sent %d", b, total.Load())
	}
}

func TestSendBurstBounds(t *testing.T) {
	f := newSendFixture(t, "http://127.0.0.1:1")
	for _, c := range [][2]int{{0, 1}, {1001, 10}, {10, 0}, {10, 101}} {
		if _, err := f.s.SendBurst(ctx, f.ws, f.req, f.draft, c[0], c[1]); apperr.CodeOf(err) != CodeInvalidBurst {
			t.Errorf("%v: %v", c, err)
		}
	}
	if _, err := f.s.SendBurst(ctx, f.ws, 0, f.draft, 1, 1); apperr.CodeOf(err) != apperr.InvalidInput {
		t.Errorf("no request: %v", err)
	}
}

func TestCancelBurst(t *testing.T) {
	srv, _, _ := burstServer(t)
	f := newSendFixture(t, srv.URL)
	f.s.now = safeClock()
	f.draft.URL = "{{baseUrl}}/slow"
	done := make(chan BurstView, 1)
	go func() {
		b, err := f.s.SendBurst(ctx, f.ws, f.req, f.draft, 50, 5)
		if err != nil {
			t.Error(err)
		}
		done <- b
	}()
	deadline := time.After(5 * time.Second)
	for {
		f.s.mu.Lock()
		running := f.s.inflight[f.req] != nil
		f.s.mu.Unlock()
		if running {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the burst never started")
		case <-time.After(5 * time.Millisecond):
		}
	}
	time.Sleep(20 * time.Millisecond)
	f.s.CancelRequest(f.req)
	select {
	case b := <-done:
		if !b.Cancelled || len(b.Runs) != 0 {
			t.Errorf("cancelled burst = %+v", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not stop the burst")
	}
}

func TestBurstStats(t *testing.T) {
	runs := []BurstRun{{Error: "TIMEOUT", DurationMS: 5000}}
	for i := 1; i <= 20; i++ {
		status := 200
		if i%10 == 0 {
			status = 500
		}
		runs = append(runs, BurstRun{Status: status, DurationMS: int64(i * 10)})
	}
	b := BurstView{Runs: runs, TotalMS: 2000}
	burstStats(&b)
	want := []BurstCount{{Status: 200, Count: 18}, {Status: 500, Count: 2}, {Error: "TIMEOUT", Count: 1}}
	if fmt.Sprint(b.Counts) != fmt.Sprint(want) {
		t.Errorf("counts = %+v: statuses first, then errors", b.Counts)
	}
	// Errors have no duration: 20 responses of 10 to 200 ms.
	if b.MinMS != 10 || b.MedianMS != 100 || b.P95MS != 190 || b.MaxMS != 200 || b.AvgMS != 105 || b.PerSecond != 10 {
		t.Errorf("stats = min %d, median %d, p95 %d, max %d, avg %d, %.1f/s", b.MinMS, b.MedianMS, b.P95MS, b.MaxMS, b.AvgMS, b.PerSecond)
	}

	none := BurstView{Runs: []BurstRun{{Error: "CANCELLED"}}}
	burstStats(&none)
	if none.MinMS != 0 || none.MaxMS != 0 || len(none.Counts) != 1 {
		t.Errorf("without responses: %+v", none)
	}
}
