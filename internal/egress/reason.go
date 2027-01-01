package egress

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
)

// Says to the user why the guard made no connection to the host. atAddress tells whether the host they named is at fault.
func Reason(ctx context.Context, err error, host string) (reason string, atAddress bool) {
	if refused, ok := errors.AsType[*RefusedError](err); ok {
		return refused.Error(), true
	}
	if unknown, ok := errors.AsType[*net.DNSError](err); ok && unknown.IsNotFound {
		return "no host has the name " + unknown.Name, true
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return host + " did not answer in time", true
	}
	if failed, ok := errors.AsType[*net.OpError](err); ok {
		return fmt.Sprintf("no connection to %s: %s", host, failed.Err), true
	}
	if untrusted, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return fmt.Sprintf("the certificate of %s is not trusted: %s", host, untrusted.Err), false
	}
	return fmt.Sprintf("no connection to %s: %s", host, err), false
}
