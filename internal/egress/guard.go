package egress

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"slices"
)

// Dials what a user names. The user must not reach through serve what they could not reach themselves: the platform's
// own services, or those of the machine it runs on.
type Guard struct {
	internal []netip.Prefix
	resolve  func(ctx context.Context, network, host string) ([]netip.Addr, error)
	dial     func(ctx context.Context, network, address string) (net.Conn, error)
}

type RefusedError struct {
	Host    string
	Address netip.Addr
	Kind    string
}

func (e *RefusedError) Error() string {
	if e.Host == e.Address.String() {
		return fmt.Sprintf("refused: %s is %s", e.Host, e.Kind)
	}
	return fmt.Sprintf("refused: %s is at %s, %s", e.Host, e.Address, e.Kind)
}

// The last two are those of net.Resolver and net.Dialer.
func NewGuard(internal []netip.Prefix,
	resolve func(ctx context.Context, network, host string) ([]netip.Addr, error),
	dial func(ctx context.Context, network, address string) (net.Conn, error),
) *Guard {
	return &Guard{internal, resolve, dial}
}

func (g *Guard) DialContext(ctx context.Context, _, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addresses, err := g.resolve(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for i, one := range addresses {
		// ::ffff:127.0.0.1 reaches 127.0.0.1. On Linux, the resolver answers every IPv4 address in that form.
		one = one.Unmap()
		addresses[i] = one
		if kind := g.refuses(one); kind != "" {
			return nil, &RefusedError{host, one, kind}
		}
	}
	var failed error
	for _, one := range addresses {
		// The address, not the name, which could resolve to another one by now.
		conn, err := g.dial(ctx, "tcp", net.JoinHostPort(one.String(), port))
		if err == nil {
			return conn, nil
		}
		if failed == nil {
			failed = err
		}
	}
	return nil, failed
}

func (g *Guard) refuses(address netip.Addr) string {
	// A prefix holds no address with a zone.
	address = address.WithZone("")
	switch {
	// Linux connects 0.0.0.0 and :: to the machine itself.
	case address.IsLoopback(), address.IsUnspecified():
		return "a loopback address"
	case address.IsLinkLocalUnicast():
		return "a link-local address"
	case slices.ContainsFunc(g.internal, func(subnet netip.Prefix) bool { return subnet.Contains(address) }):
		return "an address of the platform's own networks"
	}
	return ""
}
