// Package ccm implements the deterministic machine for theseus-ccm.
// A Program is immutable. Each Advance returns a new value, never a partial update.
package ccm

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

const (
	MaxProgram = 4 * 65536
	StateSize  = 136
	magic      = "TCCM0001"
)

type Opcode byte

const (
	Set Opcode = iota + 1
	Add
	Sub
	Xor
	JumpNZ
	Yield
	Halt
)

type Program struct {
	code   []byte
	digest [32]byte
}

type State struct {
	id     [16]byte
	digest [32]byte
	steps  uint64
	pc     uint32
	halted bool
	reg    [4]uint64
}

func (s State) ID() [16]byte         { return s.id }
func (s State) PC() uint32           { return s.pc }
func (s State) Steps() uint64        { return s.steps }
func (s State) Halted() bool         { return s.halted }
func (s State) Registers() [4]uint64 { return s.reg }

var (
	ErrProgram  = errors.New("invalid instruction stream")
	ErrState    = errors.New("invalid or incompatible checkpoint")
	ErrBudget   = errors.New("budget must be positive")
	ErrOverflow = errors.New("instruction counter exhausted")
)

func Decode(code []byte) (Program, error) {
	if len(code) == 0 || len(code) > MaxProgram || len(code)%4 != 0 || Opcode(code[len(code)-4]) != Halt {
		return Program{}, ErrProgram
	}
	for i := 0; i < len(code); i += 4 {
		a, b, c := code[i+1], code[i+2], code[i+3]
		if a >= 4 {
			return Program{}, ErrProgram
		}
		switch Opcode(code[i]) {
		case Set:
		case Add, Sub, Xor:
			if b >= 4 || c != 0 {
				return Program{}, ErrProgram
			}
		case JumpNZ:
			if int(binary.BigEndian.Uint16(code[i+2:])) >= len(code)/4 {
				return Program{}, ErrProgram
			}
		case Yield, Halt:
			if a|b|c != 0 {
				return Program{}, ErrProgram
			}
		default:
			return Program{}, ErrProgram
		}
	}
	return Program{append([]byte(nil), code...), sha256.Sum256(code)}, nil
}

func (p Program) Start(id [16]byte) State { return State{id: id, digest: p.digest} }

func (p Program) valid(s State) bool {
	return p.digest == s.digest && s.pc < uint32(len(p.code)/4) &&
		(!s.halted || (s.steps > 0 && Opcode(p.code[s.pc*4]) == Halt)) &&
		(s.steps != 0 || s == p.Start(s.id))
}

// Advance stops on yield, halt or budget exhaustion. Halt is idempotent.
func (p Program) Advance(s State, budget uint64) (State, error) {
	if !p.valid(s) {
		return s, ErrState
	}
	if budget == 0 {
		return s, ErrBudget
	}
	original := s
	for ; budget > 0 && !s.halted; budget-- {
		if s.steps == ^uint64(0) {
			return original, ErrOverflow
		}
		inst := p.code[s.pc*4:][:4]
		a, b := inst[1], inst[2]
		imm := binary.BigEndian.Uint16(inst[2:])
		s.steps++
		next := s.pc + 1
		switch Opcode(inst[0]) {
		case Set:
			s.reg[a] = uint64(imm)
		case Add:
			s.reg[a] += s.reg[b]
		case Sub:
			s.reg[a] -= s.reg[b]
		case Xor:
			s.reg[a] ^= s.reg[b]
		case JumpNZ:
			if s.reg[a] != 0 {
				next = uint32(imm)
			}
		case Yield:
			s.pc = next
			return s, nil
		case Halt:
			s.halted = true
			return s, nil
		}
		s.pc = next
	}
	return s, nil
}

// Snapshot is a canonical, host-independent representation. The trailing
// checksum detects accidents, not adversarial modifications.
func (s State) Snapshot() [StateSize]byte {
	var out [StateSize]byte
	copy(out[:8], magic)
	copy(out[8:40], s.digest[:])
	copy(out[40:56], s.id[:])
	binary.BigEndian.PutUint64(out[56:], s.steps)
	binary.BigEndian.PutUint32(out[64:], s.pc)
	if s.halted {
		out[71] = 1
	}
	for i, v := range s.reg {
		binary.BigEndian.PutUint64(out[72+8*i:], v)
	}
	sum := sha256.Sum256(out[:104])
	copy(out[104:], sum[:])
	return out
}

func (p Program) Restore(data []byte) (State, error) {
	if len(data) != StateSize || string(data[:8]) != magic ||
		sha256.Sum256(data[:104]) != [32]byte(data[104:]) || binary.BigEndian.Uint32(data[68:]) > 1 {
		return State{}, ErrState
	}
	s := State{steps: binary.BigEndian.Uint64(data[56:]), pc: binary.BigEndian.Uint32(data[64:]), halted: data[71] == 1}
	copy(s.digest[:], data[8:40])
	copy(s.id[:], data[40:56])
	for i := range s.reg {
		s.reg[i] = binary.BigEndian.Uint64(data[72+8*i:])
	}
	if !p.valid(s) {
		return State{}, ErrState
	}
	return s, nil
}
