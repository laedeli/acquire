package endpoint

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestIsPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.216.34": true, "2606:4700::1111": true, "8.8.8.8": true,
		"127.0.0.1": false, "::1": false, "10.200.30.40": false, "172.20.30.40": false, "192.168.200.30": false,
		"fd12::1": false, "100.64.0.1": false, "169.254.169.254": false, "fe80::1": false, "0.0.0.0": false,
		"::": false, "224.0.0.1": false, "ff02::1": false, "255.255.255.255": false, "::ffff:10.0.0.1": false,
		"100.100.100.200": false, "198.18.0.1": false, "240.0.0.1": false,
		// IPv6 that carries or reaches IPv4: as public as what it carries,
		// or not at all.
		"64:ff9b:1::a00:1": false, "64:ff9b::a00:1": false, "2001:0:4136:e378:8000:63bf:3fff:fdd2": false,
		"2002:7f00:1::1": false, "2002:a00:1::1": false, "2002:5db8:d822::1": true,
		"::127.0.0.1": false, "::10.0.0.1": false, "::93.184.216.34": true,
	} {
		if got := IsPublic(netip.MustParseAddr(addr)); got != want {
			t.Errorf("IsPublic(%s) = %v", addr, got)
		}
	}
}

func TestPublicCheck(t *testing.T) {
	p := Public{Policy: Policy{Deny: []string{"denied.test"}, ClusterDomain: "corp.example"}}
	for raw, ok := range map[string]bool{
		"https://site.example/x":                   true,
		"http://93.184.216.34:8080/":               true,
		"http://127.0.0.1:8080/api":                false,
		"http://localhost:8080/":                   false,
		"http://10.96.0.1/":                        false,
		"http://postgres:5432/":                    false,
		"http://acquire-db.acquire.svc:5432/":      false,
		"http://db.acquire.svc.cluster.local/":     false,
		"http://printer.local/":                    false,
		"http://metadata.google.internal/":         false,
		"http://169.254.169.254/latest/meta-data/": false,
		"http://[::1]:8080/":                       false,
		"http://0.0.0.0:8080/":                     false,
		"http://100.64.1.1/":                       false,
		"http://gw.corp.example/":                  false,
		"https://www.denied.test/":                 false,
		"ftp://site.example/":                      false,
	} {
		if err := p.Check(raw); (err == nil) != ok {
			t.Errorf("Check(%s) = %v", raw, err)
		}
	}
}

// A name is checked on the address it resolves to, when it is dialled; the
// connection goes to that address.
func TestPublicClientRefusesWhatIsNotPublic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") }))
	defer srv.Close()
	hostport := strings.TrimPrefix(srv.URL, "http://")
	p := Public{Policy: Policy{Resolve: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}}}
	c := p.HTTPClient(0)
	if _, err := c.Get(srv.URL); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("loopback: %v", err)
	}
	// A public-looking name that resolves to the loopback.
	port := hostport[strings.LastIndex(hostport, ":")+1:]
	if _, err := c.Get("http://rebind.example:" + port + "/"); err == nil || !strings.Contains(err.Error(), "resolves to 127.0.0.1") {
		t.Fatalf("a name that resolves to the loopback: %v", err)
	}
	// What Allow lets through is reached, and a redirect from it to another
	// loopback port is refused.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/", http.StatusFound)
	}))
	defer other.Close()
	p.Allow = func(hp string) bool { return hp == strings.TrimPrefix(other.URL, "http://") }
	c = p.HTTPClient(0)
	if _, err := c.Get(other.URL); err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("a redirect to the loopback: %v", err)
	}
	p.Allow = func(string) bool { return true }
	resp, err := p.HTTPClient(0).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
}
