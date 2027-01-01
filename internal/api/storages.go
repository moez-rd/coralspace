package api

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/storage"
)

type Storage struct {
	Kind              string     `json:"kind" enum:"built_in,s3" doc:"built_in comes with the platform and serves every project. s3 is registered by the project."`
	Name              string     `json:"name,omitempty" doc:"Of a registered storage."`
	Endpoint          string     `json:"endpoint"`
	PublishedEndpoint string     `json:"publishedEndpoint,omitempty" doc:"Where engines outside the platform reach the built-in storage."`
	Region            string     `json:"region"`
	PathStyle         bool       `json:"pathStyle" doc:"Whether the bucket is in the path of a URL, and not in its host."`
	AccessKeyID       string     `json:"accessKeyId,omitempty" doc:"Of a registered storage. No answer holds the secret access key."`
	RoleARN           string     `json:"roleArn,omitempty"`
	Catalogs          []string   `json:"catalogs" doc:"The project's catalogs that keep their files there."`
	CreatedAt         time.Time  `json:"createdAt"`
	KeyReplacedAt     *time.Time `json:"keyReplacedAt,omitempty"`
}

type NewStorage struct {
	Name            string `json:"name" doc:"1 to 40 lowercase letters, digits and _, starting with a letter. Unique in the project, and fixed."`
	Endpoint        string `json:"endpoint" maxLength:"2000" doc:"Starts with https:// or http://. Fixed."`
	Region          string `json:"region,omitempty" maxLength:"63" doc:"us-east-1 if left out. AWS needs it."`
	PathStyle       bool   `json:"pathStyle,omitempty" doc:"Most S3 outside AWS needs it."`
	AccessKeyID     string `json:"accessKeyId" minLength:"1" maxLength:"255"`
	SecretAccessKey string `json:"secretAccessKey" minLength:"1" maxLength:"1000"`
	RoleARN         string `json:"roleArn,omitempty" maxLength:"2048" doc:"The role that the key assumes. AWS needs it."`
}

type NewStorageKey struct {
	AccessKeyID     string `json:"accessKeyId" minLength:"1" maxLength:"255"`
	SecretAccessKey string `json:"secretAccessKey" minLength:"1" maxLength:"1000"`
}

type ofStorage struct {
	Project string `path:"project" doc:"The project's name."`
	Storage string `path:"storage" doc:"The storage's name."`
}

type toStorage[T any] struct {
	Project string `path:"project" doc:"The project's name."`
	Storage string `path:"storage" doc:"The storage's name."`
	Body    T
}

func storageRoutes(api huma.API, projects *project.Projects) {
	tags := []string{"Storage"}

	register(api, huma.Operation{
		OperationID: "list-storages",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/storages",
		Summary:     "List the storage a project can use",
		Description: "For the project's owners. Lists the built-in storage first, then what the project has registered.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[[]Storage], error) {
		listed, err := projects.Storages(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		answer := make([]Storage, len(listed))
		for i, one := range listed {
			answer[i] = projectStorage(one)
		}
		return &body[[]Storage]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID:   "register-storage",
		Method:        http.MethodPost,
		Path:          "/projects/{project}/storages",
		DefaultStatus: http.StatusCreated,
		Summary:       "Register an S3 storage",
		Description:   "For the project's owners. Calls AssumeRole with the key first, and saves nothing if that fails.",
		Tags:          tags,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toProject[NewStorage]) (*body[Storage], error) {
		wanted := input.Body
		registered, err := projects.RegisterStorage(ctx, userOf(ctx), input.Project, storage.NewStorage{
			Name: wanted.Name, Endpoint: wanted.Endpoint, Region: wanted.Region, PathStyle: wanted.PathStyle, RoleARN: wanted.RoleARN,
			Key: storage.AccessKey{ID: wanted.AccessKeyID, Secret: wanted.SecretAccessKey},
		})
		if err != nil {
			return nil, err
		}
		return &body[Storage]{projectStorage(registered)}, nil
	})

	register(api, huma.Operation{
		OperationID: "replace-storage-key",
		Method:      http.MethodPut,
		Path:        "/projects/{project}/storages/{storage}/key",
		Summary:     "Replace the key of a storage",
		Description: "For the project's owners. Calls AssumeRole with the new key first, and keeps the old one if that fails.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound},
	}, func(ctx context.Context, input *toStorage[NewStorageKey]) (*struct{}, error) {
		key := storage.AccessKey{ID: input.Body.AccessKeyID, Secret: input.Body.SecretAccessKey}
		return nil, projects.ReplaceStorageKey(ctx, userOf(ctx), input.Project, input.Storage, key)
	})

	register(api, huma.Operation{
		OperationID: "delete-storage",
		Method:      http.MethodDelete,
		Path:        "/projects/{project}/storages/{storage}",
		Summary:     "Delete a storage",
		Description: "For the project's owners. No catalog may use it. Its buckets and files stay. The name can be used again.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofStorage) (*struct{}, error) {
		return nil, projects.DeleteStorage(ctx, userOf(ctx), input.Project, input.Storage)
	})
}

func projectStorage(s storage.Storage) Storage {
	kind := "s3"
	if s.BuiltIn {
		kind = "built_in"
	}
	return Storage{
		kind, s.Name, s.Endpoint, s.PublishedEndpoint, s.Region, s.PathStyle, s.AccessKeyID, s.RoleARN, s.Catalogs,
		s.CreatedAt, s.KeyReplacedAt,
	}
}
