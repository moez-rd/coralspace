package run

import (
	"context"
	"encoding/json"
	"time"
	"uuid"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/db/sqlc"
	"github.com/moez-rd/coralspace/internal/tool"
)

// Raise it with every change that a tool must know of: docs/run-contract.md.
const contractVersion = 1

// What a tool reads on its standard input: docs/run-contract.md. It holds secrets, so it is made for the launcher that
// claims the run, and kept nowhere.
type Spec struct {
	Contract int `json:"contract"`
	Run      struct {
		Number int64 `json:"number"`
	} `json:"run"`
	Project struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
	} `json:"project"`
	Target struct {
		Kind tool.Kind `json:"kind"`
		Name string    `json:"name"`
	} `json:"target"`
	Tool struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"tool"`
	Parameters json.RawMessage `json:"parameters"`
	Catalog    struct {
		Name      string `json:"name"`
		URI       string `json:"uri"`
		Warehouse string `json:"warehouse"`
		Token     string `json:"token"`
	} `json:"catalog"`
	Namespace string `json:"namespace"`
	// Only for an ingestion that may write there.
	NamespaceKey *SpecKey       `json:"namespace_key,omitempty"`
	Connection   SpecConnection `json:"connection"`
	Limits       struct {
		MemoryMiB        int32 `json:"memory_mib"`
		TimeLimitSeconds int32 `json:"time_limit_seconds"`
	} `json:"limits"`
}

type SpecConnection struct {
	Kind   connection.Kind   `json:"kind"`
	Fields connection.Fields `json:"fields"`
	Secret string            `json:"secret,omitempty"`
	// Of a transformation only.
	Ref  *string `json:"ref,omitempty"`
	Path *string `json:"path,omitempty"`
}

type SpecKey struct {
	Endpoint        string    `json:"endpoint"`
	Region          string    `json:"region"`
	PathStyle       bool      `json:"path_style"`
	Bucket          string    `json:"bucket"`
	Prefix          string    `json:"prefix"`
	AccessKeyID     string    `json:"access_key_id"`
	SecretAccessKey string    `json:"secret_access_key"`
	SessionToken    string    `json:"session_token"`
	ExpiresAt       time.Time `json:"expires_at"`
}

func (s Spec) secrets() []string {
	secrets := []string{s.Catalog.Token}
	if s.Connection.Secret != "" {
		secrets = append(secrets, s.Connection.Secret)
	}
	if s.NamespaceKey != nil {
		secrets = append(secrets, s.NamespaceKey.SecretAccessKey, s.NamespaceKey.SessionToken)
	}
	return secrets
}

func (r *Runs) spec(ctx context.Context, queries *sqlc.Queries, row sqlc.GetClaimedRunRow) (Spec, error) {
	run := row.Run
	// Both are there: neither is deleted under a run that has not ended.
	from, secret, err := r.connections.Open(ctx, queries, *run.ConnectionID)
	if err != nil {
		return Spec{}, err
	}
	token, err := r.tokens.IssueToRun(ctx, run.ProjectID, run.Number, *run.RunAsID, time.Duration(run.TimeLimitSeconds)*time.Second)
	if err != nil {
		return Spec{}, err
	}
	spec := Spec{
		Contract: contractVersion, Parameters: run.Parameters, Namespace: run.NamespaceName,
		Connection: SpecConnection{from.Fields.Kind(), from.Fields, secret, run.GitRef, run.GitPath},
	}
	spec.Run.Number = run.Number
	spec.Project.ID, spec.Project.Name = run.ProjectID, row.Project
	spec.Target.Kind, spec.Target.Name = tool.Kind(row.Kind), row.Target
	spec.Tool.Name, spec.Tool.Version = run.Tool, run.ToolVersion
	spec.Catalog.Name, spec.Catalog.URI = run.CatalogName, r.catalogURL
	spec.Catalog.Warehouse, spec.Catalog.Token = row.Project+"/"+run.CatalogName, token
	spec.Limits.MemoryMiB, spec.Limits.TimeLimitSeconds = run.MemoryMib, run.TimeLimitSeconds
	return spec, nil
}

// An ingestion may have files of its own beside the tables, which no key from the catalog opens.
func (r *Runs) namespaceKey(ctx context.Context, run sqlc.Run) (*SpecKey, error) {
	key, err := r.catalogs.NamespaceKey(ctx, access.Bearer{
		Kind:      access.RunToken,
		Principal: access.Principal{Kind: access.ServiceAccountPrincipal, ID: *run.RunAsID},
		Role:      access.Member,
		Project:   run.ProjectID,
		TimeLimit: time.Duration(run.TimeLimitSeconds) * time.Second,
	}, run.CatalogName, run.NamespaceName)
	if err != nil || key == nil {
		return nil, err
	}
	return &SpecKey{
		key.Endpoint, key.Region, key.PathStyle, key.Folder.Bucket, key.Folder.Path + "/",
		key.AccessKeyID, key.SecretAccessKey, key.SessionToken, key.Expires,
	}, nil
}
