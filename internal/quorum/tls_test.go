package quorum

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Exercise the production TLS configuration against temporary test credentials.
func TestAuthenticatedGateway(t *testing.T) {
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	pair := fixture.TLS.Certificates[0]
	fixture.Close()
	pool := x509.NewCertPool()
	leaf, e := x509.ParseCertificate(pair.Certificate[0])
	if e != nil {
		t.Fatal(e)
	}
	pool.AddCert(leaf)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v3/lease/grant" || len(r.TLS.PeerCertificates) != 1 {
			t.Error("unexpected gateway request")
			http.Error(w, "invalid", 400)
			return
		}
		w.Write([]byte(`{"ID":"42","TTL":"5"}`))
	}))
	// The fixture certificate is a server certificate. Request a client
	// certificate here and compare the presented bytes directly.
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{pair}, ClientAuth: tls.RequireAnyClientCert, ClientCAs: pool,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) != 1 || !s.PeerCertificates[0].Equal(leaf) {
				return ErrConfig
			}
			return nil
		}}
	srv.StartTLS()
	defer srv.Close()
	cfg := config()
	cfg.Endpoint = srv.URL
	dir := t.TempDir()
	cfg.Cert = filepath.Join(dir, "test.crt")
	cfg.CA = cfg.Cert
	cfg.Key = filepath.Join(dir, "test.key")
	key, e := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(cfg.Cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf.Raw}), 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(cfg.Key, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0600); e != nil {
		t.Fatal(e)
	}
	c, e := Open(cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer c.http.CloseIdleConnections()
	if id, e := c.grant(context.Background()); e != nil || id != "42" {
		t.Fatal(id, e)
	}
}
