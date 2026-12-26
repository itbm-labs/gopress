package outbound_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/itbm-labs/gopress/internal/outbound"
)

func policy(t *testing.T, allowed string) *outbound.Policy {
	t.Helper()
	p, err := outbound.NewPolicy(allowed)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPolicyPermitsOnlyPublicAddresses(t *testing.T) {
	p := policy(t, "")
	for _, addr := range []string{
		"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0", "255.255.255.255",
		"224.0.0.1", "::", "::1", "::ffff:127.0.0.1", "::7f00:1", "fe80::1%eth0", "fd00:ec2::254", "64:ff9b::7f00:1", "2002:7f00:1::",
	} {
		if p.Permits(netip.MustParseAddr(addr)) {
			t.Errorf("permits %s", addr)
		}
	}
	for _, addr := range []string{"1.1.1.1", "93.184.215.14", "2606:4700:4700::1111", "::ffff:1.1.1.1"} {
		if !p.Permits(netip.MustParseAddr(addr)) {
			t.Errorf("blocks %s", addr)
		}
	}
}

func TestCheckURL(t *testing.T) {
	p := policy(t, "10.0.0.0/8")
	for raw, ok := range map[string]bool{
		"https://example.com/hook": true,
		"http://10.2.3.4/hook":     true,
		"http://192.168.0.1/":      false,
		"http://[::1]:8000/":       false,
		"http://LOCALHOST./":       false,
		"ftp://example.com/":       false,
		"/hook":                    false,
	} {
		if err := p.CheckURL(raw); (err == nil) != ok {
			t.Errorf("CheckURL(%q) = %v", raw, err)
		}
	}
	if _, err := outbound.NewPolicy("10.0.0.0/8, nonsense"); err == nil {
		t.Error("accepted an invalid network")
	}
}

func TestTransportChecksEachConnection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer server.Close()

	blocked := &http.Client{Transport: policy(t, "").Transport()}
	if _, err := blocked.Get(server.URL); !errors.Is(err, outbound.ErrBlocked) {
		t.Errorf("error = %v, want ErrBlocked", err)
	}
	allowed := &http.Client{Transport: policy(t, "127.0.0.1, ::1").Transport()}
	res, err := allowed.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
}
