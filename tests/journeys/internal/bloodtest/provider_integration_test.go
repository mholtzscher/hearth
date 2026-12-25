//go:build integration

package bloodtest_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
)

func TestProviderRestrictsConnectAndVerifiesTLS(t *testing.T) {
	t.Parallel()
	const host = "api.whatsapp.com"
	p := bloodtest.NewProvider(t, host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS.ServerName != host || r.URL.Path != "/messages" || r.Proto != "HTTP/2.0" {
			t.Error("unexpected provider request")
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	client := providerClient(t, p, true)
	for _, target := range []string{"other.invalid", host + ":8443", host} {
		req, reqErr := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+target+"/messages", nil)
		if reqErr != nil {
			t.Fatal(reqErr)
		}
		resp, sendErr := client.Do(req)
		if sendErr != nil {
			if target == host {
				t.Fatal(sendErr)
			}
			continue
		}
		_ = resp.Body.Close()
		if target != host || resp.StatusCode != http.StatusAccepted || len(resp.TLS.VerifiedChains) == 0 {
			t.Fatalf("unexpected response from %s", target)
		}
		checkProviderTLS(t, host, resp)
	}
	if accepted, rejected := p.Connections(); accepted != 1 || rejected != 2 {
		t.Fatalf("CONNECT counts: %d accepted, %d rejected", accepted, rejected)
	}
}

func providerClient(t *testing.T, p *bloodtest.Provider, http2 bool) *http.Client {
	t.Helper()
	proxy, err := url.Parse(p.ProxyURL)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(p.CAFile)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(data) {
		t.Fatalf("reading provider CA: %v", err)
	}
	tr := &http.Transport{
		ForceAttemptHTTP2: http2,
		Proxy:             http.ProxyURL(proxy),
		TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr, Timeout: 3 * time.Second}
}

func TestProviderConcurrentTunnelsCancelIndependently(t *testing.T) {
	t.Parallel()
	const host = "discord.com"
	requests := make(chan context.Context, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	p := bloodtest.NewProvider(t, host, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Context()
		w.WriteHeader(http.StatusOK)
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		select {
		case <-r.Context().Done():
		case <-ctx.Done():
		}
	}))
	client := providerClient(t, p, false)
	open := func(requestCtx context.Context) (*http.Response, context.Context) {
		t.Helper()
		req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, "https://"+host, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.ProtoMajor != 1 || resp.StatusCode != http.StatusOK {
			_ = resp.Body.Close()
			t.Fatal("expected HTTP/1 success")
		}
		return resp, <-requests
	}
	firstRequest, cancelFirst := context.WithCancel(ctx)
	defer cancelFirst()
	first, firstCtx := open(firstRequest)
	defer first.Body.Close()
	second, secondCtx := open(ctx)
	defer second.Body.Close()
	if accepted, rejected := p.Connections(); accepted != 2 || rejected != 0 {
		t.Fatalf("CONNECT counts: %d accepted, %d rejected", accepted, rejected)
	}
	cancelFirst()
	select {
	case <-firstCtx.Done():
	case <-ctx.Done():
		t.Fatal("provider did not observe disconnect")
	}
	if secondCtx.Err() != nil {
		t.Fatal("disconnect canceled the other tunnel")
	}
}

func checkProviderTLS(t *testing.T, host string, resp *http.Response) {
	t.Helper()
	if resp.ProtoMajor != 2 || resp.TLS.NegotiatedProtocol != "h2" {
		t.Fatalf("expected HTTP/2 through CONNECT, got %s (ALPN %q)", resp.Proto, resp.TLS.NegotiatedProtocol)
	}
	checkProviderChain(t, host, resp.TLS.VerifiedChains[0])
}

func checkProviderChain(t *testing.T, host string, chain []*x509.Certificate) {
	t.Helper()
	if len(chain) != 2 {
		t.Fatalf("expected leaf and issuing CA, got %d certificates", len(chain))
	}
	leaf, root := chain[0], chain[1]
	if !root.IsCA || root.Subject.CommonName == "" || root.Subject.CommonName == host ||
		root.Issuer.CommonName != root.Subject.CommonName || root.KeyUsage != x509.KeyUsageCertSign {
		t.Error("expected a distinct named, self-issued test CA")
	}
	if leaf.IsCA || leaf.Subject.CommonName != host || leaf.Issuer.CommonName != root.Subject.CommonName ||
		leaf.KeyUsage != x509.KeyUsageDigitalSignature {
		t.Error("expected a server certificate issued by the test CA")
	}
}
