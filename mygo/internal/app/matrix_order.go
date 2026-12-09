package app

// 四象限's 自定义 order (matrixReorder and onReorder in Swift): a task moved
// by its ≡ within its quadrant gets order numbers around it; the first
// time, every quadrant keeps the order it showed by time
// (OrdersFollowing), and the quadrants switch to 自定义 once the orders are
// in, so nothing re-sorts for a moment.

import (
	"context"
	"maps"
	"slices"

	"github.com/kadaliao/opentodo/mygo/internal/domain"
)

// matrixReorder moves taskID to position (its place once moved) in
// quadrant i.
func (e *efficiency) matrixReorder(taskID string, position, i int) {
	prefs := e.matrix.Peek()
	cells := domain.MatrixCells(e.l.snap.Peek().Tasks, prefs, e.l.now.Peek())
	if i < 0 || i >= len(cells) {
		return
	}
	orders := map[string]float64{}
	if !prefs.ManualOrder {
		for _, c := range cells {
			if c.Index != i {
				maps.Copy(orders, domain.OrdersFollowing(c.Tasks))
			}
		}
	}
	maps.Copy(orders, domain.OrdersFollowing(domain.Moving(cells[i].Tasks, taskID, position)))
	toManual := !prefs.ManualOrder
	if len(orders) == 0 && !toManual {
		return
	}
	ids := slices.Sorted(maps.Keys(orders))
	s := e.l.opts.Settings
	e.l.write(func(ctx context.Context) error {
		if len(ids) > 0 {
			if err := e.l.repo.DropInto(ctx, ids, domain.OrderTarget(), orders); err != nil {
				return err
			}
		}
		if toManual {
			next := domain.NewMatrixPrefs(prefs.Quadrants, true)
			s.SetMatrixPrefs(next)
			return s.SaveError()
		}
		return nil
	}, func() {
		if toManual {
			e.matrix.Set(domain.NewMatrixPrefs(prefs.Quadrants, true))
		}
	})
}
