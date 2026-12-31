package ccm_test

import (
	"crypto/sha256"
	"encoding/binary"
	"testing"

	ccm "github.com/freecomputation/theseus-ccm"
)

// Each word has a literal meaning here. The oracle shares neither the
// decoder nor the opcode constants with the implementation under test.
type reference struct {
	Magic   [8]byte
	Program [32]byte
	ID      [16]byte
	Steps   uint64
	PC      uint32
	Halted  uint32
	Reg     [4]uint64
}

// Encode fields in declaration order, independently of Snapshot's offsets.
func (s reference) snapshot() [136]byte {
	var out [136]byte
	if n, err := binary.Encode(out[:], binary.BigEndian, s); n != 104 || err != nil {
		panic("invalid reference layout")
	}
	sum := sha256.Sum256(out[:104])
	copy(out[104:], sum[:])
	return out
}

func (s *reference) run(code [4]uint32, budget uint64) {
	for ; budget > 0 && s.Halted == 0; budget-- {
		op := code[s.PC]
		s.Steps++
		s.PC++
		switch op {
		case 0x0100ffff:
			s.Reg[0] = 65535
		case 0x01010001:
			s.Reg[1] = 1
		case 0x02000000:
			s.Reg[0] *= 2
		case 0x02020100:
			s.Reg[2] += s.Reg[1]
		case 0x03020100:
			s.Reg[2] -= s.Reg[1]
		case 0x04030200:
			s.Reg[3] ^= s.Reg[2]
		case 0x05000000:
			if s.Reg[0] != 0 {
				s.PC = 0
			}
		case 0x05010003:
			if s.Reg[1] != 0 {
				s.PC = 3
			}
		case 0x06000000:
			return
		case 0x07000000:
			s.PC--
			s.Halted = 1
		default:
			panic("word outside the test alphabet")
		}
	}
}

// Visit every ordered partition of eight units of requested budget.
// Shared prefixes are checked once. A yield discards unused budget.
func TestEveryCut(t *testing.T) {
	words := [...]uint32{
		0x0100ffff, 0x01010001, 0x02000000, 0x02020100, 0x03020100,
		0x04030200, 0x05000000, 0x05010003, 0x06000000, 0x07000000,
	}
	const n = len(words)
	schedules, cuts := 0, 0
	for i := range n * n * n {
		code := [4]uint32{words[i%n], words[i/n%n], words[i/n/n], 0x07000000}
		var raw [16]byte
		for j, op := range code {
			binary.BigEndian.PutUint32(raw[4*j:], op)
		}
		p, err := ccm.Decode(raw[:])
		if err != nil {
			t.Fatal(code, err)
		}
		id := [16]byte{byte(i >> 8), byte(i)}
		var visit func(ccm.State, reference, uint64)
		visit = func(s ccm.State, ref reference, left uint64) {
			if left == 0 {
				schedules++
				return
			}
			for budget := uint64(1); budget <= left; budget++ {
				want := ref
				want.run(code, budget)
				got, err := p.Advance(s, budget)
				snapshot := got.Snapshot()
				if err != nil || snapshot != want.snapshot() {
					t.Fatalf("%08x at %d budget %d: got %x (%v), want %x",
						code, ref.Steps, budget, snapshot, err, want.snapshot())
				}
				next, err := p.Restore(snapshot[:])
				if err != nil || next != got {
					t.Fatalf("%08x checkpoint %x: %v", code, snapshot, err)
				}
				cuts++
				visit(next, want, left-budget)
			}
		}
		start := reference{Magic: [8]byte([]byte("TCCM0001")), Program: sha256.Sum256(raw[:]), ID: id}
		visit(p.Start(id), start, 8)
	}
	if schedules != 128000 || cuts != 255000 {
		t.Fatal("incomplete enumeration", schedules, cuts)
	}
	t.Logf("%d schedules, %d checkpoint comparisons", schedules, cuts)
}
