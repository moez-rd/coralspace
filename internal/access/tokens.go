package access

import (
	"context"
	"errors"
	"fmt"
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
	// A query waits for its turn before its time limit starts, and its token must last until it has read its tables.
	queryTokenGrace = time.Minute
)

type TokenKind string

const (
	ServiceAccountToken TokenKind = "service_account"
	RunToken            TokenKind = "run"
	// Of a user's SQL. It only reads, whatever the user may change.
	QueryToken TokenKind = "query"
)

var (
	// One answer for all reasons: it must not tell whoever guesses which part was right.
	ErrBadCredentials = errors.New("the client id or secret is wrong, or the service account is disabled")
	ErrBadToken       = errors.New("the token is not valid, or no longer is")
	// The keys that signed the newest tokens may not have been read yet.
	ErrUnknownKey = errors.New("no known key signed the token")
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
	Role      Role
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

func (t *Tokens) IssueToQuery(ctx context.Context, project, user uuid.UUID, timeLimit time.Duration) (string, error) {
	return t.issue(ctx, user, timeLimit+queryTokenGrace, claims{Project: project, Kind: QueryToken})
}

func (t *Tokens) issue(ctx context.Context, subject uuid.UUID, lifetime time.Duration, said claims) (string, error) {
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
		Subject:  subject.String(),
		IssuedAt: jwt.NewNumericDate(now),
		Expiry:   jwt.NewNumericDate(now.Add(lifetime)),
	}
	token, err := jwt.Signed(signer).Claims(said).Serialize()
	if err != nil {
		return "", fmt.Errorf("sign a token: %w", err)
	}
	return token, nil
}

// Asks the database every time, so that a service account that is disabled or deleted, a run that has ended, or a user
// who is no longer a member, is refused at its next request.
func (t *Tokens) Check(ctx context.Context, token string) (Bearer, error) {
	keys, err := t.PublicKeys(ctx)
	if err != nil {
		return Bearer{}, err
	}
	said, err := read(token, keys, t.now())
	if err != nil || said.Issuer != t.issuer {
		return Bearer{}, ErrBadToken
	}
	var bearer Bearer
	switch said.Kind {
	case ServiceAccountToken:
		bearer, err = t.serviceAccount(ctx, said.Subject)
	case RunToken:
		bearer, err = t.run(ctx, said.Project, said.Run)
	case QueryToken:
		bearer, err = t.user(ctx, said.Project, said.Subject)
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

func read(token string, keys jose.JSONWebKeySet, now time.Time) (claims, error) {
	parsed, err := jwt.ParseSigned(token, []jose.SignatureAlgorithm{jose.RS256})
	if err != nil {
		return claims{}, ErrBadToken
	}
	signed := keys.Key(parsed.Headers[0].KeyID)
	if len(signed) == 0 {
		return claims{}, ErrUnknownKey
	}
	var said claims
	if err := parsed.Claims(signed[0], &said); err != nil {
		return claims{}, ErrBadToken
	}
	// No leeway: the clock that wrote the times is serve's, or that of a container beside it.
	if err := said.ValidateWithLeeway(jwt.Expected{Time: now}, 0); err != nil {
		return claims{}, ErrBadToken
	}
	return said, nil
}

// Checks a query's token where there is no database: whether the user is still a member shows at the catalog.
func ReadQueryToken(token string, keys jose.JSONWebKeySet, now time.Time) (Bearer, error) {
	said, err := read(token, keys, now)
	if err != nil {
		return Bearer{}, err
	}
	user, err := uuid.Parse(said.Subject)
	if err != nil || said.Kind != QueryToken {
		return Bearer{}, ErrBadToken
	}
	return Bearer{Kind: QueryToken, Principal: Principal{UserPrincipal, user}, Project: said.Project}, nil
}

func (t *Tokens) serviceAccount(ctx context.Context, subject string) (Bearer, error) {
	account, err := uuid.Parse(subject)
	if err != nil {
		return Bearer{}, err
	}
	project, err := t.database.GetProjectOfServiceAccount(ctx, account)
	return Bearer{Kind: ServiceAccountToken, Principal: Principal{ServiceAccountPrincipal, account}, Role: Member, Project: project}, err
}

func (t *Tokens) run(ctx context.Context, project uuid.UUID, number int64) (Bearer, error) {
	run, err := t.database.GetBearerOfRun(ctx, sqlc.GetBearerOfRunParams{ProjectID: project, Number: number})
	return Bearer{
		Kind: RunToken, Principal: Principal{ServiceAccountPrincipal, run.AccountID}, Role: Member, Project: project,
		TimeLimit: time.Duration(run.TimeLimitSeconds) * time.Second,
	}, err
}

func (t *Tokens) user(ctx context.Context, project uuid.UUID, subject string) (Bearer, error) {
	user, err := uuid.Parse(subject)
	if err != nil {
		return Bearer{}, err
	}
	role, err := t.database.GetRole(ctx, sqlc.GetRoleParams{ProjectID: project, UserID: user})
	return Bearer{Kind: QueryToken, Principal: Principal{UserPrincipal, user}, Role: Role(role), Project: project}, err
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
