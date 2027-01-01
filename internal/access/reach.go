package access

import (
	"context"
	"fmt"
	"uuid"

	"github.com/moez-rd/coralspace/internal/db/sqlc"
)

type Decision int

const (
	// To the principal the object does not exist: the answer must be the one for a name that nothing has.
	Hidden Decision = iota
	// The principal may read the object, but not change it.
	Forbidden
	Allowed
)

// What a principal may do in a project. Read it anew for every request, so that a change of grants counts at the next.
type Reach struct {
	owner    bool
	readOnly bool
	grants   []held
}

type held struct {
	object Object
	level  Level
}

func ReachOf(ctx context.Context, queries *sqlc.Queries, project uuid.UUID, principal Principal, role Role) (Reach, error) {
	if role == Owner {
		return Reach{owner: true}, nil
	}
	rows, err := queries.ListGrantsOfPrincipal(ctx, sqlc.ListGrantsOfPrincipalParams{
		ProjectID: project, PrincipalKind: string(principal.Kind), PrincipalID: principal.ID,
	})
	if err != nil {
		return Reach{}, fmt.Errorf("read the grants of %s %s: %w", principal.Kind, principal.ID, err)
	}
	reach := Reach{grants: make([]held, len(rows))}
	for i, row := range rows {
		reach.grants[i] = held{Object{row.CatalogName, row.NamespaceName, row.TableName}, Level(row.Level)}
	}
	return reach, nil
}

func (b Bearer) Reach(ctx context.Context, queries *sqlc.Queries) (Reach, error) {
	reach, err := ReachOf(ctx, queries, b.Project, b.Principal, b.Role)
	reach.readOnly = b.Kind == QueryToken
	return reach, err
}

// The object need not exist: to make one, a principal takes Write on its name.
func (r Reach) Check(action Level, object Object) Decision {
	sees := r.owner
	for _, grant := range r.grants {
		covered := grant.object.holds(object)
		if covered && grant.level == Write && !r.readOnly {
			return Allowed
		}
		// A catalog or namespace shows as soon as something in it does. Whoever lists what it holds checks each of that.
		sees = sees || covered || object.holds(grant.object)
	}
	switch {
	case r.owner && !r.readOnly, sees && action == Read:
		return Allowed
	case sees:
		return Forbidden
	}
	return Hidden
}

func Readable[T any](reach Reach, all []T, object func(T) Object) []T {
	var readable []T
	for _, one := range all {
		if reach.Check(Read, object(one)) == Allowed {
			readable = append(readable, one)
		}
	}
	return readable
}
