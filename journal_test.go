package ccm

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func newRun(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if e := os.WriteFile(filepath.Join(dir, "program"), trial, 0600); e != nil {
		t.Fatal(e)
	}
	if e := Initialize(dir, [16]byte{9}); e != nil {
		t.Fatal(e)
	}
	return dir
}

func TestPublicationFailures(t *testing.T) {
	fault := errors.New("interrupted")
	for _, file := range []string{"journal", "state"} {
		for _, post := range []bool{false, true} {
			dir := newRun(t)
			prev, e := Resume(dir, 11)
			if e != nil {
				t.Fatal(e)
			}
			m, e := openSession(dir)
			if e != nil {
				t.Fatal(e)
			}
			if e = m.recover(); e != nil {
				t.Fatal(e)
			}
			next, e := m.program.Advance(prev, 13)
			if e != nil {
				t.Fatal(e)
			}
			m.write = func(d, name string, b []byte) error {
				if name == file && !post {
					return fault
				}
				if e := replace(d, name, b); e != nil {
					return e
				}
				if name == file {
					return fault
				}
				return nil
			}
			if e = m.commit(next); e != fault {
				t.Fatal(e)
			}
			m.lock.Close()
			want := next
			if file == "journal" && !post {
				want = prev
			}
			for i := 0; i < 3; i++ {
				got, e := Recover(dir)
				if e != nil || got != want {
					t.Fatal(file, post, got, e)
				}
			}
			// Redeliver at every cut. Only the pre-commit cut needs work.
			got, e := ResumeIf(dir, prev, 13)
			if want == prev {
				if e != nil || got != next {
					t.Fatal(file, post, "retry", e)
				}
			} else if e != ErrStale {
				t.Fatal(file, post, "duplicate", e)
			}
			if v, e := Resume(dir, 1); e != nil || v.steps != next.steps+1 {
				t.Fatal(v, e)
			}
		}
	}
}

func TestRejectJournalDamage(t *testing.T) {
	dir := newRun(t)
	if _, e := Resume(dir, 20); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "journal")
	good, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range [][]byte{good[1:], append(good, 1), append([]byte{}, good[StateSize:]...), append(append([]byte{}, good[StateSize:]...), good[:StateSize]...)} {
		if e = os.WriteFile(path, v, 0600); e != nil {
			t.Fatal(e)
		}
		if _, e = Recover(dir); e != ErrState {
			t.Fatal(e)
		}
	}
	if e = os.WriteFile(path, good, 0600); e != nil {
		t.Fatal(e)
	}
	other := must(t, trial).Start([16]byte{2}).Snapshot()
	if e = os.WriteFile(filepath.Join(dir, "state"), other[:], 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = Recover(dir); e != ErrState {
		t.Fatal(e)
	}
	if e = os.Remove(filepath.Join(dir, "state")); e != nil {
		t.Fatal(e)
	}
	if e = Initialize(dir, [16]byte{}); !errors.Is(e, os.ErrExist) {
		t.Fatal(e)
	}
}

func TestResumeIf(t *testing.T) {
	dir := newRun(t)
	first, err := Resume(dir, 11)
	if err != nil {
		t.Fatal(err)
	}
	stale := first
	stale.reg[3]++
	if _, err := ResumeIf(dir, stale, 2); err != ErrStale {
		t.Fatal("same count, different state", err)
	}
	if _, err := ResumeIf(dir, first, 0); err != ErrBudget {
		t.Fatal(err)
	}
	next, err := ResumeIf(dir, first, 2)
	if err != nil || next.Steps() != 13 {
		t.Fatal(next, err)
	}
	if _, err := ResumeIf(dir, first, 2); err != ErrStale {
		t.Fatal("duplicate", err)
	}
	if saved, err := Recover(dir); err != nil || saved != next {
		t.Fatal("stale request advanced state", err)
	}
}
