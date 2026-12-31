package ccm

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestRotation(t *testing.T) {
	dir := newRun(t)
	calls := 0
	offline := func(context.Context, Program, State, uint64) (State, error) { return State{}, io.EOF }
	stale := func(_ context.Context, _ Program, s State, _ uint64) (State, error) { return s, nil }
	active := func(ctx context.Context, p Program, s State, n uint64) (State, error) {
		if _, err := Resume(dir, 1); err == nil {
			t.Fatal("publisher lock lost")
		}
		calls++
		return Local(ctx, p, s, n)
	}
	order := 0
	v, e := Run(context.Background(), dir, 1000, func() ([]Executor, error) {
		order++
		if order == 1 {
			return []Executor{offline, active}, nil
		}
		return []Executor{stale, offline, active}, nil
	})
	if e != nil || calls != 5 || v.steps != 4003 || !v.halted {
		t.Fatal(v, e, calls)
	}
	if again, e := Run(context.Background(), dir, 10, func() ([]Executor, error) { t.Fatal("halt dispatched"); return nil, nil }); e != nil || again != v {
		t.Fatal(e)
	}
}

func TestStopAndContinue(t *testing.T) {
	dir := newRun(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	active := func(ctx context.Context, p Program, s State, n uint64) (State, error) {
		v, e := p.Advance(s, n)
		if s.steps > 0 {
			cancel()
		}
		return v, e
	}
	got, e := Run(ctx, dir, 25, func() ([]Executor, error) { return []Executor{active}, nil })
	if !errors.Is(e, context.Canceled) || got.steps != 25 {
		t.Fatal(got, e)
	}
	if end, e := Run(context.Background(), dir, 4000, func() ([]Executor, error) { return []Executor{Local}, nil }); e != nil || end.steps != 4003 {
		t.Fatal(e)
	}
}

func TestEmptyInventory(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v, e := Run(ctx, newRun(t), 10, func() ([]Executor, error) { cancel(); return nil, nil })
	if v.steps != 0 || e != context.Canceled {
		t.Fatal(v, e)
	}
	for _, name := range []string{"", "-v", "bad host", "x;id", "a/b", "name@host"} {
		if _, e := SSH(name, time.Second); e == nil {
			t.Fatal(name)
		}
	}
}

func TestProtocol(t *testing.T) {
	p := must(t, trial)
	start := p.Start([16]byte{42})
	b := request(p, start, 777)
	var reply bytes.Buffer
	if e := ServeSlice(bytes.NewReader(b), &reply); e != nil {
		t.Fatal(e)
	}
	v, e := p.Restore(reply.Bytes()[32:])
	if e != nil || v.steps != 777 {
		t.Fatal(e)
	}
	for _, bad := range [][]byte{nil, b[1:], b[:len(b)-1], append(b, 0), request(p, start, 0), request(p, start, MaxSlice+1), make([]byte, headerSize+MaxProgram+1)} {
		if e := ServeSlice(bytes.NewReader(bad), io.Discard); e == nil {
			t.Fatal("malformed request accepted")
		}
	}
}

// Run the test executable as a disposable process, including inside the VM.
func TestChild(t *testing.T) {
	switch os.Getenv("CCM_CHILD") {
	case "slice":
		if e := ServeSlice(os.Stdin, os.Stdout); e != nil {
			os.Exit(2)
		}
		os.Exit(0)
	case "long":
		os.Stdout.Write(make([]byte, replySize+1))
		os.Exit(0)
	case "stale":
		b, _ := io.ReadAll(os.Stdin)
		b[len(wire)+7]++
		ServeSlice(bytes.NewReader(b), os.Stdout)
		os.Exit(0)
	case "cut":
		m, e := openSession(os.Getenv("CCM_TEST_DIR"))
		if e != nil {
			t.Fatal(e)
		}
		if e = m.recover(); e != nil {
			t.Fatal(e)
		}
		next, e := m.program.Advance(m.state, 123)
		if e != nil {
			t.Fatal(e)
		}
		m.write = func(dir, name string, data []byte) error {
			if name == "state" {
				os.Exit(71)
			}
			return replace(dir, name, data)
		}
		t.Fatal(m.commit(next))
	}
}

func child(t *testing.T, mode string) *exec.Cmd {
	t.Helper()
	path, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	cmd := exec.Command(path, "-test.run=^TestChild$")
	cmd.Env = append(os.Environ(), "CCM_CHILD="+mode)
	return cmd
}
func TestProcessBoundary(t *testing.T) {
	dir := newRun(t)
	input, e := Recover(dir)
	if e != nil {
		t.Fatal(e)
	}
	cmd := child(t, "cut")
	cmd.Env = append(cmd.Env, "CCM_TEST_DIR="+dir)
	if e := cmd.Run(); e == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 71 {
		t.Fatal(e)
	}
	// The journal committed but the child died before refreshing state.
	// A redelivery must compare against the recovered generation.
	if _, e := ResumeIf(dir, input, 123); e != ErrStale {
		t.Fatal("redelivery after crash", e)
	}
	v, e := Recover(dir)
	if e != nil || v.steps != 123 {
		t.Fatal(v, e)
	}
	p := must(t, trial)
	for _, mode := range []string{"long", "stale", "slice"} {
		got, e := exchange(child(t, mode), p, v, 777)
		if mode == "slice" {
			want, _ := p.Advance(v, 777)
			if e != nil || got != want {
				t.Fatal(got, e)
			}
		} else if e == nil {
			t.Fatal(mode)
		}
	}
}

func TestRunOverflow(t *testing.T) {
	dir := newRun(t)
	s := must(t, trial).Start([16]byte{3})
	s.steps = ^uint64(0) - 1
	a := s.Snapshot()
	if e := replace(dir, "state", a[:]); e != nil {
		t.Fatal(e)
	}
	v, e := Run(context.Background(), dir, 3, func() ([]Executor, error) { return []Executor{Local}, nil })
	if e != ErrOverflow || v.steps != ^uint64(0) {
		t.Fatal(v, e)
	}
}

func TestWrongResultCannotCommit(t *testing.T) {
	dir := newRun(t)
	bad := func(_ context.Context, p Program, s State, n uint64) (State, error) {
		v, err := p.Advance(s, n)
		if err != nil {
			t.Fatal(err)
		}
		// A faulty worker can produce a well-formed checkpoint with a valid
		// checksum, the right PC and step count, and a wrong register.
		v.reg[2]++
		raw := v.Snapshot()
		v, err = p.Restore(raw[:])
		if err != nil {
			t.Fatal(err)
		}
		return v, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := Run(ctx, dir, 5000, func() ([]Executor, error) {
		return []Executor{bad, Local}, nil
	})
	if err != nil || !got.Halted() || got.reg[2] != 500500 {
		t.Fatal(got, err)
	}
}
