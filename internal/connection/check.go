package connection

import (
	"context"
	"time"

	"github.com/moez-rd/coralspace/internal/egress"
)

const checkTimeout = 10 * time.Second

func notReached(ctx context.Context, err error, field, host string) error {
	reason, atAddress := egress.Reason(ctx, err, host)
	if !atAddress {
		field = ""
	}
	return &RefusedError{field, reason}
}
