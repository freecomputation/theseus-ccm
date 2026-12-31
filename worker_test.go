package ccm

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestStorage(t *testing.T) {
	dir := t.TempDir()
	program, state := filepath.Join(dir, "program"), filepath.Join(dir, "state")
	put := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(program, trial)
	id := [16]byte{5}
	if _, e := Resume(dir, 1); e == nil {
		t.Fatal("implicit reset")
	}
	if e := Initialize(dir, id); e != nil {
		t.Fatal(e)
	}
	if e := Initialize(dir, id); e == nil {
		t.Fatal("double init")
	}
	p := must(t, trial)
	first, e := Resume(dir, 17)
	if e != nil || first.Steps() != 17 {
		t.Fatal(first, e)
	}
	raw := first.Snapshot()
	f, e := acquire(filepath.Join(dir, "lock"))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = Resume(dir, 2); e == nil {
		t.Fatal("concurrent access")
	}
	f.Close()
	put(program, []byte{7, 0, 0, 0})
	if _, e = Resume(dir, 1); e != ErrState {
		t.Fatal("changed program", e)
	}
	if b, e := os.ReadFile(state); e != nil || !bytes.Equal(b, raw[:]) {
		t.Fatal("state changed")
	}
	put(program, trial)
	for _, bad := range [][]byte{raw[:90], append(raw[:], 0), make([]byte, StateSize)} {
		put(state, bad)
		if _, e = Resume(dir, 1); e != ErrState {
			t.Fatal(e)
		}
		if b, e := os.ReadFile(state); e != nil || !bytes.Equal(b, bad) {
			t.Fatal("overwrote corrupt state")
		}
	}
	put(state, raw[:])
	put(filepath.Join(dir, ".pending-orphan"), raw[:20])
	want, _ := p.Advance(p.Start(id), 5000)
	for i := 0; i < 2; i++ {
		result, e := Resume(dir, 5000)
		if e != nil || result != want {
			t.Fatal(result, e)
		}
	}
}
