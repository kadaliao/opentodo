// Ported from apple/OpenTodoKit/Sources/OpenTodoData/Observation.swift:
// watching the database. Swift builds these on GRDB's ValueObservation;
// here they are built on DB.Subscribe. Each delivers the current value
// first, then a new one after every committed write that changed it
// (repeats dropped, as `removeDuplicates()` does).
//
//	cancel := db.ObserveDirtyCount().Start(func(n int) { … }, nil)  // now, then on change
//	for v, err := range db.ObserveValue(key).Values(ctx) { … }      // the same, pulled
//	v, err := db.ObserveTaskData().First(ctx)                       // read once
//	data.Observe(db, read), data.ObserveFunc(db, read, equal)        // any read
//
// Unlike GRDB, every commit makes the value be read again, not only those
// that touched the tables it reads; what is delivered is the same, since
// repeats are dropped. Commits that land while a read is in progress are
// coalesced into one more read.
//
// Swift's `start` calls back on the main actor; here the first value comes
// on the goroutine that calls Start, before it returns, and the rest on the
// observation's own goroutine: a UI hands them to its thread.
//
// Not ported: the per-table observations (`observeLists`, `observeTasks`,
// `observeChecklist`, `observeSections`, `observeFilters` and the
// efficiency module's `observeHabits`, `observeCheckins`,
// `observeFocusSessions`, `observeCountdowns`). The task screens watch the
// TaskData snapshot (ObserveTaskData, Swift's `observeTaskData`), whose
// reads are the same queries; the others are one Observe call each when
// the efficiency repository is ported. Nor `map` (Go methods can't take
// type parameters; read the mapped value in the read function instead).

package data

import (
	"context"
	"iter"
	"slices"
	"sync"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// Observation is a value read from the database, to be watched. Build one
// with Observe or ObserveFunc.
type Observation[T any] struct {
	db    *DB
	read  func(ctx context.Context, tx Tx) (T, error)
	equal func(a, b T) bool
}

// Observe watches what read returns; a value equal (`==`) to the last one
// delivered isn't delivered again.
func Observe[T comparable](db *DB, read func(ctx context.Context, tx Tx) (T, error)) Observation[T] {
	return Observation[T]{db: db, read: read, equal: func(a, b T) bool { return a == b }}
}

// ObserveFunc is Observe for values that aren't comparable with `==`
// (slices, maps): equal says whether two are the same.
func ObserveFunc[T any](db *DB, read func(ctx context.Context, tx Tx) (T, error), equal func(a, b T) bool) Observation[T] {
	return Observation[T]{db: db, read: read, equal: equal}
}

// First reads the value as it is now (Dart's `stream.first`).
func (o Observation[T]) First(ctx context.Context) (out T, err error) {
	err = o.db.Read(ctx, func(tx Tx) error {
		out, err = o.read(ctx, tx)
		return err
	})
	return out, err
}

// subscribe returns a channel that gets a signal (coalesced) after every
// commit, and the function that stops them.
func (o Observation[T]) subscribe() (<-chan struct{}, func()) {
	changed := make(chan struct{}, 1)
	cancel := o.db.Subscribe(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	return changed, cancel
}

// Start calls onChange with the value now (on this goroutine, before Start
// returns) and then, on the observation's own goroutine, after every write
// that changes it, one call at a time, until cancel is called. If reading
// fails, onError (when not nil) gets the error and the observation stops,
// as GRDB's does.
//
// cancel waits for a call in progress to return, so after it nothing more
// is delivered; calling it from onChange or onError deadlocks. Calling it
// again does nothing.
func (o Observation[T]) Start(onChange func(T), onError func(error)) (cancel func()) {
	fail := func(err error) {
		if onError != nil {
			onError(err)
		}
	}
	changed, unsubscribe := o.subscribe()
	last, err := o.First(context.Background())
	if err != nil {
		unsubscribe()
		fail(err)
		return func() {}
	}
	onChange(last)

	ctx, stopReads := context.WithCancel(context.Background())
	quit := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer unsubscribe()
		for {
			select {
			case <-quit:
				return
			case <-changed:
			}
			next, err := o.First(ctx)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				fail(err)
				return
			}
			if o.equal(last, next) {
				continue
			}
			last = next
			onChange(next)
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			stopReads()
			close(quit)
			<-done
		})
	}
}

// Values is the value now and after every change, pulled on the caller's
// goroutine (Swift's `values()`): the loop goes on until it breaks, ctx is
// done (the last pair is ctx's error) or reading fails (the last pair is
// that error).
func (o Observation[T]) Values(ctx context.Context) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		changed, unsubscribe := o.subscribe()
		defer unsubscribe()
		last, err := o.First(ctx)
		if err != nil {
			yield(zero, err)
			return
		}
		if !yield(last, nil) {
			return
		}
		for {
			select {
			case <-ctx.Done():
				yield(zero, ctx.Err())
				return
			case <-changed:
			}
			next, err := o.First(ctx)
			if err != nil {
				yield(zero, err)
				return
			}
			if o.equal(last, next) {
				continue
			}
			last = next
			if !yield(next, nil) {
				return
			}
		}
	}
}

// ObserveValue watches the text under key in `key_values` (None while
// unset). From KeyValues.swift.
func (d *DB) ObserveValue(key string) Observation[domain.Opt[string]] {
	return Observe(d, func(ctx context.Context, tx Tx) (domain.Opt[string], error) { return Value(ctx, tx, key) })
}

// ObserveDirtyCount watches how many rows wait to be pushed, across every
// synced table (`watchDirtyCount`, for the sign-out warning).
func (d *DB) ObserveDirtyCount() Observation[int] {
	return Observe(d, DirtyCount)
}

// ObserveSyncableDirtyCount watches rows immediately ready to push in
// `/v1/sync` (excluding un-uploaded attachments).
func (d *DB) ObserveSyncableDirtyCount() Observation[int] {
	return Observe(d, SyncableDirtyCount)
}

// ObservePendingAttachmentUploads watches active attachments whose blobs have
// not yet been uploaded to the server.
func (d *DB) ObservePendingAttachmentUploads() Observation[[]domain.TaskAttachment] {
	return ObserveFunc(d, func(ctx context.Context, tx Tx) ([]domain.TaskAttachment, error) {
		return AttachmentTable.Fetch(ctx, tx, "WHERE uploaded = 0 AND deleted_at IS NULL ORDER BY created_at")
	}, slices.Equal)
}

// ReadWorkLogs reads every work log that isn't deleted, by day, then in the
// order written, inside a read or write.
func ReadWorkLogs(ctx context.Context, tx Tx) ([]domain.WorkLog, error) {
	return WorkLogTable.Fetch(ctx, tx, "WHERE deleted_at IS NULL ORDER BY day, created_at, id")
}

// ObserveWorkLogs watches ReadWorkLogs (Swift's `observeWorkLogs`).
func (d *DB) ObserveWorkLogs() Observation[[]domain.WorkLog] {
	return ObserveFunc(d, ReadWorkLogs, slices.Equal)
}

// ObserveTaskData watches the task tables as one snapshot (Swift's
// `observeTaskData`, in TaskData.swift).
func (d *DB) ObserveTaskData() Observation[TaskData] {
	return ObserveFunc(d, ReadTaskData, taskDataEqual)
}

// taskDataEqual reports whether two snapshots hold the same rows in the
// same order.
func taskDataEqual(a, b TaskData) bool {
	return slices.Equal(a.Lists, b.Lists) &&
		slices.EqualFunc(a.Tasks, b.Tasks, domain.Task.Equal) &&
		slices.Equal(a.ChecklistItems, b.ChecklistItems) &&
		slices.Equal(a.Sections, b.Sections) &&
		slices.Equal(a.Filters, b.Filters) &&
		slices.Equal(a.Attachments, b.Attachments)
}
