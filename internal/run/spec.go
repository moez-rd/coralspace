package run

import (
	"context"
	"encoding/json"
	"time"
	"uuid"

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
	Namespace  string         `json:"namespace"`
	Connection SpecConnection `json:"connection"`
	Limits     struct {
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

func (s Spec) secrets() []string {
	secrets := []string{s.Catalog.Token}
	if s.Connection.Secret != "" {
		secrets = append(secrets, s.Connection.Secret)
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
	spec.Catalog.Name, spec.Catalog.URI = run.CatalogName, r.catalog
	spec.Catalog.Warehouse, spec.Catalog.Token = row.Project+"/"+run.CatalogName, token
	spec.Limits.MemoryMiB, spec.Limits.TimeLimitSeconds = run.MemoryMib, run.TimeLimitSeconds
	return spec, nil
}
