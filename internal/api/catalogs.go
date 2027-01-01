package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/storage"
)

type Catalog struct {
	Name      string    `json:"name" doc:"Fixed. Clients and SQL use it."`
	CreatedAt time.Time `json:"createdAt"`
}

type NewCatalog struct {
	Name    string `json:"name" doc:"1 to 40 lowercase letters, digits and _, starting with a letter. Unique in the project, and fixed."`
	Storage string `json:"storage,omitempty" doc:"The name of a storage that the project has registered. The built-in storage if left out."`
	Bucket  string `json:"bucket,omitempty" doc:"An empty bucket of that storage, for when its key may not make one. Left out, the catalog gets a new bucket."`
}

type Namespace struct {
	Name string `json:"name" doc:"1 to 128 lowercase letters, digits and _. Unique in the catalog."`
}

type ofCatalog struct {
	Project string `path:"project" doc:"The project's name."`
	Catalog string `path:"catalog" doc:"The catalog's name."`
}

func catalogRoutes(api huma.API, catalogs *catalog.Catalogs) {
	tags := []string{"Catalogs"}

	register(api, huma.Operation{
		OperationID: "list-catalogs",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/catalogs",
		Summary:     "List a project's catalogs",
		Description: "For its members. Lists the catalogs that the user may read.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofProject) (*body[[]Catalog], error) {
		listed, err := catalogs.List(ctx, userOf(ctx), input.Project)
		if err != nil {
			return nil, err
		}
		answer := make([]Catalog, len(listed))
		for i, one := range listed {
			answer[i] = Catalog(one)
		}
		return &body[[]Catalog]{answer}, nil
	})

	register(api, huma.Operation{
		OperationID:   "create-catalog",
		Method:        http.MethodPost,
		Path:          "/projects/{project}/catalogs",
		DefaultStatus: http.StatusCreated,
		Summary:       "Create a catalog",
		Description: "For the project's owners. First writes, reads and deletes a test file. If a registered storage refuses, " +
			"answers 422 with the reason, at the field bucket if the request must name one.",
		Tags:   tags,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *toProject[NewCatalog]) (*body[Catalog], error) {
		created, err := catalogs.Create(ctx, userOf(ctx), input.Project, catalog.NewCatalog(input.Body))
		if errors.Is(err, storage.ErrNotFound) {
			err = atField{err, "storage"}
		}
		if err != nil {
			return nil, err
		}
		return &body[Catalog]{Catalog(created)}, nil
	})

	register(api, huma.Operation{
		OperationID: "get-catalog",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/catalogs/{catalog}",
		Summary:     "Read a catalog",
		Description: "To a user who may not read it, the catalog does not exist.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofCatalog) (*body[Catalog], error) {
		found, err := catalogs.Get(ctx, userOf(ctx), input.Project, input.Catalog)
		if err != nil {
			return nil, err
		}
		return &body[Catalog]{Catalog(found)}, nil
	})

	register(api, huma.Operation{
		OperationID: "delete-catalog",
		Method:      http.MethodDelete,
		Path:        "/projects/{project}/catalogs/{catalog}",
		Summary:     "Delete a catalog",
		Description: "For the project's owners. The catalog must hold no namespace. Takes the grants on the catalog and on names " +
			"in it. The name can be used again.",
		Tags:   tags,
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, input *ofCatalog) (*struct{}, error) {
		return nil, catalogs.Delete(ctx, userOf(ctx), input.Project, input.Catalog)
	})

	register(api, huma.Operation{
		OperationID: "list-namespaces",
		Method:      http.MethodGet,
		Path:        "/projects/{project}/catalogs/{catalog}/namespaces",
		Summary:     "List a catalog's namespaces",
		Description: "Lists the namespaces that the user may read. Clients create and drop them through the Iceberg REST catalog.",
		Tags:        tags,
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound},
	}, func(ctx context.Context, input *ofCatalog) (*body[[]Namespace], error) {
		names, err := catalogs.Namespaces(ctx, userOf(ctx), input.Project, input.Catalog)
		if err != nil {
			return nil, err
		}
		answer := make([]Namespace, len(names))
		for i, name := range names {
			answer[i] = Namespace{name}
		}
		return &body[[]Namespace]{answer}, nil
	})
}
