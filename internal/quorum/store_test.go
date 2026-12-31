package quorum

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	ccm "github.com/freecomputation/theseus-ccm"
)

func config() Config {
	return Config{ID: "00112233445566778899aabbccddeeff", Node: "alpha", Budget: 5, TTL: 5, Endpoint: "http://127.0.0.1:2379"}
}
func TestConfiguration(t *testing.T) {
	for _, endpoint := range []string{"http://example.org", "http://localhost:2379", "https://example.org", "http://user@127.0.0.1:2379", "http://127.0.0.1:2379/anything", "file:///data"} {
		cfg := config()
		cfg.Endpoint = endpoint
		if _, e := Open(cfg); e == nil {
			t.Fatal(endpoint)
		}
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.ID = "bad" }, func(c *Config) { c.Node = "a/b" }, func(c *Config) { c.Budget = 0 },
		func(c *Config) { c.Budget = ccm.MaxSlice + 1 }, func(c *Config) { c.TTL = 4 }, func(c *Config) { c.Interval = 2000 },
	} {
		cfg := config()
		change(&cfg)
		if _, e := Open(cfg); e == nil {
			t.Fatal(cfg)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestFailClosed(t *testing.T) {
	c, e := Open(config())
	if e != nil {
		t.Fatal(e)
	}
	for _, s := range []string{"", "{}", "null", `{"succeeded":true,"responses":[{},{},{}]}`, strings.Repeat("x", 524289)} {
		c.http.Transport = transport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(s))}, nil
		})
		if _, e := c.Read(context.Background()); e == nil {
			t.Fatal("accepted bad response")
		}
	}
}

func TestRecordShape(t *testing.T) {
	c, err := Open(config())
	if err != nil {
		t.Fatal(err)
	}
	code := []byte{7, 0, 0, 0}
	p, err := ccm.Decode(code)
	if err != nil {
		t.Fatal(err)
	}
	begin := p.Start(c.id)
	end, err := p.Advance(begin, 1)
	if err != nil {
		t.Fatal(err)
	}
	start, stop := begin.Snapshot(), end.Snapshot()
	good := [3]kv{
		{Key: c.key("program"), Value: code, Mod: "1"},
		{Key: c.key("state"), Value: start[:], Mod: "1"},
		{Key: c.key("owner"), Value: []byte("n1/" + strings.Repeat("a", 32)), Mod: "2", Lease: "9"},
	}
	read := func(keys [3]kv, extra bool) error {
		var replies []obj
		for _, key := range keys {
			replies = append(replies, obj{"response_range": obj{"kvs": []kv{key}}})
		}
		body, err := json.Marshal(obj{"succeeded": true, "responses": replies})
		if err != nil {
			t.Fatal(err)
		}
		if extra {
			body = append(body, strings.Repeat(" ", 512*1024-len(body))...)
			body = append(body, 'x')
		}
		c.http.Transport = transport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}, nil
		})
		_, err = c.Read(context.Background())
		return err
	}
	if err := read(good, false); err != nil {
		t.Fatal(err)
	}
	if err := read(good, true); !errors.Is(err, ErrUnavailable) {
		t.Fatal("accepted a valid prefix of an oversized response", err)
	}
	for name, change := range map[string]func(*[3]kv){
		"wrong key":    func(k *[3]kv) { k[1].Key = c.key("other") },
		"leased state": func(k *[3]kv) { k[1].Lease = "9" },
		"bad lease":    func(k *[3]kv) { k[2].Lease = "junk" },
		"empty node":   func(k *[3]kv) { k[2].Value = k[2].Value[2:] },
		"short nonce":  func(k *[3]kv) { k[2].Value = []byte("n1/b") },
		"bad nonce":    func(k *[3]kv) { k[2].Value = []byte("n1/" + strings.Repeat("z", 32)) },
		"owned halt":   func(k *[3]kv) { k[1].Value = stop[:] },
	} {
		keys := good
		change(&keys)
		if err := read(keys, false); err != ErrRecord {
			t.Fatal(name, err)
		}
	}
}

func testEtcd(t *testing.T) Config {
	t.Helper()
	path := os.Getenv("ETCD")
	if path == "" {
		t.Skip("set ETCD to a local etcd executable to run the real fencing test")
	}
	port := func() net.Listener {
		l, e := net.Listen("tcp", "127.0.0.1:0")
		if e != nil {
			t.Fatal(e)
		}
		return l
	}
	a, b := port(), port()
	cfg := config()
	cfg.Endpoint = "http://" + a.Addr().String()
	peer := "http://" + b.Addr().String()
	a.Close()
	b.Close()
	cmd := exec.Command(path, "--name=trial", "--data-dir="+t.TempDir(), "--log-level=error",
		"--listen-client-urls="+cfg.Endpoint, "--advertise-client-urls="+cfg.Endpoint,
		"--listen-peer-urls="+peer, "--initial-advertise-peer-urls="+peer, "--initial-cluster=trial="+peer)
	cmd.Stderr = os.Stderr
	if e := cmd.Start(); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	return cfg
}

func TestRealFencing(t *testing.T) {
	cfg := testEtcd(t)
	ctx, stop := context.WithTimeout(context.Background(), 35*time.Second)
	defer stop()
	fresh := func() *candidate {
		c, e := Open(cfg)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(c.http.CloseIdleConnections)
		return &candidate{Client: c}
	}
	a, b := fresh(), fresh() // same label, independent ownership tokens
	code := []byte{1, 0, 0, 10, 1, 1, 0, 1, 3, 0, 1, 0, 5, 0, 0, 2, 7, 0, 0, 0}
	for {
		e := a.Seed(ctx, code, nil)
		if e == nil {
			break
		}
		if !errors.Is(e, ErrUnavailable) || ctx.Err() != nil {
			t.Fatal(e)
		}
		time.Sleep(80 * time.Millisecond)
	}
	if e := b.Seed(ctx, code, nil); e != ErrConflict {
		t.Fatal("reset", e)
	}
	read := func() View {
		v, e := a.Read(ctx)
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	initial := read()
	type attempt struct {
		c *candidate
		e error
	}
	ch := make(chan attempt, 2)
	for _, n := range []*candidate{a, b} {
		go func() { ch <- attempt{n, n.claim(ctx, initial)} }()
	}
	x, y := <-ch, <-ch
	if x.e != nil {
		x, y = y, x
	}
	if x.e != nil || y.e != ErrConflict {
		t.Fatal(x.e, y.e)
	}
	old, newcomer := x.c, y.c
	prior := read()
	next, e := prior.Program.Advance(prior.State, cfg.Budget)
	if e != nil {
		t.Fatal(e)
	}
	for read().owner != "" {
		time.Sleep(100 * time.Millisecond)
	}
	if e = newcomer.claim(ctx, read()); e != nil {
		t.Fatal(e)
	}
	current := read()
	if current.Revision != prior.Revision || current.owner == prior.owner {
		t.Fatal("wrong takeover")
	}
	if e = old.commit(ctx, prior, next); e != ErrConflict {
		t.Fatal("stale owner committed", e)
	}
	// Drop an actual successful HTTP response. The next read must observe
	// the committed generation, and resubmission must fail the revision check.
	base := newcomer.http.Transport
	newcomer.http.Transport = transport(func(req *http.Request) (*http.Response, error) {
		r, e := base.RoundTrip(req)
		if e != nil {
			return nil, e
		}
		r.Body.Close()
		return nil, fmt.Errorf("lost response")
	})
	e = newcomer.commit(ctx, current, next)
	newcomer.http.Transport = base
	if !errors.Is(e, ErrUnavailable) || read().State != next {
		t.Fatal("lost response", e)
	}
	if e = newcomer.commit(ctx, current, next); e != ErrConflict {
		t.Fatal("replayed", e)
	}
	newcomer.renew = time.Time{}
	wrong := func(ctx context.Context, p ccm.Program, s ccm.State, n uint64) (ccm.State, error) {
		return p.Advance(s, 1)
	}
	inv := func() ([]ccm.Executor, error) { return []ccm.Executor{wrong, ccm.Local}, nil }
	if _, _, e := newcomer.round(ctx, inv); e != nil {
		t.Fatal(e)
	}
	if v := read(); v.State.Steps() != 10 || v.OwnerRevision == current.OwnerRevision {
		t.Fatal("renewal or verification failed")
	}
	for i := 0; i < 5; i++ {
		done, _, err := newcomer.round(ctx, inv)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			break
		}
	}
	if v := read(); !v.State.Halted() || v.State.Steps() != 23 || v.owner != "" {
		t.Fatal("halt did not release owner")
	}
}
