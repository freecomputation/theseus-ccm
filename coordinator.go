package ccm

import (
	"context"
	"errors"
	"time"
)

// Executor computes one candidate. Only the coordinator may commit it.
// Implementations must honor cancellation and return the exact Advance result.
type Executor func(context.Context, Program, State, uint64) (State, error)

// Inventory returns the currently authorized executors in stable order.
// An empty inventory pauses execution. A configuration error stops the run.
type Inventory func() ([]Executor, error)

const MaxSlice = 10000000

var ErrInventory = errors.New("invalid worker inventory")

// Local is the in-process executor. Cancellation discards the bounded slice.
func Local(ctx context.Context, p Program, s State, n uint64) (State, error) {
	if err := ctx.Err(); err != nil {
		return State{}, err
	}
	return p.Advance(s, n)
}

// Run keeps one exclusive publisher and rotates execution after each slice.
// Worker failures are retried from the same committed state. Storage errors
// stop the publisher immediately because the publication outcome can be unknown.
func Run(ctx context.Context, dir string, budget uint64, inventory Inventory) (State, error) {
	if budget == 0 || budget > MaxSlice {
		return State{}, ErrBudget
	}
	if inventory == nil {
		return State{}, ErrInventory
	}
	m, e := openSession(dir)
	if e != nil {
		return State{}, e
	}
	defer m.lock.Close()
	if e = m.recover(); e != nil {
		return State{}, e
	}
	cursor := 0
	delay := time.Second
	for !m.state.halted {
		if e = ctx.Err(); e != nil {
			return m.state, e
		}
		// A remote process cannot report Go's typed overflow error. Bound
		// the last slice here so exhaustion never becomes an endless retry.
		left := ^uint64(0) - m.state.steps
		if left == 0 {
			return m.state, ErrOverflow
		}
		n := min(budget, left)
		hosts, e := inventory()
		if e != nil {
			return m.state, e
		}
		progress := false
		for i := 0; i < len(hosts); i++ {
			if e = ctx.Err(); e != nil {
				return m.state, e
			}
			index := (cursor + i) % len(hosts)
			if hosts[index] == nil {
				return m.state, ErrInventory
			}
			next, err := hosts[index](ctx, m.program, m.state, n)
			if e = ctx.Err(); e != nil {
				return m.state, e
			}
			if errors.Is(err, ErrOverflow) {
				return m.state, err
			}
			if err != nil || !m.accept(next, n) {
				continue
			}
			if e = m.commit(next); e != nil {
				return State{}, e
			}
			cursor = index + 1
			delay = time.Second
			progress = true
			break
		}
		if !progress {
			select {
			case <-ctx.Done():
				return m.state, ctx.Err()
			case <-time.After(delay):
			}
			delay = min(delay*2, 30*time.Second)
		}
	}
	return m.state, nil
}

// Structural checks for trusted workers. A shorter slice must end in YIELD
// or HALT. These checks cannot prove correct arithmetic on a hostile peer.
func (m *session) accept(v State, n uint64) bool {
	if !m.program.valid(v) || v.id != m.state.id || v.steps <= m.state.steps {
		return false
	}
	delta := v.steps - m.state.steps
	return delta <= n && (v.halted || delta == n || (v.pc > 0 && Opcode(m.program.code[4*(v.pc-1)]) == Yield))
}
