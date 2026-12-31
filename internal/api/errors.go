package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/moez-rd/coralspace/internal/access"
	"github.com/moez-rd/coralspace/internal/project"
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
	{project.ErrDisplayNameTaken, http.StatusConflict, "displayName"},
	{access.ErrUnknownEmail, http.StatusUnprocessableEntity, "ownerEmail"},
	{access.ErrAlreadyOwner, http.StatusConflict, "ownerEmail"},
}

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
		reason := refusal.err.Error()
		if refusal.field == "" {
			return huma.NewError(refusal.status, reason)
		}
		return huma.NewError(refusal.status, reason, &huma.ErrorDetail{Message: reason, Location: "body." + refusal.field})
	}
	slog.ErrorContext(ctx, "request failed", "operation", operation.OperationID, "error", err)
	return huma.Error500InternalServerError(failedRequest)
}
