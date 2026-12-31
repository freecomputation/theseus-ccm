package ccm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os/exec"
	"strings"
	"time"
)

const wire = "TCCMW001"
const headerSize = len(wire) + 8 + StateSize
const replySize = sha256.Size + StateSize

var ErrProtocol = errors.New("invalid worker frame")

func request(p Program, s State, n uint64) []byte {
	a := s.Snapshot()
	b := make([]byte, 0, headerSize+len(p.code))
	b = append(b, wire...)
	b = binary.BigEndian.AppendUint64(b, n)
	b = append(b, a[:]...)
	return append(b, p.code...)
}

// ServeSlice consumes one bounded request through EOF and produces one reply.
// It does no filesystem I/O and opens no listener.
func ServeSlice(in io.Reader, out io.Writer) error {
	b, e := io.ReadAll(io.LimitReader(in, int64(headerSize+MaxProgram+1)))
	if e != nil {
		return e
	}
	if len(b) < headerSize || len(b) > headerSize+MaxProgram || string(b[:len(wire)]) != wire {
		return ErrProtocol
	}
	n := binary.BigEndian.Uint64(b[len(wire):])
	if n == 0 || n > MaxSlice {
		return ErrBudget
	}
	p, e := Decode(b[headerSize:])
	if e != nil {
		return e
	}
	s, e := p.Restore(b[len(wire)+8 : headerSize])
	if e != nil {
		return e
	}
	v, e := p.Advance(s, n)
	if e != nil {
		return e
	}
	key := sha256.Sum256(b)
	a := v.Snapshot()
	written, e := out.Write(append(key[:], a[:]...))
	if e == nil && written != replySize {
		return io.ErrShortWrite
	}
	return e
}

type reply struct{ bytes.Buffer }

func (r *reply) Write(b []byte) (int, error) {
	if len(b) > replySize-r.Len() {
		return 0, ErrProtocol
	}
	return r.Buffer.Write(b)
}

func exchange(cmd *exec.Cmd, p Program, s State, n uint64) (State, error) {
	b := request(p, s, n)
	var r reply
	cmd.Stdin = bytes.NewReader(b)
	// Hide bytes.Buffer.ReadFrom so os/exec cannot bypass the output cap.
	cmd.Stdout = struct{ io.Writer }{&r}
	cmd.WaitDelay = time.Second
	if e := cmd.Run(); e != nil {
		return State{}, e
	}
	if r.Len() != replySize || [sha256.Size]byte(r.Bytes()[:sha256.Size]) != sha256.Sum256(b) {
		return State{}, ErrProtocol
	}
	return p.Restore(r.Bytes()[sha256.Size:])
}

// SSH accepts only simple host aliases from an operator-controlled inventory.
// User, port, identity and pinned host keys belong in the local SSH setup.
func SSH(alias string, timeout time.Duration) (Executor, error) {
	if timeout <= 0 || len(alias) == 0 || len(alias) > 253 || alias[0] == '-' || strings.Trim(alias, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789.-_") != "" {
		return nil, ErrInventory
	}
	return func(ctx context.Context, p Program, s State, n uint64) (State, error) {
		child, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(child, "ssh", "-T", "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oClearAllForwardings=yes", "-oForwardAgent=no", "-oForwardX11=no", "-oControlMaster=no", "-oControlPath=none", alias, "theseus-ccm", "slice")
		return exchange(cmd, p, s, n)
	}, nil
}
