package api

import (
	"context"
	"net/http"
	"time"
	"uuid"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/project"
)

type ServiceAccount struct {
	ID        uuid.UUID              `json:"id" doc:"Also its client id."`
	Name      string                 `json:"name" doc:"Fixed."`
	Enabled   bool                   `json:"enabled"`
	CreatedAt time.Time              `json:"createdAt"`
	Secrets   []ServiceAccountSecret `json:"secrets" doc:"At most two."`
}

type ServiceAccountSecret struct {
	ID         uuid.UUID  `json:"id"`
	Ending     string     `json:"ending" doc:"The last characters of the secret."`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty" doc:"When a client last got a token with it. Left out if none has."`
}

type NewServiceAccount struct {
	Name string `json:"name" doc:"1 to 40 lowercase letters, digits and _, starting with a letter. Unique in the project, and fixed."`
}

type ServiceAccountChange struct {
	Enabled bool `json:"enabled"`
}

type NewSecret struct {
	Account ServiceAccount `json:"account"`
	Secret  string         `json:"secret" doc:"The new secret. No other answer holds it."`
}

type ofServiceAccount struct {
	Project string    `path:"project" doc:"The project's name."`
	Account uuid.UUID `path:"account" format:"uuid" doc:"The service account's id."`
}

type toServiceAccount[T any] struct {
	Project string    `path:"project" doc:"The project's name."`
	Account uuid.UUID `path:"account" format:"uuid" doc:"The service account's id."`
	Body    T
}

type ofSecret struct {
	Project string    `path:"project" doc:"The project's name."`
	Account uuid.UUID `path:"account" format:"uuid" doc:"The service account's id."`
	Secret  uuid.UUID `path:"secret" format:"uuid" doc:"The secret's id."`
}

func serviceAccountRoutes(api huma.API, projects *project.Projects) {
	tags := []string{"Service accounts"}

	register(api, huma.Operation{
		OperationID: "list-service-accounts",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/service-accounts",
		Summary:     "List a project's service accounts",
		Description: "For its owners.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[[]ServiceAccount], error) {
		accounts, err := projects.ServiceAccounts(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		answer := make([]ServiceAccount, len(accounts))
		for i, one := range accounts {
			answer[i] = serviceAccount(one)
		}
		return &body[[]ServiceAccount]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID:   "create-service-account",
		Method:        http.MethodPost,
		Path:          "/projects/{project}/service-accounts",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a service account",
		Description:   "For the project's owners. The account has its first secret, and reaches nothing until a grant gives it something.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toProject[NewServiceAccount]) (*body[NewSecret], error) {
		created, secret, err := projects.CreateServiceAccount(ctx, userOf(ctx), input.Project, input.Body.Name)
		if err != nil {
			return nil, err
		}
		return &body[NewSecret]{NewSecret{serviceAccount(created), secret}}, nil
	})

	register(api, huma.Operation{
		OperationID: "change-service-account",
		Method:      http.MethodPatch,
		Path:        "/projects/{project}/service-accounts/{account}",
		Summary:     "Enable or disable a service account",
		Description: "For the project's owners. A disabled account gets no token, and those it has are refused.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *toServiceAccount[ServiceAccountChange]) (*body[ServiceAccount], error) {
		changed, err := projects.EnableServiceAccount(ctx, userOf(ctx), input.Project, input.Account, input.Body.Enabled)
		if err != nil {
			return nil, err
		}
		return &body[ServiceAccount]{serviceAccount(changed)}, nil
	})

	register(api, huma.Operation{
		OperationID: "delete-service-account",
		Method:      http.MethodDelete,
		Path:        "/projects/{project}/service-accounts/{account}",
		Summary:     "Delete a service account",
		Description: "For the project's owners. Takes its secrets and grants, and its tokens are refused. The name can be used again. " +
			"Refused while an ingestion or a transformation runs as it.",
		Tags:   tags,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofServiceAccount) (*struct{}, error) {
		return nil, projects.DeleteServiceAccount(ctx, userOf(ctx), input.Project, input.Account)
	})

	register(api, huma.Operation{
		OperationID:   "create-service-account-secret",
		Method:        http.MethodPost,
		Path:          "/projects/{project}/service-accounts/{account}/secrets",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a secret of a service account",
		Description:   "For the project's owners. An account has at most two, so that a new one can replace the old without a gap.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofServiceAccount) (*body[NewSecret], error) {
		account, secret, err := projects.CreateSecret(ctx, userOf(ctx), input.Project, input.Account)
		if err != nil {
			return nil, err
		}
		return &body[NewSecret]{NewSecret{serviceAccount(account), secret}}, nil
	})

	register(api, huma.Operation{
		OperationID: "revoke-service-account-secret",
		Method:      http.MethodDelete,
		Path:        "/projects/{project}/service-accounts/{account}/secrets/{secret}",
		Summary:     "Revoke a secret of a service account",
		Description: "For the project's owners. The secret gets no new token. Tokens it got work until they expire, within an hour.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *ofSecret) (*struct{}, error) {
		return nil, projects.RevokeSecret(ctx, userOf(ctx), input.Project, input.Account, input.Secret)
	})
}

func serviceAccount(a access.ServiceAccount) ServiceAccount {
	secrets := make([]ServiceAccountSecret, len(a.Secrets))
	for i, secret := range a.Secrets {
		secrets[i] = ServiceAccountSecret(secret)
	}
	return ServiceAccount{a.ID, a.Name, a.Enabled, a.CreatedAt, secrets}
}
