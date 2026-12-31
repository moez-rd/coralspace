package access

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/moez-rd/coralspace/internal/db"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

var (
	ErrNoAccount        = errors.New("there is no such service account")
	ErrAccountNameTaken = errors.New("another service account of the project has this name")
	ErrNoSecret         = errors.New("the service account has no such secret")
	ErrTwoSecrets       = errors.New("a service account has at most two secrets; revoke one first")
)

// Two, so that a client can move to a new secret while the old one still works.
const maxSecrets = 2

type ServiceAccount struct {
	// Also its client id.
	ID        uuid.UUID
	Name      string
	Enabled   bool
	CreatedAt time.Time
	Secrets   []Secret
}

type Secret struct {
	ID uuid.UUID
	// Its last characters, by which an owner tells two secrets apart.
	Ending    string
	CreatedAt time.Time
	// Nil if it never was.
	LastUsedAt *time.Time
}

func ServiceAccounts(ctx context.Context, queries *sqlc.Queries, project uuid.UUID) ([]ServiceAccount, error) {
	rows, err := queries.ListServiceAccounts(ctx, project)
	if err != nil {
		return nil, fmt.Errorf("list service accounts: %w", err)
	}
	secrets, err := queries.ListServiceAccountSecrets(ctx, project)
	if err != nil {
		return nil, fmt.Errorf("list the secrets of service accounts: %w", err)
	}
	accounts := make([]ServiceAccount, len(rows))
	for i, row := range rows {
		accounts[i] = ServiceAccount{ID: row.ID, Name: row.Name, Enabled: row.Enabled, CreatedAt: row.CreatedAt}
		for _, secret := range secrets {
			if secret.AccountID == row.ID {
				accounts[i].Secrets = append(accounts[i].Secrets, Secret{secret.ID, secret.Ending, secret.CreatedAt, secret.LastUsedAt})
			}
		}
	}
	return accounts, nil
}

func serviceAccount(ctx context.Context, queries *sqlc.Queries, project, id uuid.UUID) (ServiceAccount, error) {
	accounts, err := ServiceAccounts(ctx, queries, project)
	if err != nil {
		return ServiceAccount{}, err
	}
	at := slices.IndexFunc(accounts, func(account ServiceAccount) bool { return account.ID == id })
	if at < 0 {
		return ServiceAccount{}, ErrNoAccount
	}
	return accounts[at], nil
}

// The account has its first secret, which is returned here only.
func CreateServiceAccount(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, name string) (ServiceAccount, string, error) {
	id, err := queries.CreateServiceAccount(ctx, sqlc.CreateServiceAccountParams{ProjectID: project, Name: name})
	if db.IsTaken(err, "service_accounts_name") {
		return ServiceAccount{}, "", ErrAccountNameTaken
	}
	if err != nil {
		return ServiceAccount{}, "", fmt.Errorf("save service account %q: %w", name, err)
	}
	return CreateSecret(ctx, queries, project, id)
}

func EnableServiceAccount(ctx context.Context, queries *sqlc.Queries, project, id uuid.UUID, enabled bool) (ServiceAccount, error) {
	err := queries.EnableServiceAccount(ctx, sqlc.EnableServiceAccountParams{ProjectID: project, ID: id, Enabled: enabled})
	if err != nil {
		return ServiceAccount{}, fmt.Errorf("enable or disable service account %s: %w", id, err)
	}
	return serviceAccount(ctx, queries, project, id)
}

func DeleteServiceAccount(ctx context.Context, queries *sqlc.Queries, project, id uuid.UUID) error {
	deleted, err := queries.DeleteServiceAccount(ctx, sqlc.DeleteServiceAccountParams{ProjectID: project, ID: id})
	if err != nil {
		return fmt.Errorf("delete service account %s: %w", id, err)
	}
	if deleted == 0 {
		return ErrNoAccount
	}
	return takeGrantsOf(ctx, queries, project, Principal{ServiceAccountPrincipal, id})
}

func CreateSecret(ctx context.Context, queries *sqlc.Queries, project, id uuid.UUID) (ServiceAccount, string, error) {
	account, err := serviceAccount(ctx, queries, project, id)
	if err != nil {
		return ServiceAccount{}, "", err
	}
	if len(account.Secrets) == maxSecrets {
		return ServiceAccount{}, "", ErrTwoSecrets
	}
	secret := rand.Text()
	if err := queries.CreateServiceAccountSecret(ctx, sqlc.CreateServiceAccountSecretParams{
		AccountID: id, Hash: hash(secret), Ending: secret[len(secret)-4:],
	}); err != nil {
		return ServiceAccount{}, "", fmt.Errorf("save a secret of service account %s: %w", id, err)
	}
	account, err = serviceAccount(ctx, queries, project, id)
	return account, secret, err
}

func RevokeSecret(ctx context.Context, queries *sqlc.Queries, project, id, secret uuid.UUID) error {
	revoked, err := queries.DeleteServiceAccountSecret(ctx, sqlc.DeleteServiceAccountSecretParams{
		ProjectID: project, AccountID: id, ID: secret,
	})
	if err != nil {
		return fmt.Errorf("revoke a secret of service account %s: %w", id, err)
	}
	if revoked == 0 {
		return ErrNoSecret
	}
	return nil
}
