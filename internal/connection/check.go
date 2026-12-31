package connection

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/moez-rd/coralspace/internal/egress"
)

const checkTimeout = 10 * time.Second

func notReached(ctx context.Context, err error, field, host string) error {
	if refused, ok := errors.AsType[*egress.RefusedError](err); ok {
		return &RefusedError{field, refused.Error()}
	}
	if unknown, ok := errors.AsType[*net.DNSError](err); ok && unknown.IsNotFound {
		return &RefusedError{field, fmt.Sprintf("no host has the name %s", unknown.Name)}
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &RefusedError{field, fmt.Sprintf("%s did not answer within %s", host, checkTimeout)}
	}
	if failed, ok := errors.AsType[*net.OpError](err); ok {
		return &RefusedError{field, fmt.Sprintf("no connection to %s: %s", host, failed.Err)}
	}
	if untrusted, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return &RefusedError{"", fmt.Sprintf("the certificate of %s is not trusted: %s", host, untrusted.Err)}
	}
	return &RefusedError{"", fmt.Sprintf("no connection to %s: %s", host, err)}
}
