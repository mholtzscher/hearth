//go:build integration

// Package bloodtest runs native adapters against synthetic HTTPS providers.
package bloodtest

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const (
	headerTimeout   = 5 * time.Second
	maxConnectBytes = 8192
	serverSerial    = 2
)

// Provider terminates CONNECT locally. The handler sees TLS, protocol and remote address.
type Provider struct {
	ProxyURL string
	CAFile   string
	close    func()
	accepted atomic.Int64
	rejected atomic.Int64
}

// NewProvider accepts only host:443 and issues a fresh certificate for host.
func NewProvider(t *testing.T, host string, handler http.Handler) *Provider {
	t.Helper()
	if host != "api.whatsapp.com" && host != "dataservice.accuweather.com" && host != "discord.com" {
		t.Fatal("unsupported synthetic provider")
	}
	p := &Provider{CAFile: filepath.Join(t.TempDir(), "ca.pem")}
	cert := certificate(t, host, p.CAFile)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.TLS.ServerName != host || (r.Host != host && r.Host != host+":443") {
			http.Error(w, "unexpected authority", http.StatusMisdirectedRequest)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	p.ProxyURL = "http://" + server.Listener.Addr().String()
	server.Listener = &connectListener{Listener: server.Listener, target: host + ":443", provider: p}
	server.EnableHTTP2 = true
	server.TLS = &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
		NextProtos:   []string{"h2", "http/1.1"},
	}
	server.Config.ReadHeaderTimeout = headerTimeout
	server.StartTLS()
	p.close = server.Close
	t.Cleanup(p.Close)
	return p
}

// Connections returns successful CONNECTs and rejected proxy requests.
func (p *Provider) Connections() (int64, int64) {
	return p.accepted.Load(), p.rejected.Load()
}

// Close refuses further connections, for transport failure scenarios.
func (p *Provider) Close() {
	p.close()
}

type connectListener struct {
	net.Listener

	target   string
	provider *Provider
}

// Accept consumes the plaintext proxy preamble before net/http starts TLS.
func (l *connectListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if l.connect(conn) {
			l.provider.accepted.Add(1)
			return conn, nil
		}
		l.provider.rejected.Add(1)
		_ = conn.Close()
	}
}

func (l *connectListener) connect(conn net.Conn) bool {
	if err := conn.SetDeadline(time.Now().Add(headerTimeout)); err != nil {
		return false
	}
	req, err := http.ReadRequest(bufio.NewReader(io.LimitReader(conn, maxConnectBytes)))
	if err != nil {
		return false
	}
	defer req.Body.Close()
	if req.Method != http.MethodConnect || req.RequestURI != l.target {
		_, _ = io.WriteString(conn, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
		return false
	}
	_, err = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
	return err == nil && conn.SetDeadline(time.Time{}) == nil
}

func certificate(t *testing.T, host, path string) tls.Certificate {
	t.Helper()
	key := func() *ecdsa.PrivateKey {
		t.Helper()
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	root, leaf := key(), key()
	ca := &x509.Certificate{
		Subject:      pkix.Name{CommonName: "Hearth journey temporary CA"},
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, &root.PublicKey, root)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	server := &x509.Certificate{
		Subject: pkix.Name{CommonName: host}, KeyUsage: x509.KeyUsageDigitalSignature,
		SerialNumber: big.NewInt(serverSerial), NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
		DNSNames: []string{host}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err = x509.CreateCertificate(rand.Reader, server, ca, &leaf.PublicKey, root)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: leaf}
}
