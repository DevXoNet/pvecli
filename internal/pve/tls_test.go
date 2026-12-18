package pve

import (
	"bytes"
	"crypto/tls"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// P1: a cluster CA given in ca_cert is trusted without disabling verification.
func TestLoadCAPoolTrustsGivenCA(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "ca.pem")
	block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(path, block, 0600); err != nil {
		t.Fatal(err)
	}
	pool, err := loadCAPool(path)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("request with ca_cert failed: %v", err)
	}
	_ = resp.Body.Close()

	// Without the CA the same server is rejected.
	if resp, err := (&http.Client{}).Get(server.URL); err == nil {
		_ = resp.Body.Close()
		t.Fatal("self-signed server accepted without ca_cert")
	}
}

func TestLoadCAPoolRejectsBadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, []byte("not a certificate"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCAPool(path); err == nil {
		t.Fatal("file without certificates was accepted")
	}
	if _, err := loadCAPool(filepath.Join(t.TempDir(), "missing.pem")); err == nil {
		t.Fatal("missing file was accepted")
	}
}

// L15: the token must not silently travel in clear text or through a
// TLS-inspecting proxy.
func TestWarnTransportRisks(t *testing.T) {
	cases := []struct {
		url      string
		insecure bool
		proxy    string
		want     string
	}{
		{"http://pve.example.com:8006/api2/json", false, "", "sent unencrypted"},
		{"http://127.0.0.1:8006/api2/json", false, "", ""},
		{"https://pve.example.com:8006/api2/json", true, "http://proxy.example.com:3128", "the proxy can read"},
		{"http://127.0.0.1:8006/api2/json", false, "http://proxy.example.com:3128", "the proxy can read"},
		{"https://pve.example.com:8006/api2/json", false, "http://proxy.example.com:3128", ""},
		{"https://pve.example.com:8006/api2/json", true, "", ""},
	}
	oldWriter, oldProxy := warnWriter, proxyForURL
	defer func() { warnWriter, proxyForURL = oldWriter, oldProxy }()
	for _, tc := range cases {
		proxy := tc.proxy
		proxyForURL = func(*url.URL) (*url.URL, error) {
			if proxy == "" {
				return nil, nil
			}
			return url.Parse(proxy)
		}
		var buf bytes.Buffer
		warnWriter = &buf
		warnTransportOnce = sync.Once{}
		warnTransportRisks(tc.url, tc.insecure)
		got := buf.String()
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s insecure=%v proxy=%q: warning %q, want %q", tc.url, tc.insecure, tc.proxy, got, tc.want)
		}
	}
}
