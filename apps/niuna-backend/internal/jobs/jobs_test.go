package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestValidType(t *testing.T) {
	for _, typ := range []string{TypeAutoReview, TypeIncrementalReview, TypeCommand, TypeLimitComment} {
		if !ValidType(typ) {
			t.Fatalf("expected %q valid", typ)
		}
	}
	if ValidType("send_email") {
		t.Fatal("unknown type reported valid")
	}
}

func TestValidatePayload(t *testing.T) {
	if got, err := ValidatePayload(nil); err != nil || string(got) != `{}` {
		t.Fatalf("empty payload: %s, %v", got, err)
	}
	if _, err := ValidatePayload(json.RawMessage(`{"pr_number": 7}`)); err != nil {
		t.Fatalf("object payload rejected: %v", err)
	}
	for name, payload := range map[string]json.RawMessage{
		"array":   json.RawMessage(`[1,2,3]`),
		"string":  json.RawMessage(`"diff text"`),
		"invalid": json.RawMessage(`{nope`),
		"null":    json.RawMessage(`null`),
		"too big": json.RawMessage(`{"x":"` + strings.Repeat("a", MaxPayloadBytes) + `"}`),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidatePayload(payload); err == nil {
				t.Fatalf("expected payload %s to be rejected", name)
			}
		})
	}
}

func TestBackoff(t *testing.T) {
	cases := map[int]time.Duration{
		0:  30 * time.Second,
		1:  30 * time.Second,
		2:  time.Minute,
		3:  2 * time.Minute,
		5:  8 * time.Minute,
		6:  15 * time.Minute,
		20: 15 * time.Minute,
	}
	for attempts, want := range cases {
		if got := Backoff(attempts); got != want {
			t.Fatalf("Backoff(%d) = %v, want %v", attempts, got, want)
		}
	}
}

// fakeStore is an in-memory Store for worker tests.
type fakeStore struct {
	mu        sync.Mutex
	queue     []Job
	completed []string
	failed    []Job
	failErrs  []error
}

func (f *fakeStore) Enqueue(_ context.Context, params EnqueueParams) (Job, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	job := Job{ID: params.Type + "-job", Type: params.Type, Attempts: 0, MaxAttempts: 5}
	f.queue = append(f.queue, job)
	return job, true, nil
}

func (f *fakeStore) Claim(_ context.Context, _ string, types []string) (Job, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, job := range f.queue {
		for _, typ := range types {
			if job.Type == typ {
				f.queue = append(f.queue[:i], f.queue[i+1:]...)
				job.Attempts++
				job.Status = "running"
				return job, true, nil
			}
		}
	}
	return Job{}, false, nil
}

func (f *fakeStore) Complete(_ context.Context, jobID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.completed = append(f.completed, jobID)
	return nil
}

func (f *fakeStore) Fail(_ context.Context, job Job, _ string, cause error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed = append(f.failed, job)
	f.failErrs = append(f.failErrs, cause)
	return nil
}

func (f *fakeStore) RequeueStale(context.Context, time.Duration) (int64, error) {
	return 0, nil
}

func runWorker(t *testing.T, store *fakeStore, register func(*Worker)) {
	t.Helper()
	worker := NewWorker(store,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		WorkerOptions{PollEvery: time.Millisecond})
	if register != nil {
		register(worker)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	worker.Run(ctx)
}

func TestWorkerCompletesJob(t *testing.T) {
	store := &fakeStore{queue: []Job{{ID: "1", Type: TypeCommand, MaxAttempts: 5}}}
	runWorker(t, store, func(w *Worker) {
		w.Register(TypeCommand, func(context.Context, Job) error { return nil })
	})
	if len(store.completed) != 1 || store.completed[0] != "1" || len(store.failed) != 0 {
		t.Fatalf("completed=%v failed=%v", store.completed, store.failed)
	}
}

func TestWorkerFailsJobOnHandlerError(t *testing.T) {
	store := &fakeStore{queue: []Job{{ID: "2", Type: TypeCommand, MaxAttempts: 5}}}
	runWorker(t, store, func(w *Worker) {
		w.Register(TypeCommand, func(context.Context, Job) error {
			return errors.New("handler boom")
		})
	})
	if len(store.failed) != 1 || len(store.completed) != 0 {
		t.Fatalf("completed=%v failed=%v", store.completed, store.failed)
	}
}

// Jobs whose type has no registered handler (command before step 6) are
// never claimed: they stay queued untouched for their roadmap step.
func TestWorkerLeavesUnhandledTypesQueued(t *testing.T) {
	store := &fakeStore{queue: []Job{
		{ID: "3", Type: TypeCommand, MaxAttempts: 5},
		{ID: "4", Type: TypeAutoReview, MaxAttempts: 5},
	}}
	runWorker(t, store, func(w *Worker) {
		w.Register(TypeAutoReview, func(context.Context, Job) error { return nil })
	})
	if len(store.completed) != 1 || store.completed[0] != "4" || len(store.failed) != 0 {
		t.Fatalf("completed=%v failed=%v", store.completed, store.failed)
	}
	if len(store.queue) != 1 || store.queue[0].ID != "3" || store.queue[0].Attempts != 0 {
		t.Fatalf("command job not preserved queued: %+v", store.queue)
	}
}

func TestWorkerHandlerPanicFailsSafely(t *testing.T) {
	store := &fakeStore{queue: []Job{{ID: "4", Type: TypeCommand, MaxAttempts: 5}}}
	runWorker(t, store, func(w *Worker) {
		w.Register(TypeCommand, func(context.Context, Job) error { panic("kaboom") })
	})
	if len(store.failed) != 1 ||
		!strings.Contains(store.failErrs[0].Error(), "handler panic") {
		t.Fatalf("failed=%v errs=%v", store.failed, store.failErrs)
	}
}
