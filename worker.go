package ccm

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// A private directory holds one computation. All writers must cooperate.
// The lock is attached to a stable file, never the replaced checkpoint.
func bounded(path string, limit int) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(limit+1)))
}

func publish(dir string, s State) error {
	f, e := os.CreateTemp(dir, ".pending-")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	a := s.Snapshot()
	_, e = f.Write(a[:])
	if e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if e = os.Rename(name, filepath.Join(dir, "state")); e != nil {
		return e
	}
	return syncDir(dir)
}

// Initialize creates the first committed state. It never resets a run.
func Initialize(dir string, id [16]byte) error {
	_, err := transaction(dir, &id, 0)
	return err
}

// Resume commits one slice. On publication errors re-read state before retrying.
func Resume(dir string, budget uint64) (State, error) { return transaction(dir, nil, budget) }

func transaction(dir string, id *[16]byte, budget uint64) (State, error) {
	lock, err := acquire(filepath.Join(dir, "lock"))
	if err != nil {
		return State{}, err
	}
	defer lock.Close()
	code, err := bounded(filepath.Join(dir, "program"), MaxProgram)
	if err != nil {
		return State{}, err
	}
	p, err := Decode(code)
	if err != nil {
		return State{}, err
	}
	path := filepath.Join(dir, "state")
	if id != nil {
		_, err = os.Lstat(path)
		if err == nil {
			return State{}, os.ErrExist
		}
		if !errors.Is(err, os.ErrNotExist) {
			return State{}, err
		}
		start := p.Start(*id)
		return start, publish(dir, start)
	}
	raw, err := bounded(path, StateSize)
	if err != nil {
		return State{}, err
	}
	before, err := p.Restore(raw)
	if err != nil {
		return State{}, err
	}
	next, err := p.Advance(before, budget)
	if err != nil {
		return State{}, err
	}
	if next == before {
		return next, nil
	}
	return next, publish(dir, next)
}
