package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Handler processes one claimed job. Returning an error retries the job
// with backoff until max_attempts, then it goes dead. Error messages are
// stored in jobs.last_error: keep them free of secrets and user code.
type Handler func(ctx context.Context, job Job) error

// Worker polls the queue and dispatches jobs to registered handlers.
// Only job types with a registered handler are claimed: jobs for later
// roadmap steps
// stay queued untouched. The worker is disabled by default
// (WORKER_ENABLED) until the owner enables the review engine.
type Worker struct {
	store       Store
	handlers    map[string]Handler
	logger      *slog.Logger
	id          string
	concurrency int
	pollEvery   time.Duration
	staleAfter  time.Duration
}

// WorkerOptions configures a Worker. Zero values get safe defaults.
type WorkerOptions struct {
	ID          string
	Concurrency int
	PollEvery   time.Duration
	StaleAfter  time.Duration
}

// NewWorker returns a Worker with an empty handler registry.
func NewWorker(store Store, logger *slog.Logger, opts WorkerOptions) *Worker {
	if opts.ID == "" {
		opts.ID = "worker-1"
	}
	if opts.Concurrency < 1 {
		opts.Concurrency = 1
	}
	if opts.PollEvery <= 0 {
		opts.PollEvery = 2 * time.Second
	}
	if opts.StaleAfter <= 0 {
		opts.StaleAfter = 10 * time.Minute
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{
		store:       store,
		handlers:    map[string]Handler{},
		logger:      logger,
		id:          opts.ID,
		concurrency: opts.Concurrency,
		pollEvery:   opts.PollEvery,
		staleAfter:  opts.StaleAfter,
	}
}

// Register adds a handler for a job type. Call before Run.
func (w *Worker) Register(jobType string, handler Handler) {
	w.handlers[jobType] = handler
}

// Run polls until ctx is cancelled, then waits for in-flight jobs.
// Handler contexts are cancelled on shutdown; jobs that do not finish
// keep their lock and are requeued by RequeueStale after StaleAfter.
func (w *Worker) Run(ctx context.Context) {
	sem := make(chan struct{}, w.concurrency)
	var wg sync.WaitGroup
	ticker := time.NewTicker(w.pollEvery)
	defer ticker.Stop()

	w.requeueStale(ctx)
	for {
		// Claim as many due jobs as concurrency allows before waiting.
		for w.tryClaim(ctx, sem, &wg) {
		}
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-ticker.C:
			w.requeueStale(ctx)
		}
	}
}

// tryClaim claims and starts one job if a slot is free and a job is due.
// It reports whether the caller should immediately try again.
func (w *Worker) tryClaim(ctx context.Context, sem chan struct{}, wg *sync.WaitGroup) bool {
	select {
	case sem <- struct{}{}:
	default:
		return false
	}
	job, ok, err := w.store.Claim(ctx, w.id, w.handlerTypes())
	if err != nil {
		<-sem
		if ctx.Err() == nil {
			w.logger.Error("job claim failed", "error", err)
		}
		return false
	}
	if !ok {
		<-sem
		return false
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() { <-sem }()
		w.process(ctx, job)
	}()
	return true
}

// handlerTypes returns the registered job types in stable order.
func (w *Worker) handlerTypes() []string {
	types := make([]string, 0, len(w.handlers))
	for _, typ := range []string{TypeAutoReview, TypeIncrementalReview, TypeCommand, TypeLimitComment,
		TypeAutonomyFix, TypeAutonomyMerge, TypeSignupNotice} {
		if _, ok := w.handlers[typ]; ok {
			types = append(types, typ)
		}
	}
	return types
}

func (w *Worker) process(ctx context.Context, job Job) {
	log := w.logger.With("job_id", job.ID, "job_type", job.Type, "attempt", job.Attempts)
	handler, known := w.handlers[job.Type]
	var err error
	if !known {
		err = fmt.Errorf("no handler registered for job type %q", job.Type)
	} else {
		err = runHandler(ctx, handler, job)
	}
	if err != nil {
		log.Warn("job failed", "error", err)
		if ferr := w.store.Fail(context.WithoutCancel(ctx), job, w.id, err); ferr != nil {
			log.Error("record job failure failed", "error", ferr)
		}
		return
	}
	if cerr := w.store.Complete(context.WithoutCancel(ctx), job.ID, w.id); cerr != nil {
		log.Error("complete job failed", "error", cerr)
		return
	}
	log.Info("job completed")
}

// runHandler isolates handler panics so one bad job cannot kill the worker.
func runHandler(ctx context.Context, handler Handler, job Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("handler panic: %v", r)
		}
	}()
	return handler(ctx, job)
}

func (w *Worker) requeueStale(ctx context.Context) {
	n, err := w.store.RequeueStale(ctx, w.staleAfter)
	if err != nil {
		if ctx.Err() == nil {
			w.logger.Error("requeue stale jobs failed", "error", err)
		}
		return
	}
	if n > 0 {
		w.logger.Warn("requeued stale jobs", "count", n)
	}
}
