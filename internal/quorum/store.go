// Package quorum implements optional etcd-backed ownership of a CCM.
// Only the owner key is leased. State and program are durable, independent keys.
package quorum

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	ccm "github.com/freecomputation/theseus-ccm"
)

var (
	ErrConfig      = errors.New("invalid cluster configuration")
	ErrConflict    = errors.New("ownership or revision changed")
	ErrUnavailable = errors.New("replica unavailable")
	ErrRecord      = errors.New("invalid replicated record")
)

type Config struct {
	Endpoint string `json:"endpoint"`
	ID       string `json:"id"`
	Node     string `json:"node"`
	Budget   uint64 `json:"budget"`
	TTL      int    `json:"ttl_seconds"`
	Interval int    `json:"interval_ms"`
	CA       string `json:"ca"`
	Cert     string `json:"cert"`
	Key      string `json:"key"`
}

type Client struct {
	cfg    Config
	id     [16]byte
	http   *http.Client
	prefix string
}

func validNode(node string) bool {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._-"
	return len(node) >= 1 && len(node) <= 64 && strings.Trim(node, alphabet) == ""
}

func validOwner(value []byte) bool {
	node, nonce, _ := strings.Cut(string(value), "/")
	return validNode(node) && len(nonce) == 32 && strings.Trim(nonce, "0123456789abcdef") == ""
}

func Open(cfg Config) (*Client, error) {
	id, e := hex.DecodeString(cfg.ID)
	if e != nil || len(id) != 16 || !validNode(cfg.Node) ||
		cfg.Budget == 0 || cfg.Budget > ccm.MaxSlice || cfg.TTL < 5 || cfg.TTL > 3600 || cfg.Interval < 0 || cfg.Interval > cfg.TTL*250 {
		return nil, ErrConfig
	}
	u, e := url.Parse(cfg.Endpoint)
	if e != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return nil, ErrConfig
	}
	tr := &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second}
	switch u.Scheme {
	case "http":
		if !net.ParseIP(u.Hostname()).IsLoopback() || cfg.CA != "" || cfg.Cert != "" || cfg.Key != "" {
			return nil, ErrConfig
		}
	case "https":
		pem, e := os.ReadFile(cfg.CA)
		if e != nil {
			return nil, e
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, ErrConfig
		}
		pair, e := tls.LoadX509KeyPair(cfg.Cert, cfg.Key)
		if e != nil {
			return nil, e
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: roots, Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12}
	default:
		return nil, ErrConfig
	}
	client := &http.Client{Transport: tr, Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Client{cfg: cfg, id: [16]byte(id), http: client, prefix: "/theseus-ccm/v1/" + hex.EncodeToString(id) + "/"}, nil
}

type obj map[string]any
type kv struct {
	Key   []byte `json:"key"`
	Value []byte `json:"value"`
	Mod   string `json:"mod_revision"`
	Lease string `json:"lease"`
}
type result struct {
	Succeeded bool `json:"succeeded"`
	Responses []struct {
		Range *struct {
			KVs []kv `json:"kvs"`
		} `json:"response_range"`
	} `json:"responses"`
	ID  string `json:"ID"`
	TTL string `json:"TTL"`
}

func (c *Client) post(ctx context.Context, path string, in obj) (result, error) {
	data, e := json.Marshal(in)
	if e != nil {
		return result{}, e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", c.cfg.Endpoint+"/v3/"+path, bytes.NewReader(data))
	if e != nil {
		return result{}, e
	}
	req.Header.Set("Content-Type", "application/json")
	r, e := c.http.Do(req)
	if e != nil {
		return result{}, fmt.Errorf("%w: %v", ErrUnavailable, e)
	}
	defer r.Body.Close()
	const limit = 512 * 1024
	body, e := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if e != nil || r.StatusCode != http.StatusOK {
		if r.StatusCode == http.StatusForbidden || r.StatusCode == http.StatusUnauthorized || r.StatusCode == http.StatusNotFound {
			return result{}, ErrConfig
		}
		return result{}, fmt.Errorf("%w: HTTP %d", ErrUnavailable, r.StatusCode)
	}
	var out result
	if len(body) > limit || json.Unmarshal(body, &out) != nil {
		return result{}, ErrUnavailable
	}
	return out, nil
}

func (c *Client) key(name string) []byte { return []byte(c.prefix + name) }
func (c *Client) mod(name, rev string) obj {
	return obj{"key": c.key(name), "target": "MOD", "result": "EQUAL", "mod_revision": rev}
}
func (c *Client) put(name string, b []byte, lease string) obj {
	op := obj{"key": c.key(name), "value": b}
	if lease != "" {
		op["lease"] = lease
	}
	return obj{"request_put": op}
}
func (c *Client) txn(ctx context.Context, checks, actions []obj) error {
	r, e := c.post(ctx, "kv/txn", obj{"compare": checks, "success": actions})
	if e != nil {
		return e
	}
	if !r.Succeeded {
		return ErrConflict
	}
	if len(r.Responses) != len(actions) {
		return ErrUnavailable
	}
	return nil
}

// Seed is create-only. A supplied snapshot must have the configured identity.
func (c *Client) Seed(ctx context.Context, code, raw []byte) error {
	p, e := ccm.Decode(code)
	if e != nil {
		return e
	}
	s := p.Start(c.id)
	if raw != nil {
		s, e = p.Restore(raw)
		if e != nil || s.ID() != c.id {
			return ccm.ErrState
		}
	}
	a := s.Snapshot()
	return c.txn(ctx, []obj{c.mod("program", "0"), c.mod("state", "0"), c.mod("owner", "0")}, []obj{c.put("program", code, ""), c.put("state", a[:], "")})
}

type View struct {
	Program       ccm.Program
	State         ccm.State
	Revision      string
	programRev    string
	owner         string
	OwnerRevision string
}

func (v View) Owner() string { node, _, _ := strings.Cut(v.owner, "/"); return node }

func positive(s string) bool { n, e := strconv.ParseInt(s, 10, 64); return e == nil && n > 0 }

// Read uses a single non-serializable (linearizable) transaction for all keys.
func (c *Client) Read(ctx context.Context) (View, error) {
	names := [...]string{"program", "state", "owner"}
	var ops []obj
	for _, name := range names {
		ops = append(ops, obj{"request_range": obj{"key": c.key(name)}})
	}
	r, e := c.post(ctx, "kv/txn", obj{"success": ops})
	if e != nil {
		return View{}, e
	}
	if !r.Succeeded || len(r.Responses) != 3 {
		return View{}, ErrRecord
	}
	var keys [3]kv
	for i, response := range r.Responses {
		if response.Range == nil {
			return View{}, ErrRecord
		}
		list := response.Range.KVs
		if i == 2 && len(list) == 0 {
			continue
		}
		if len(list) != 1 || !positive(list[0].Mod) || !bytes.Equal(list[0].Key, c.key(names[i])) {
			return View{}, ErrRecord
		}
		keys[i] = list[0]
		if i == 2 {
			if !positive(keys[i].Lease) || !validOwner(keys[i].Value) {
				return View{}, ErrRecord
			}
		} else if keys[i].Lease != "" && keys[i].Lease != "0" {
			return View{}, ErrRecord
		}
	}
	p, e := ccm.Decode(keys[0].Value)
	if e != nil {
		return View{}, e
	}
	s, e := p.Restore(keys[1].Value)
	if e != nil || s.ID() != c.id {
		return View{}, ccm.ErrState
	}
	if s.Halted() && keys[2].Mod != "" {
		return View{}, ErrRecord
	}
	return View{Program: p, State: s, Revision: keys[1].Mod, programRev: keys[0].Mod, owner: string(keys[2].Value), OwnerRevision: keys[2].Mod}, nil
}

func (c *Client) grant(ctx context.Context) (string, error) {
	r, e := c.post(ctx, "lease/grant", obj{"TTL": strconv.Itoa(c.cfg.TTL)})
	if e != nil {
		return "", e
	}
	if !positive(r.ID) || !positive(r.TTL) {
		return "", ErrRecord
	}
	return r.ID, nil
}

func (c *Client) guards(v View) []obj {
	checks := []obj{c.mod("state", v.Revision), c.mod("program", v.programRev)}
	if v.owner == "" {
		return append(checks, c.mod("owner", "0"))
	}
	return append(checks, c.mod("owner", v.OwnerRevision), obj{"key": c.key("owner"), "target": "VALUE", "result": "EQUAL", "value": []byte(v.owner)})
}
