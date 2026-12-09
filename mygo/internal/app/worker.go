package app

// The database's own goroutine. Everything that touches the database from
// the interface runs here, one job after another in the order it was asked
// for: the writes the screens make (through the repository) and the reads
// of the snapshot the screens show. The main thread never waits on SQLite.
//
// A committed write, made here or anywhere else (the sync engine, a test
// writing through the repository), is heard through DB.Subscribe, which
// queues one read of the snapshot; more writes before that read starts
// don't queue another, so a burst of writes is read once.

import (
	"context"
	"sync"
)

type worker struct {
	mu     sync.Mutex
	cond   *sync.Cond
	jobs   []func(context.Context)
	busy   int // jobs queued or running
	closed bool
	// refreshQueued: a read of the snapshot is waiting in jobs.
	refreshQueued bool
	refresh       func(context.Context)

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// newWorker starts the goroutine; refresh is the read a write queues.
func newWorker(refresh func(context.Context)) *worker {
	w := &worker{refresh: refresh, done: make(chan struct{})}
	w.cond = sync.NewCond(&w.mu)
	w.ctx, w.cancel = context.WithCancel(context.Background())
	go w.run()
	return w
}

func (w *worker) run() {
	defer close(w.done)
	for {
		w.mu.Lock()
		for len(w.jobs) == 0 && !w.closed {
			w.cond.Wait()
		}
		if w.closed && len(w.jobs) == 0 {
			w.mu.Unlock()
			return
		}
		job := w.jobs[0]
		w.jobs = w.jobs[1:]
		w.mu.Unlock()

		if w.ctx.Err() == nil {
			job(w.ctx)
		}

		w.mu.Lock()
		w.busy--
		if w.busy == 0 {
			w.cond.Broadcast()
		}
		w.mu.Unlock()
	}
}

// do queues fn. After close it does nothing.
func (w *worker) do(fn func(context.Context)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.jobs = append(w.jobs, fn)
	w.busy++
	w.cond.Broadcast()
}

// changed queues a read of the snapshot unless one is waiting already. It
// is DB.Subscribe's callback: it runs on whichever goroutine wrote.
func (w *worker) changed() {
	w.mu.Lock()
	if w.refreshQueued || w.closed {
		w.mu.Unlock()
		return
	}
	w.refreshQueued = true
	w.mu.Unlock()
	w.do(func(ctx context.Context) {
		w.mu.Lock()
		w.refreshQueued = false
		w.mu.Unlock()
		w.refresh(ctx)
	})
}

// wait blocks until every job queued, and every job those queued, has run:
// for tests, which then run a frame to take in what the jobs posted.
func (w *worker) wait() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for w.busy > 0 {
		w.cond.Wait()
	}
}

// close drops the jobs still waiting, cancels the one running and returns
// once it has stopped.
func (w *worker) close() {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		<-w.done
		return
	}
	w.closed = true
	w.busy -= len(w.jobs)
	w.jobs = nil
	w.cond.Broadcast()
	w.mu.Unlock()
	w.cancel()
	<-w.done
	w.mu.Lock()
	w.cond.Broadcast()
	w.mu.Unlock()
}
