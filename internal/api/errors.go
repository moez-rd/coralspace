package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/catalog"
	"github.com/moez-rd/coralspace/internal/connection"
	"github.com/moez-rd/coralspace/internal/project"
	"github.com/moez-rd/coralspace/internal/run"
	"github.com/moez-rd/coralspace/internal/sql"
	"github.com/moez-rd/coralspace/internal/storage"
)

const failedRequest = "the request failed; the log of serve says why"

// What an error of the other packages is in HTTP. Its field is the one of the request's body that caused it: the
// console shows the reason there.
var refusals = []struct {
	err    error
	status int
	field  string
}{
	{project.ErrAdminsOnly, http.StatusForbidden, ""},
	{project.ErrOwnersOnly, http.StatusForbidden, ""},
	{project.ErrNotFound, http.StatusNotFound, ""},
	{project.ErrBadName, http.StatusUnprocessableEntity, "name"},
	{project.ErrNameTaken, http.StatusConflict, "name"},
	{project.ErrBadDisplayName, http.StatusUnprocessableEntity, "displayName"},
	{access.ErrUnknownEmail, http.StatusUnprocessableEntity, "ownerEmail"},
	{access.ErrAlreadyOwner, http.StatusConflict, "ownerEmail"},
	{access.ErrAlreadyMember, http.StatusConflict, "email"},
	{access.ErrNotMember, http.StatusNotFound, ""},
	{access.ErrLastOwner, http.StatusConflict, ""},
	{access.ErrNoAccount, http.StatusNotFound, ""},
	{access.ErrAccountNameTaken, http.StatusConflict, "name"},
	{access.ErrNoSecret, http.StatusNotFound, ""},
	{access.ErrTwoSecrets, http.StatusConflict, ""},
	{access.ErrNoGrant, http.StatusNotFound, ""},
	{access.ErrUnknownPrincipal, http.StatusUnprocessableEntity, "principal"},
	{access.ErrOwnerNeedsNone, http.StatusUnprocessableEntity, "principal"},
	{project.ErrBadObject, http.StatusUnprocessableEntity, "object"},
	{project.ErrHoldsCatalogs, http.StatusConflict, ""},
	{catalog.ErrNotFound, http.StatusNotFound, ""},
	{catalog.ErrNameTaken, http.StatusConflict, "name"},
	{catalog.ErrBadName, http.StatusUnprocessableEntity, "name"},
	{catalog.ErrBucketTaken, http.StatusConflict, "bucket"},
	{catalog.ErrNotMade, http.StatusInternalServerError, ""},
	{catalog.ErrNotEmpty, http.StatusConflict, ""},
	{catalog.ErrNoNamespace, http.StatusNotFound, ""},
	{catalog.ErrNoTable, http.StatusNotFound, ""},
	{catalog.ErrMayNotDrop, http.StatusForbidden, ""},
	{connection.ErrNotFound, http.StatusNotFound, ""},
	{connection.ErrNameTaken, http.StatusConflict, "name"},
	{connection.ErrOtherKind, http.StatusUnprocessableEntity, ""},
	{connection.ErrNotGit, http.StatusUnprocessableEntity, ""},
	{errNotOneKind, http.StatusUnprocessableEntity, ""},
	{run.ErrNoTarget, http.StatusNotFound, ""},
	{run.ErrNameTaken, http.StatusConflict, "name"},
	{run.ErrNoRun, http.StatusNotFound, ""},
	{run.ErrEnded, http.StatusConflict, ""},
	{storage.ErrNotFound, http.StatusNotFound, ""},
	{storage.ErrNameTaken, http.StatusConflict, "name"},
	{storage.ErrInUse, http.StatusConflict, ""},
}

var sqlStatus = map[sql.Outcome]int{
	sql.Refused:   http.StatusForbidden,
	sql.Failed:    http.StatusBadRequest,
	sql.Busy:      http.StatusServiceUnavailable,
	sql.TimeLimit: http.StatusGatewayTimeout,
	// Whoever asked is gone.
	sql.Cancelled: http.StatusBadRequest,
}

// For an operation whose body has another name for the field than refusals.
type atField struct {
	error
	field string
}

func (e atField) Unwrap() error { return e.error }

func register[I, O any](api huma.API, operation huma.Operation, answer func(context.Context, *I) (*O, error)) {
	huma.Register(api, operation, func(ctx context.Context, input *I) (*O, error) {
		output, err := answer(ctx, input)
		if err != nil {
			return nil, toHTTP(ctx, operation, err)
		}
		return output, nil
	})
}

func toHTTP(ctx context.Context, operation huma.Operation, err error) error {
	for _, refusal := range refusals {
		if !errors.Is(err, refusal.err) {
			continue
		}
		if refusal.status == http.StatusInternalServerError {
			logFailure(ctx, operation, err)
		}
		reason := refusal.err.Error()
		if at, ok := errors.AsType[atField](err); ok {
			refusal.field = at.field
		}
		return refused(refusal.status, reason, refusal.field)
	}
	if failed, ok := errors.AsType[*connection.RefusedError](err); ok {
		return refused(http.StatusUnprocessableEntity, failed.Reason, failed.Field)
	}
	if failed, ok := errors.AsType[*storage.RefusedError](err); ok {
		return refused(http.StatusUnprocessableEntity, failed.Reason, failed.Field)
	}
	if failed, ok := errors.AsType[*run.RefusedError](err); ok {
		return refused(http.StatusUnprocessableEntity, failed.Reason, failed.Field)
	}
	if failed, ok := errors.AsType[*project.QuotaError](err); ok {
		return refused(http.StatusUnprocessableEntity, failed.Reason, "memoryQuota")
	}
	if used, ok := errors.AsType[*project.UsedError](err); ok {
		return refused(http.StatusConflict, used.Error(), "")
	}
	if failed, ok := errors.AsType[*sql.Failure](err); ok {
		return refused(sqlStatus[failed.Outcome], failed.Reason, "")
	}
	logFailure(ctx, operation, err)
	return huma.Error500InternalServerError(failedRequest)
}

func refused(status int, reason, field string) error {
	if field == "" {
		return huma.NewError(status, reason)
	}
	return huma.NewError(status, reason, &huma.ErrorDetail{Message: reason, Location: "body." + field})
}

func logFailure(ctx context.Context, operation huma.Operation, err error) {
	slog.ErrorContext(ctx, "request failed", "operation", operation.OperationID, "error", err)
}
