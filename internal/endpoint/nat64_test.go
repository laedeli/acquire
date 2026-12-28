package endpoint

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

// On a network with IPv6 only, a site with an IPv4 address alone is reached
// under NAT64's prefix, followed by that address.
const (
	natPublic = "64:ff9b::5db8:d822" // 93.184.216.34
	natInside = "64:ff9b::a00:1"     // 10.0.0.1
)

var natNotPublic = []string{
	natInside,
	"64:ff9b::7f00:1",    // 127.0.0.1
	"64:ff9b::a9fe:a9fe", // 169.254.169.254
	"64:ff9b::c0a8:1",    // 192.168.0.1
	"64:ff9b::6440:1",    // 100.64.0.1
}

func resolveTo(addr string) func(context.Context, string) ([]netip.Addr, error) {
	return func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(addr)}, nil
	}
}

func TestNAT64IsJudgedByTheIPv4AddressItCarries(t *testing.T) {
	if !IsPublic(netip.MustParseAddr(natPublic)) {
		t.Errorf("IsPublic(%s) = false", natPublic)
	}
	if err := (Public{}).Check("http://[" + natPublic + "]/"); err != nil {
		t.Errorf("a public address written in the URL: %v", err)
	}
	for _, a := range natNotPublic {
		if IsPublic(netip.MustParseAddr(a)) {
			t.Errorf("IsPublic(%s) = true", a)
		}
		if err := (Public{}).Check("http://[" + a + "]/"); err == nil {
			t.Errorf("%s written in the URL was accepted", a)
		}
	}
}

// The address that was checked is the one dialled. The context is already
// cancelled, so the dial names its address and reaches no network.
func TestPublicClientDialsAPublicAddressBehindNAT64(t *testing.T) {
	asked := 0
	p := Public{Policy: Policy{Resolve: func(ctx context.Context, host string) ([]netip.Addr, error) {
		asked++
		return resolveTo(natPublic)(ctx, host)
	}}}
	c := p.HTTPClient(0)
	dial := c.Transport.(*http.Transport).DialContext
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, address := range []string{"site.example:80", "[" + natPublic + "]:80"} {
		_, err := dial(ctx, "tcp", address)
		if err == nil || !strings.Contains(err.Error(), "dial tcp ["+natPublic+"]:80") {
			t.Errorf("dial %s: %v", address, err)
		}
	}
	if asked != 1 {
		t.Errorf("the name was looked up %d times", asked)
	}
	first := httptest.NewRequest(http.MethodGet, "http://site.example/", nil)
	for _, to := range []string{"http://other.example/", "http://[" + natPublic + "]/"} {
		next := httptest.NewRequest(http.MethodGet, to, nil)
		if err := c.CheckRedirect(next, []*http.Request{first}); err != nil {
			t.Errorf("a redirect to %s: %v", to, err)
		}
	}
}

func TestPublicClientRefusesWhatIsNotPublicBehindNAT64(t *testing.T) {
	for _, a := range natNotPublic {
		c := Public{Policy: Policy{Resolve: resolveTo(a)}}.HTTPClient(0)
		want := "resolves to " + netip.MustParseAddr(a).String() + ", which is not a public address"
		if _, err := c.Get("http://site.example/"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a name that resolves to %s: %v", a, err)
		}
		if _, err := c.Get("http://[" + a + "]/"); err == nil || !strings.Contains(err.Error(), "address") {
			t.Errorf("%s written in the URL: %v", a, err)
		}
	}
}

func TestPublicClientRefusesARedirectBehindNAT64(t *testing.T) {
	var to string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, to, http.StatusFound)
	}))
	defer srv.Close()
	p := Public{
		Policy: Policy{Resolve: resolveTo(natInside)},
		Allow:  func(hp string) bool { return hp == strings.TrimPrefix(srv.URL, "http://") },
	}
	c := p.HTTPClient(0)
	for target, want := range map[string]string{
		"http://site.example/":        "resolves to " + natInside,
		"http://[" + natInside + "]/": "refusing redirect",
	} {
		to = target
		if _, err := c.Get(srv.URL); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("a redirect to %s: %v", target, err)
		}
	}
}
