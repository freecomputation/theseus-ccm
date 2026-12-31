package ccm

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

func bounded(path string, limit int) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, int64(limit+1)))
}

// replace stages a whole record in the destination directory.
func replace(dir, base string, data []byte) error {
	f, e := os.CreateTemp(dir, ".pending-")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if e = os.Rename(name, filepath.Join(dir, base)); e != nil {
		return e
	}
	return syncDir(dir)
}

type writer func(string, string, []byte) error

// A session holds the stable lock for the entire lifetime of a coordinator.
type session struct {
	dir     string
	lock    *os.File
	program Program
	state   State
	write   writer
}

func openSession(dir string) (*session, error) {
	lock, err := acquire(filepath.Join(dir, "lock"))
	if err != nil {
		return nil, err
	}
	code, err := bounded(filepath.Join(dir, "program"), MaxProgram)
	if err != nil {
		lock.Close()
		return nil, err
	}
	p, err := Decode(code)
	if err != nil {
		lock.Close()
		return nil, err
	}
	return &session{dir: dir, lock: lock, program: p, write: replace}, nil
}

// Initialize creates an initial generation and never replaces a prior run.
func Initialize(dir string, id [16]byte) error {
	m, e := openSession(dir)
	if e != nil {
		return e
	}
	defer m.lock.Close()
	for _, base := range []string{"state", "journal"} {
		_, e = os.Lstat(filepath.Join(dir, base))
		if e == nil {
			return os.ErrExist
		}
		if !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	a := m.program.Start(id).Snapshot()
	return m.write(dir, "state", a[:])
}

// The journal is a pair of complete snapshots. Publishing the pair commits
// the transition. Publishing state refreshes the portable export.
func (m *session) commit(next State) error {
	if next == m.state {
		return nil
	}
	if !m.program.valid(next) || next.id != m.state.id || next.steps <= m.state.steps || m.state.halted {
		return ErrState
	}
	before, after := m.state.Snapshot(), next.Snapshot()
	if e := m.write(m.dir, "journal", append(before[:], after[:]...)); e != nil {
		return e
	}
	if e := m.write(m.dir, "state", after[:]); e != nil {
		return e
	}
	m.state = next
	return nil
}

func (m *session) recover() error {
	raw, e := bounded(filepath.Join(m.dir, "state"), StateSize)
	if e != nil {
		return e
	}
	current, e := m.program.Restore(raw)
	if e != nil {
		return e
	}
	pair, e := bounded(filepath.Join(m.dir, "journal"), 2*StateSize)
	if errors.Is(e, os.ErrNotExist) {
		m.state = current
		return nil
	}
	if e != nil {
		return e
	}
	if len(pair) != 2*StateSize {
		return ErrState
	}
	before, e := m.program.Restore(pair[:StateSize])
	if e != nil {
		return e
	}
	after, e := m.program.Restore(pair[StateSize:])
	if e != nil {
		return e
	}
	if before.id != after.id || before.halted || before.steps >= after.steps {
		return ErrState
	}
	switch current {
	case before:
		if e = m.write(m.dir, "state", pair[StateSize:]); e != nil {
			return e
		}
	case after:
	default:
		return ErrState
	}
	m.state = after
	return nil
}

// Recover completes a committed publication without executing an instruction.
func Recover(dir string) (State, error) {
	m, e := openSession(dir)
	if e != nil {
		return State{}, e
	}
	defer m.lock.Close()
	if e = m.recover(); e != nil {
		return State{}, e
	}
	return m.state, nil
}

// Resume recovers any committed generation and executes one additional slice.
func Resume(dir string, budget uint64) (State, error) {
	return resume(dir, budget, nil)
}

// ErrStale means the recovered checkpoint differs from the scheduled input.
var ErrStale = errors.New("checkpoint changed")

// ResumeIf executes one slice only if expected is still the current checkpoint.
// Retain the same expected state across retries, including after a lost reply.
// Recovery, comparison and publication share the directory lock.
func ResumeIf(dir string, expected State, budget uint64) (State, error) {
	return resume(dir, budget, &expected)
}

func resume(dir string, budget uint64, expected *State) (State, error) {
	if budget == 0 {
		return State{}, ErrBudget
	}
	m, e := openSession(dir)
	if e != nil {
		return State{}, e
	}
	defer m.lock.Close()
	if e = m.recover(); e != nil {
		return State{}, e
	}
	if expected != nil && m.state != *expected {
		return State{}, ErrStale
	}
	next, e := m.program.Advance(m.state, budget)
	if e != nil {
		return State{}, e
	}
	if e = m.commit(next); e != nil {
		return State{}, e
	}
	return next, nil
}
