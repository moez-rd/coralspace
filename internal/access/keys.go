package access

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"fmt"
	"time"
	"uuid"

	"github.com/go-jose/go-jose/v4"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

const (
	keyLifetime = 7 * 24 * time.Hour
	// Whoever checks tokens has the new key before the first token that it signed.
	keyPublishedAhead = time.Hour
	keyBits           = 2048

	longestTokenLifetime = LongestRun + runTokenGrace
)

type signingKey struct {
	id        uuid.UUID
	sealed    []byte
	public    *rsa.PublicKey
	signsFrom time.Time
}

// The published keys, the newest first. Makes the next one when it is due. No timer does: while nobody asks for tokens
// or keys, none is needed.
func (t *Tokens) keys(ctx context.Context) ([]signingKey, error) {
	keys, err := t.readKeys(ctx, t.database.Queries)
	if err != nil || !t.needsKey(keys) {
		return t.published(keys), err
	}
	err = t.database.Tx(ctx, func(queries *sqlc.Queries) error {
		if err := queries.LockSigningKeys(ctx); err != nil {
			return fmt.Errorf("lock the signing keys: %w", err)
		}
		// Another request may have made it in the meantime.
		if keys, err = t.readKeys(ctx, queries); err != nil || !t.needsKey(keys) {
			return err
		}
		if err := t.addKey(ctx, queries, keys); err != nil {
			return err
		}
		keys, err = t.readKeys(ctx, queries)
		return err
	})
	return t.published(keys), err
}

func (t *Tokens) needsKey(keys []signingKey) bool {
	return len(keys) == 0 || !t.now().Before(keys[0].signsFrom.Add(keyLifetime-keyPublishedAhead))
}

func (t *Tokens) addKey(ctx context.Context, queries *sqlc.Queries, keys []signingKey) error {
	signsFrom := t.now()
	if published := t.published(keys); len(published) > 0 {
		signsFrom = signsFrom.Add(keyPublishedAhead)
		if err := queries.DeleteSigningKeysBefore(ctx, published[len(published)-1].signsFrom); err != nil {
			return fmt.Errorf("delete old signing keys: %w", err)
		}
	}
	private, err := rsa.GenerateKey(rand.Reader, keyBits)
	if err != nil {
		return fmt.Errorf("make a signing key: %w", err)
	}
	if err := queries.AddSigningKey(ctx, sqlc.AddSigningKeyParams{
		PrivateKeySealed: t.sealer.Seal(string(x509.MarshalPKCS1PrivateKey(private))),
		PublicKey:        x509.MarshalPKCS1PublicKey(&private.PublicKey),
		SignsFrom:        signsFrom,
	}); err != nil {
		return fmt.Errorf("save the signing key: %w", err)
	}
	return nil
}

func (t *Tokens) readKeys(ctx context.Context, queries *sqlc.Queries) ([]signingKey, error) {
	rows, err := queries.ListSigningKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the signing keys: %w", err)
	}
	keys := make([]signingKey, len(rows))
	for i, row := range rows {
		public, err := x509.ParsePKCS1PublicKey(row.PublicKey)
		if err != nil {
			return nil, fmt.Errorf("read signing key %s: %w", row.ID, err)
		}
		keys[i] = signingKey{row.ID, row.PrivateKeySealed, public, row.SignsFrom}
	}
	return keys, nil
}

// Without the keys whose tokens have all expired.
func (t *Tokens) published(keys []signingKey) []signingKey {
	for i := 1; i < len(keys); i++ {
		signedUntil := keys[i-1].signsFrom
		if !t.now().Before(signedUntil.Add(longestTokenLifetime)) {
			return keys[:i]
		}
	}
	return keys
}

func (t *Tokens) signer(keys []signingKey) (jose.Signer, error) {
	signing := keys[len(keys)-1]
	for _, key := range keys {
		if !key.signsFrom.After(t.now()) {
			signing = key
			break
		}
	}
	opened, err := t.sealer.Open(signing.sealed)
	if err != nil {
		return nil, fmt.Errorf("open signing key %s: %w", signing.id, err)
	}
	private, err := x509.ParsePKCS1PrivateKey([]byte(opened))
	if err != nil {
		return nil, fmt.Errorf("read signing key %s: %w", signing.id, err)
	}
	return jose.NewSigner(jose.SigningKey{
		Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: private, KeyID: signing.id.String()},
	}, (&jose.SignerOptions{}).WithType("JWT"))
}
