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

const (
	ServiceAccountTokenLifetime = time.Hour
	// The longest time limit that a run may have: no storage hands out a key for longer.
	LongestRun = 12 * time.Hour
	// A run's token outlives its time limit by this, for what goes before its container starts and after it is stopped.
	runTokenGrace = 10 * time.Minute
)

type TokenKind string

const (
	ServiceAccountToken TokenKind = "service_account"
	RunToken            TokenKind = "run"
)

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
	Kind TokenKind
	// Of a run's token, the service account that the run acts as.
	Principal Principal
	Project   uuid.UUID
	// Of a run's token only.
	TimeLimit time.Duration
}

type claims struct {
	jwt.Claims
	Project uuid.UUID `json:"project"`
	Kind    TokenKind `json:"kind"`
	Run     int64     `json:"run,omitempty"`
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

	return t.issue(ctx, account, ServiceAccountTokenLifetime, claims{Project: project, Kind: ServiceAccountToken})
}

// The account is the one that the run acts as. A tool can read its token, so the run is named by its number in the project.
func (t *Tokens) IssueToRun(ctx context.Context, project uuid.UUID, number int64, account uuid.UUID, timeLimit time.Duration) (string, error) {
	return t.issue(ctx, account, timeLimit+runTokenGrace, claims{Project: project, Kind: RunToken, Run: number})
}

func (t *Tokens) issue(ctx context.Context, account uuid.UUID, lifetime time.Duration, said claims) (string, error) {
	keys, err := t.keys(ctx)
	if err != nil {
		return "", err
	}
	signer, err := t.signer(keys)
	if err != nil {
		return "", err
	}
	now := t.now()
	said.Claims = jwt.Claims{
		Issuer:   t.issuer,
		Subject:  account.String(),
		IssuedAt: jwt.NewNumericDate(now),
		Expiry:   jwt.NewNumericDate(now.Add(lifetime)),
	}
	token, err := jwt.Signed(signer).Claims(said).Serialize()
	if err != nil {
		return "", fmt.Errorf("sign a token: %w", err)
	}
	return token, nil
}

// Asks the database every time, so that a service account that is disabled or deleted, or a run that has ended, is
// refused at its next request.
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
	var bearer Bearer
	switch said.Kind {
	case ServiceAccountToken:
		bearer, err = t.serviceAccount(ctx, said.Subject)
	case RunToken:
		bearer, err = t.run(ctx, said.Project, said.Run)
	default:
		return Bearer{}, ErrBadToken
	}
	if errors.Is(err, db.ErrNotFound) {
		return Bearer{}, ErrBadToken
	}
	if err != nil {
		return Bearer{}, fmt.Errorf("read whom a token stands for: %w", err)
	}
	return bearer, nil
}

func (t *Tokens) serviceAccount(ctx context.Context, subject string) (Bearer, error) {
	account, err := uuid.Parse(subject)
	if err != nil {
		return Bearer{}, err
	}
	project, err := t.database.GetProjectOfServiceAccount(ctx, account)
	return Bearer{Kind: ServiceAccountToken, Principal: Principal{ServiceAccountPrincipal, account}, Project: project}, err
}

func (t *Tokens) run(ctx context.Context, project uuid.UUID, number int64) (Bearer, error) {
	run, err := t.database.GetBearerOfRun(ctx, sqlc.GetBearerOfRunParams{ProjectID: project, Number: number})
	return Bearer{
		Kind: RunToken, Principal: Principal{ServiceAccountPrincipal, run.AccountID}, Project: project,
		TimeLimit: time.Duration(run.TimeLimitSeconds) * time.Second,
	}, err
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
