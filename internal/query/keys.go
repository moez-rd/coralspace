//go:build cgo && duckdb_arrow

package query

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/moez-rd/coralspace/internal/access"
)

const keysTimeout = 5 * time.Second

type keys struct {
	url    string
	client http.Client
	mu     sync.Mutex
	known  jose.JSONWebKeySet
}

func (k *keys) check(ctx context.Context, token string) (access.Bearer, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	bearer, err := access.ReadQueryToken(token, k.known, time.Now())
	if !errors.Is(err, access.ErrUnknownKey) {
		return bearer, err
	}
	if err := k.fetch(ctx); err != nil {
		return access.Bearer{}, err
	}
	return access.ReadQueryToken(token, k.known, time.Now())
}

func (k *keys) fetch(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, keysTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, nil)
	if err != nil {
		return err
	}
	res, err := k.client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch the keys of tokens: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch the keys of tokens: %s answered %s", k.url, res.Status)
	}
	var fetched jose.JSONWebKeySet
	if err := json.NewDecoder(res.Body).Decode(&fetched); err != nil {
		return fmt.Errorf("read the keys of tokens: %w", err)
	}
	k.known = fetched
	return nil
}
