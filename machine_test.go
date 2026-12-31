package ccm

import (
	"crypto/sha256"
	"encoding/binary"
	"testing"
)

// Sum 1..1000, and xor the running totals.
var trial = []byte{1, 0, 3, 232, 1, 1, 0, 1, 2, 2, 0, 0, 4, 3, 2, 0, 3, 0, 1, 0, 5, 0, 0, 2, 7, 0, 0, 0}

func must(t *testing.T, code []byte) Program {
	t.Helper()
	p, e := Decode(code)
	if e != nil {
		t.Fatal(e)
	}
	return p
}

func TestContinuity(t *testing.T) {
	p := must(t, trial)
	start := p.Start([16]byte{42})
	end, e := p.Advance(start, 5000)
	var x uint64
	for i, sum := uint64(1000), uint64(0); i > 0; i-- {
		sum += i
		x ^= sum
	}
	if e != nil || end.Registers() != [4]uint64{0, 1, 500500, x} || !end.Halted() || end.PC() != 6 || end.Steps() != 4003 || end.ID() != start.ID() {
		t.Fatal(end, e)
	}
	for _, n := range []uint64{1, 2, 3, 7, 31, 255, 3999, 4002, 4003, 99999} {
		s := start
		for !s.Halted() {
			prev := s.Steps()
			v, e := p.Advance(s, n)
			if e != nil || v.Steps() <= prev || v.Steps()-prev > n {
				t.Fatal(n, v, e)
			}
			data := v.Snapshot()
			s, e = p.Restore(data[:])
			if e != nil || s != v {
				t.Fatal(n, e)
			}
		}
		again, e := p.Advance(s, n)
		if e != nil || again != s || s.Snapshot() != end.Snapshot() {
			t.Fatal(n, e)
		}
	}
}

func TestLimits(t *testing.T) {
	code := []byte{1, 0, 0, 1, 3, 1, 0, 0, 6, 0, 0, 0, 5, 0, 0, 3, 7, 0, 0, 0}
	p := must(t, code)
	clear(code)
	s, e := p.Advance(p.Start([16]byte{}), 10)
	if e != nil || s.pc != 3 || s.steps != 3 || s.reg[1] != ^uint64(0) {
		t.Fatal(s, e)
	}
	if _, e = p.Advance(s, 0); e != ErrBudget {
		t.Fatal(e)
	}
	s.steps = ^uint64(0) - 1
	if v, e := p.Advance(s, 2); e != ErrOverflow || v != s {
		t.Fatal(v, e)
	}
	if _, e = p.Advance(State{}, 1); e != ErrState {
		t.Fatal(e)
	}
}
func TestInvalid(t *testing.T) {
	for _, head := range [][]byte{{1}, {9, 0, 0, 0}, {2, 4, 0, 0}, {2, 0, 4, 0}, {3, 0, 1, 1}, {5, 0, 0, 2}, {6, 0, 0, 1}, {7, 1, 0, 0}, make([]byte, MaxProgram)} {
		if _, e := Decode(append(head, 7, 0, 0, 0)); e == nil {
			t.Fatal("accepted malformed code")
		}
	}
	for _, bad := range [][]byte{nil, trial[:8]} {
		if _, e := Decode(bad); e == nil {
			t.Fatal("missing halt")
		}
	}
	p := must(t, trial)
	data := p.Start([16]byte{1}).Snapshot()
	for i := range data {
		if _, e := p.Restore(data[:i]); e == nil {
			t.Fatal(i)
		}
		v := data
		v[i] ^= 1
		if _, e := p.Restore(v[:]); e == nil {
			t.Fatal(i)
		}
	}
	for _, off := range []int{0, 8, 64, 68, 71, 72} {
		v := data
		v[off] = 255
		if off == 71 {
			binary.BigEndian.PutUint32(v[68:], 1)
		}
		sum := sha256.Sum256(v[:104])
		copy(v[104:], sum[:])
		if _, e := p.Restore(v[:]); e == nil {
			t.Fatal(off)
		}
	}
	if _, e := must(t, []byte{7, 0, 0, 0}).Restore(data[:]); e == nil {
		t.Fatal("foreign program")
	}
}
func FuzzMachine(f *testing.F) {
	f.Add(trial, uint16(333))
	f.Add([]byte{7, 0, 0, 0}, uint16(1))
	f.Fuzz(func(t *testing.T, b []byte, n uint16) {
		p, e := Decode(b)
		if e != nil {
			return
		}
		s, e := p.Advance(p.Start([16]byte{}), 1+uint64(n)%512)
		if e != nil {
			t.Fatal(e)
		}
		a := s.Snapshot()
		if v, e := p.Restore(a[:]); e != nil || v != s {
			t.Fatal(e)
		}
	})
}
