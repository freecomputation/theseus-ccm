package quorum

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	ccm "github.com/freecomputation/theseus-ccm"
)

// The private token identifies this particular acquisition, not a machine.
// Local clocks only schedule attempts. Authority always comes from a transaction.
type candidate struct {
	*Client
	token  string
	renew  time.Time
	cursor int
}

func (a *candidate) claim(ctx context.Context, v View) error {
	if v.owner != "" || v.State.Halted() {
		return ErrConflict
	}
	var nonce [16]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		return e
	}
	token := a.cfg.Node + "/" + hex.EncodeToString(nonce[:])
	start := time.Now()
	lease, e := a.grant(ctx)
	if e != nil {
		return e
	}
	e = a.txn(ctx, a.guards(v), []obj{a.put("owner", []byte(token), lease)})
	if e == nil {
		a.token = token
		a.renew = start.Add(time.Duration(a.cfg.TTL) * time.Second / 3)
	}
	return e
}

func (a *candidate) commit(ctx context.Context, v View, next ccm.State) error {
	if a.token == "" || a.token != v.owner {
		return ErrConflict
	}
	if next.ID() != a.id || next.Steps() <= v.State.Steps() || next.Steps()-v.State.Steps() > a.cfg.Budget || v.State.Halted() {
		return ccm.ErrState
	}
	b := next.Snapshot()
	if _, e := v.Program.Restore(b[:]); e != nil {
		return e
	}
	actions := []obj{a.put("state", b[:], "")}
	start := time.Now()
	fresh := false
	if next.Halted() {
		actions = append(actions, obj{"request_delete_range": obj{"key": a.key("owner")}})
	} else if !start.Before(a.renew) {
		lease, e := a.grant(ctx)
		if e != nil {
			return e
		}
		actions = append(actions, a.put("owner", []byte(a.token), lease))
		fresh = true
	}
	if e := a.txn(ctx, a.guards(v), actions); e != nil {
		return e
	}
	if fresh {
		a.renew = start.Add(time.Duration(a.cfg.TTL) * time.Second / 3)
	}
	return nil
}

// One fresh view per attempt, including after ambiguous network failures.
func (a *candidate) round(ctx context.Context, inventory ccm.Inventory) (bool, time.Duration, error) {
	const poll = time.Second
	v, e := a.Read(ctx)
	if e != nil {
		return false, poll, e
	}
	if v.State.Halted() {
		return true, 0, nil
	}
	if v.owner != "" && v.owner != a.token {
		return false, poll, nil
	}
	hosts, e := inventory()
	if e != nil {
		return false, 0, e
	}
	if len(hosts) == 0 {
		return false, poll, nil
	}
	if v.owner == "" {
		return false, 0, a.claim(ctx, v)
	}
	budget := min(a.cfg.Budget, ^uint64(0)-v.State.Steps())
	if budget == 0 {
		return false, 0, ccm.ErrOverflow
	}
	for i := 0; i < len(hosts); i++ {
		index := (a.cursor + i) % len(hosts)
		if hosts[index] == nil {
			return false, 0, ccm.ErrInventory
		}
		next, e := hosts[index](ctx, v.Program, v.State, budget)
		if ctx.Err() != nil {
			return false, 0, ctx.Err()
		}
		if e != nil {
			continue
		}
		// Remote executors cannot choose an alternate state for the quorum.
		want, e := v.Program.Advance(v.State, budget)
		if e != nil {
			return false, 0, e
		}
		if next != want {
			continue
		}
		if e = a.commit(ctx, v, next); e != nil {
			return false, poll, e
		}
		a.cursor = index + 1
		return next.Halted(), time.Duration(a.cfg.Interval) * time.Millisecond, nil
	}
	// Unavailable executors do not renew ownership. A healthy peer may take over.
	return false, poll, nil
}

func (c *Client) Run(ctx context.Context, inventory ccm.Inventory) error {
	if inventory == nil {
		return ccm.ErrInventory
	}
	a := candidate{Client: c}
	for {
		if e := ctx.Err(); e != nil {
			return e
		}
		done, delay, e := a.round(ctx, inventory)
		if e != nil {
			if !errors.Is(e, ErrConflict) && !errors.Is(e, ErrUnavailable) {
				return e
			}
			delay = time.Second
		}
		if done {
			return nil
		}
		if delay > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}
	}
}
