package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"
	"uuid"

	"golang.org/x/oauth2"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

var (
	ErrNoSession       = errors.New("no session")
	ErrEmailUnverified = errors.New("the identity provider has not verified the email")
	ErrEmailTaken      = errors.New("the email belongs to another user")
)

type Access struct {
	database        *db.DB
	provider        *provider
	sessionLifetime time.Duration
}

type User struct {
	ID    uuid.UUID
	Email string
	Name  string
}

// What the browser that starts a sign-in must bring back to finish it.
type Attempt struct {
	State    string
	Nonce    string
	Verifier string
}

// The provider knows the user, but Coralspace does not let them in. The ID token ends their session at the
// provider, without which the next sign-in would silently pick the same account.
type RefusedError struct {
	Reason  error
	IDToken string
}

func (e *RefusedError) Error() string { return e.Reason.Error() }
func (e *RefusedError) Unwrap() error { return e.Reason }

func New(database *db.DB, provider Provider, sessionLifetime time.Duration) *Access {
	return &Access{database: database, provider: newProvider(provider), sessionLifetime: sessionLifetime}
}

func (a *Access) SessionLifetime() time.Duration { return a.sessionLifetime }

func (a *Access) BeginSignIn(ctx context.Context, callbackURL string) (string, Attempt, error) {
	attempt := Attempt{State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier()}
	signInURL, err := a.provider.signInURL(ctx, callbackURL, attempt)
	return signInURL, attempt, err
}

func (a *Access) FinishSignIn(ctx context.Context, callbackURL, code string, attempt Attempt) (session string, err error) {
	who, idToken, err := a.provider.identify(ctx, callbackURL, code, attempt)
	if err != nil {
		return "", err
	}
	if !who.emailVerified || who.email == "" {
		return "", &RefusedError{ErrEmailUnverified, idToken}
	}
	if who.name == "" {
		who.name = who.email
	}

	session = rand.Text()
	err = a.database.Tx(ctx, func(queries *sqlc.Queries) error {
		user, err := queries.SignInUser(ctx, sqlc.SignInUserParams{
			Issuer: who.issuer, Subject: who.subject, Email: who.email, Name: who.name,
		})
		if db.IsTaken(err, "users_email") {
			return &RefusedError{ErrEmailTaken, idToken}
		}
		if err != nil {
			return fmt.Errorf("save the user: %w", err)
		}
		if err := queries.DeleteExpiredSessions(ctx); err != nil {
			return fmt.Errorf("delete expired sessions: %w", err)
		}
		if err := queries.CreateSession(ctx, sqlc.CreateSessionParams{
			TokenHash: hash(session), UserID: user, IDToken: idToken, LifetimeSeconds: a.sessionLifetime.Seconds(),
		}); err != nil {
			return fmt.Errorf("save the session: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return session, nil
}

func (a *Access) SessionUser(ctx context.Context, session string) (User, error) {
	user, err := a.database.GetSessionUser(ctx, hash(session))
	if errors.Is(err, db.ErrNotFound) {
		return User{}, ErrNoSession
	}
	if err != nil {
		return User{}, fmt.Errorf("read the session: %w", err)
	}
	return User(user), nil
}

func (a *Access) SignOut(ctx context.Context, session string) (idToken string, err error) {
	idToken, err = a.database.DeleteSession(ctx, hash(session))
	if errors.Is(err, db.ErrNotFound) {
		return "", ErrNoSession
	}
	if err != nil {
		return "", fmt.Errorf("delete the session: %w", err)
	}
	return idToken, nil
}

// Empty if the provider cannot end its sessions on request.
func (a *Access) ProviderSignOutURL(ctx context.Context, idToken, returnURL, state string) (string, error) {
	return a.provider.signOutURL(ctx, idToken, returnURL, state)
}

// Of a random value, which nobody can guess from its hash. A password would need a slow hash.
func hash(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}
