package egress_test

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/moez-rd/coralspace/internal/egress"
)

func TestGuardRefusesTheAddressThatANameResolvesTo(t *testing.T) {
	for address, refused := range map[string]bool{
		"10.213.1.7":         true,
		"10.213.2.255":       true,
		"::ffff:10.213.1.7":  true,
		"127.0.0.1":          true,
		"127.8.9.10":         true,
		"::1":                true,
		"::ffff:127.0.0.1":   true,
		"0.0.0.0":            true,
		"::":                 true,
		"169.254.169.254":    true,
		"fe80::1":            true,
		"fe80::1%eth0":       true,
		"10.213.3.1":         false,
		"192.168.1.20":       false,
		"203.0.113.10":       false,
		"2001:db8::10":       false,
		"::ffff:203.0.113.9": false,
	} {
		t.Run(address, func(t *testing.T) {
			var dialed []string
			guard := egress.NewGuard(
				[]netip.Prefix{netip.MustParsePrefix("10.213.1.0/24"), netip.MustParsePrefix("10.213.2.0/24")},
				func(context.Context, string, string) ([]netip.Addr, error) {
					return []netip.Addr{netip.MustParseAddr("203.0.113.1"), netip.MustParseAddr(address)}, nil
				},
				func(_ context.Context, _, to string) (net.Conn, error) {
					dialed = append(dialed, to)
					return nil, errors.New("nobody is there")
				},
			)
			_, err := guard.DialContext(t.Context(), "tcp", "db.example.test:5432")
			_, isRefused := errors.AsType[*egress.RefusedError](err)
			if isRefused != refused {
				t.Errorf("error = %v, want a refusal: %t", err, refused)
			}
			want := []string{"203.0.113.1:5432", net.JoinHostPort(strings.TrimPrefix(address, "::ffff:"), "5432")}
			if refused {
				want = nil
			}
			if !slices.Equal(dialed, want) {
				t.Errorf("dialed %q, want %q", dialed, want)
			}
		})
	}
}

func TestRefusalNamesTheAddressAsTheUserKnowsIt(t *testing.T) {
	for host, want := range map[string]string{
		"127.0.0.1":        "refused: 127.0.0.1 is a loopback address",
		"metadata.example": "refused: metadata.example is at 169.254.169.254, a link-local address",
	} {
		guard := egress.NewGuard(nil, func(context.Context, string, string) ([]netip.Addr, error) {
			address := map[string]string{"127.0.0.1": "::ffff:127.0.0.1", "metadata.example": "::ffff:169.254.169.254"}[host]
			return []netip.Addr{netip.MustParseAddr(address)}, nil
		}, nil)
		if _, err := guard.DialContext(t.Context(), "tcp", host+":443"); err == nil || err.Error() != want {
			t.Errorf("error = %v, want %s", err, want)
		}
	}
}

func TestGuardRefusesAServerOnThisMachine(t *testing.T) {
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	guard := egress.NewGuard(nil, net.DefaultResolver.LookupNetIP, (&net.Dialer{}).DialContext)
	for _, host := range []string{"127.0.0.1", "localhost"} {
		_, err := guard.DialContext(t.Context(), "tcp", net.JoinHostPort(host, port))
		if _, ok := errors.AsType[*egress.RefusedError](err); !ok {
			t.Errorf("%s: error = %v, want a refusal", host, err)
		}
	}
}
