package egress

import (
	"net"
	"net/url"
	"slices"
	"strings"
)

// What the proxy lets through, as serve answers it.
type List struct {
	// Another one for every change of the hosts.
	Version int64 `json:"version"`
	// Each with its port. One that starts with *. stands for every name below it: a storage without path-style addresses
	// has a name for each bucket.
	Hosts []string `json:"hosts"`
}

func (l List) allows(host string) bool {
	host = strings.ToLower(host)
	return slices.ContainsFunc(l.Hosts, func(one string) bool {
		below, isPattern := strings.CutPrefix(one, "*")
		return host == one || isPattern && strings.HasSuffix(host, below)
	})
}

// The host of an http or https URL, with the port that the URL may leave out.
func HostPort(of *url.URL) string {
	port := of.Port()
	switch {
	case port != "":
	case of.Scheme == "https":
		port = "443"
	default:
		port = "80"
	}
	return net.JoinHostPort(of.Hostname(), port)
}
