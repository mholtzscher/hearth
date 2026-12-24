//go:build integration

package bloodtest_test

import (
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
		ForceAttemptHTTP2: true,
		Proxy:             http.ProxyURL(proxy),
		TLSClientConfig:   &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
	}
	t.Cleanup(tr.CloseIdleConnections)
	client := &http.Client{Transport: tr, Timeout: 3 * time.Second}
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
