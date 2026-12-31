package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

const ServiceAccountTokenLifetime = time.Hour

var (
	// One answer for all reasons: it must not tell whoever guesses which part was right.
	ErrBadCredentials = errors.New("the client id or secret is wrong, or the service account is disabled")
	ErrBadToken       = errors.New("the token is not valid, or no longer is")
)

// Issues and checks the platform's own tokens. Those of the identity provider only sign users in.
type Tokens struct {
	database *db.DB
	sealer   *db.Sealer
	issuer   string
	now      func() time.Time
}

// Whom a token stands for.
type Bearer struct {
	Principal Principal
	Project   uuid.UUID
}

type claims struct {
	jwt.Claims
	Project uuid.UUID     `json:"project"`
	Kind    PrincipalKind `json:"kind"`
}

func NewTokens(database *db.DB, sealer *db.Sealer, issuer string, now func() time.Time) *Tokens {
	return &Tokens{database, sealer, issuer, now}
}

func (t *Tokens) IssueToServiceAccount(ctx context.Context, clientID, secret string) (string, error) {
	account, err := uuid.Parse(clientID)
	if err != nil {
		return "", ErrBadCredentials
	}
	project, err := t.database.UseServiceAccountSecret(ctx, sqlc.UseServiceAccountSecretParams{AccountID: account, Hash: hash(secret)})
	if errors.Is(err, db.ErrNotFound) {
		return "", ErrBadCredentials
	}
	if err != nil {
		return "", fmt.Errorf("check the secret of service account %s: %w", account, err)
	}

	keys, err := t.keys(ctx)
	if err != nil {
		return "", err
	}
	signer, err := t.signer(keys)
	if err != nil {
		return "", err
	}
	now := t.now()
	token, err := jwt.Signed(signer).Claims(claims{
		Claims: jwt.Claims{
			Issuer:   t.issuer,
			Subject:  account.String(),
			IssuedAt: jwt.NewNumericDate(now),
			Expiry:   jwt.NewNumericDate(now.Add(ServiceAccountTokenLifetime)),
		},
		Project: project,
		Kind:    ServiceAccountPrincipal,
	}).Serialize()
	if err != nil {
		return "", fmt.Errorf("sign a token: %w", err)
	}
	return token, nil
}

// Asks the database every time, so that a disabled or deleted service account is refused at its next request.
func (t *Tokens) Check(ctx context.Context, token string) (Bearer, error) {
	parsed, err := jwt.ParseSigned(token, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		return Bearer{}, ErrBadToken
	}
	keys, err := t.keys(ctx)
	if err != nil {
		return Bearer{}, err
	}
	signed := slices.IndexFunc(keys, func(key signingKey) bool { return key.id.String() == parsed.Headers[0].KeyID })
	if signed < 0 {
		return Bearer{}, ErrBadToken
	}
	var said claims
	if err := parsed.Claims(keys[signed].public, &said); err != nil {
		return Bearer{}, ErrBadToken
	}
	// No leeway: the same clock wrote the times.
	if err := said.ValidateWithLeeway(jwt.Expected{Issuer: t.issuer, Time: t.now()}, 0); err != nil {
		return Bearer{}, ErrBadToken
	}
	account, err := uuid.Parse(said.Subject)
	if err != nil || said.Kind != ServiceAccountPrincipal {
		return Bearer{}, ErrBadToken
	}
	project, err := t.database.GetProjectOfServiceAccount(ctx, account)
	if errors.Is(err, db.ErrNotFound) {
		return Bearer{}, ErrBadToken
	}
	if err != nil {
		return Bearer{}, fmt.Errorf("read service account %s: %w", account, err)
	}
	return Bearer{Principal{ServiceAccountPrincipal, account}, project}, nil
}

// What others check the tokens with.
func (t *Tokens) PublicKeys(ctx context.Context) (jose.JSONWebKeySet, error) {
	keys, err := t.keys(ctx)
	if err != nil {
		return jose.JSONWebKeySet{}, err
	}
	set := jose.JSONWebKeySet{Keys: make([]jose.JSONWebKey, len(keys))}
	for i, key := range keys {
		set.Keys[i] = jose.JSONWebKey{Key: key.public, KeyID: key.id.String(), Algorithm: string(jose.RS256), Use: "sig"}
	}
	return set, nil
}
