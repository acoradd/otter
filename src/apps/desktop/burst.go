package main

import (
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/httpx"
	"github.com/acoradd/otter/src/internal/resolve"
)

// EventBurstProgress is emitted while a burst runs, with a BurstProgress.
const EventBurstProgress = "burst.progress"

// CodeInvalidBurst is a burst count or concurrency out of bounds.
const CodeInvalidBurst apperr.Code = "INVALID_BURST"

const (
	maxBurstCount       = 1000
	maxBurstConcurrency = 100
	// maxBurstKept is how many response bytes a burst keeps to show them;
	// past it, the bodies of the next responses are dropped.
	maxBurstKept = 64 << 20
	// burstProgressEvery spaces the progress events.
	burstProgressEvery = 100 * time.Millisecond
)

// BurstRun is one send of a burst.
type BurstRun struct {
	Index int `json:"index"`
	// StartMS is when it left, from the start of the burst.
	StartMS    int64 `json:"startMs"`
	DurationMS int64 `json:"durationMs"`
	Status     int   `json:"status"`
	Size       int64 `json:"size"`
	// Error is the code of a failed send, "" when a response came.
	Error string `json:"error"`
}

// BurstCount is how many sends ended with a status, or an error code.
type BurstCount struct {
	Status int    `json:"status"`
	Error  string `json:"error"`
	Count  int    `json:"count"`
}

// BurstView is a burst as the response panel shows it.
type BurstView struct {
	Count       int  `json:"count"`
	Concurrency int  `json:"concurrency"`
	Cancelled   bool `json:"cancelled"`
	// TotalMS is the time from the first send to the last response.
	TotalMS int64 `json:"totalMs"`
	// Runs are the sends that ended, in the order they were started.
	Runs []BurstRun `json:"runs"`
	// Counts are the statuses then the errors, most frequent first.
	Counts []BurstCount `json:"counts"`
	// Durations of the sends that got a response (0 without any).
	MinMS    int64 `json:"minMs"`
	MedianMS int64 `json:"medianMs"`
	P95MS    int64 `json:"p95Ms"`
	MaxMS    int64 `json:"maxMs"`
	AvgMS    int64 `json:"avgMs"`
	// PerSecond is the responses per second over TotalMS.
	PerSecond float64 `json:"perSecond"`
}

// BurstProgress is how far a burst is.
type BurstProgress struct {
	Key   int64 `json:"key"`
	Done  int   `json:"done"`
	Total int   `json:"total"`
}

// SendBurst sends the same request count times, concurrency at once, as the
// editor holds it. requestID is negative for a request not saved yet, of
// workspaceID. The request is resolved once, as for SendRequest; the sends
// go to no history and run no post-request script (their runtime variables
// would race). CancelRequest(requestID) stops it: the sends that ended stay.
func (s *SendService) SendBurst(ctx context.Context, workspaceID, requestID int64, d RequestDraft, count, concurrency int) (BurstView, error) {
	if count < 1 || count > maxBurstCount || concurrency < 1 || concurrency > maxBurstConcurrency {
		return BurstView{}, apperr.New(CodeInvalidBurst)
	}
	concurrency = min(concurrency, count)
	folderID := int64(0)
	if requestID == 0 {
		return BurstView{}, apperr.New(apperr.InvalidInput)
	}
	if requestID > 0 {
		r, err := s.db.Request(ctx, requestID)
		if err != nil {
			return BurstView{}, err
		}
		workspaceID, folderID = r.WorkspaceID, r.FolderID
	}
	in, err := s.preview.draftInput(ctx, workspaceID, folderID, d)
	if err != nil {
		return BurstView{}, err
	}
	p := resolve.Resolve(in)
	// Values drawn when sending ({{$uuid}}…) are drawn again, and the
	// pre-request script runs again, for each send.
	preScript := strings.TrimSpace(d.PreScript) != ""
	perSend := usesDynamic(p) || preScript
	previewFor := func() (resolve.Preview, apperr.Code) {
		if !perSend {
			return p, ""
		}
		one := in
		one.Dynamic = s.preview.draw()
		if preScript {
			if run := runPreScript(ctx, d.PreScript, &one, true, s.scriptTimeout); run.failed != "" {
				return run.base, CodePreScriptError
			}
		}
		return resolve.Resolve(one), ""
	}

	network, err := s.db.WorkspaceNetwork(ctx, workspaceID)
	if err != nil {
		return BurstView{}, err
	}
	opts := httpx.Options{
		Network: httpx.Network{
			ProxyURL: network.ProxyURL, TLSInsecure: network.TLSInsecure, CACertPath: network.CACertPath,
			ClientCertPath: network.ClientCertPath, ClientKeyPath: network.ClientKeyPath,
		},
		Settings: httpx.Settings{
			EncodeURL: d.EncodeURL, FollowRedirects: d.FollowRedirects, MaxRedirects: d.MaxRedirects, TimeoutMS: d.TimeoutMS,
		},
		Now:       s.now,
		Transport: s.transport,
	}
	if network.CookieJar {
		opts.Jar = s.jar(workspaceID)
	}
	if opts.Transport == nil {
		// One transport for the whole burst: its connections are reused.
		t, err := httpx.NewTransport(opts.Network)
		if err != nil {
			return BurstView{}, err
		}
		t.MaxIdleConnsPerHost = concurrency
		defer t.CloseIdleConnections()
		opts.Transport = t
	}

	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if previous := s.inflight[requestID]; previous != nil {
		previous()
	}
	s.inflight[requestID] = cancel
	s.bursts[requestID] = nil
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.inflight, requestID)
		s.mu.Unlock()
		cancel()
	}()

	var (
		mu       sync.Mutex
		runs     = make([]*BurstRun, count)
		views    = make([]ResponseView, count)
		kept     int64
		done     int
		lastEmit time.Time
		end      time.Time
	)
	start := s.now()
	next := make(chan int)
	var wg sync.WaitGroup
	for range concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				p, preErr := previewFor()
				left := s.now()
				var res *httpx.Response
				var err error
				if preErr != "" {
					err = apperr.New(preErr) // its pre-request script failed: not sent
				} else {
					res, err = httpx.Send(ctx, p, opts)
				}
				if ctx.Err() != nil && err != nil {
					return // cancelled: not a result
				}
				run := &BurstRun{Index: i, StartMS: left.Sub(start).Milliseconds()}
				var view ResponseView
				if err != nil {
					run.Error = string(apperr.CodeOf(err))
					run.DurationMS = s.now().Sub(left).Milliseconds()
				} else {
					view = s.view(res, p)
					run.Status, run.DurationMS, run.Size = res.Status, res.DurationMS, res.Size
				}
				mu.Lock()
				if err == nil {
					if kept+int64(len(view.Body)) > maxBurstKept && view.BodyKind == BodyText {
						view.BodyKind, view.Body = BodyLarge, "" // too much kept already
					}
					kept += int64(len(view.Body))
					view.ID, view.SentAt, view.Console = 0, left.UnixMilli(), nil
					view.Saveable = false
				} else {
					view = ResponseView{Method: p.Method, URL: p.URL, SentAt: left.UnixMilli(), Error: run.Error, BodyKind: BodyEmpty}
				}
				runs[i], views[i] = run, view
				done++
				if t := s.now(); t.After(end) {
					end = t
				}
				if done == count || time.Since(lastEmit) >= burstProgressEvery {
					lastEmit = time.Now()
					s.emit(EventBurstProgress, BurstProgress{Key: requestID, Done: done, Total: count})
				}
				mu.Unlock()
			}
		}()
	}
feed:
	for i := range count {
		select {
		case next <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(next)
	wg.Wait()

	out := BurstView{Count: count, Concurrency: concurrency, Cancelled: done < count, Runs: []BurstRun{}}
	responses := map[int]ResponseView{}
	for i, r := range runs {
		if r != nil {
			out.Runs = append(out.Runs, *r)
			responses[i] = views[i]
		}
	}
	if done > 0 {
		out.TotalMS = end.Sub(start).Milliseconds()
	}
	burstStats(&out)

	s.mu.Lock()
	s.bursts[requestID] = responses
	s.mu.Unlock()
	return out, nil
}

// GetBurstResponse returns the response of a run (BurstRun.Index) of the
// last burst of a request. Bursts are kept in memory only.
func (s *SendService) GetBurstResponse(requestID int64, index int) (ResponseView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.bursts[requestID][index]
	if !ok {
		return ResponseView{}, apperr.New(apperr.NotFound)
	}
	if v.Headers == nil {
		v.Headers = []httpx.Header{}
	}
	return v, nil
}

// burstStats counts the statuses and measures the durations of a burst.
func burstStats(b *BurstView) {
	counts := map[BurstCount]int{}
	var durations []int64
	var sum int64
	for _, r := range b.Runs {
		counts[BurstCount{Status: r.Status, Error: r.Error}]++
		if r.Error == "" {
			durations = append(durations, r.DurationMS)
			sum += r.DurationMS
		}
	}
	b.Counts = []BurstCount{}
	for k, n := range counts {
		k.Count = n
		b.Counts = append(b.Counts, k)
	}
	sort.Slice(b.Counts, func(i, j int) bool {
		x, y := b.Counts[i], b.Counts[j]
		if (x.Error == "") != (y.Error == "") {
			return x.Error == ""
		}
		if x.Count != y.Count {
			return x.Count > y.Count
		}
		return x.Status < y.Status || (x.Status == y.Status && x.Error < y.Error)
	})
	if len(durations) == 0 {
		return
	}
	slices.Sort(durations)
	n := len(durations)
	b.MinMS, b.MaxMS = durations[0], durations[n-1]
	b.MedianMS = durations[(n-1)/2]
	b.P95MS = durations[min(n-1, (n*95+99)/100-1)]
	b.AvgMS = sum / int64(n)
	if b.TotalMS > 0 {
		b.PerSecond = float64(n) * 1000 / float64(b.TotalMS)
	}
}
