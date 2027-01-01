package launcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/moez-rd/coralspace/internal/run"
)

const (
	// serve answers a request for work after 30 s at the latest.
	workTimeout   = 45 * time.Second
	reportTimeout = 15 * time.Second
)

var errNotHeld = errors.New("serve says that this launcher does not hold the run")

// Sending the same again would not help.
type refusedError struct{ reason string }

func (e *refusedError) Error() string { return e.reason }

// serve, as the launcher reaches it.
type serveClient struct {
	url   *url.URL
	token string
}

func (c serveClient) work(ctx context.Context, wanted run.Wanted) (run.Work, error) {
	ctx, cancel := context.WithTimeout(ctx, workTimeout)
	defer cancel()
	var work run.Work
	err := c.post(ctx, c.url.JoinPath("work"), wanted, &work)
	return work, err
}

func (c serveClient) report(ctx context.Context, id int64, what string, report any) error {
	ctx, cancel := context.WithTimeout(ctx, reportTimeout)
	defer cancel()
	return c.post(ctx, c.url.JoinPath("runs", strconv.FormatInt(id, 10), what), report, nil)
}

func (c serveClient) post(ctx context.Context, to *url.URL, body, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to.String(), bytes.NewReader(encode(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusOK && into != nil:
		if err := json.NewDecoder(res.Body).Decode(into); err != nil {
			return fmt.Errorf("read the answer of serve: %w", err)
		}
		return nil
	case res.StatusCode == http.StatusNoContent:
		return nil
	case res.StatusCode == http.StatusNotFound:
		return errNotHeld
	}
	reason, _ := io.ReadAll(io.LimitReader(res.Body, 1000))
	answer := fmt.Sprintf("serve answered %s: %s", res.Status, strings.TrimSpace(string(reason)))
	if res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusRequestEntityTooLarge {
		return &refusedError{answer}
	}
	return errors.New(answer)
}
