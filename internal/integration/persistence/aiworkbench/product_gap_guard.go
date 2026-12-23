package aiworkbenchpersistence

import (
	"context"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

// WithProductGapGuard configures a copy for the normal message service. The
// caller must use the provided transaction-bound Store for Workbench reads.
func (s *Store) WithProductGapGuard(check func(context.Context, aiworkbench.Scope, string, aiworkbench.TaskSelection, *Store) error) *Store {
	copy := *s
	copy.checkProductGap = check
	return &copy
}

// A paid planner may have committed its source command without a proposal yet.
// UNKNOWN does not authorize a new attempt. Ordinary (non-gap) requests count
// too: a different message key or field must not hide ongoing product work.
func (s *Store) HasOutstandingProductGapPlan(ctx context.Context, scope aiworkbench.Scope, conversation string, subject aiworkbench.Subject) (bool, error) {
	if s == nil || s.db == nil {
		return false, aiworkbench.ErrUnavailable
	}
	if !validScope(scope) || !validKey(conversation) || subject.Kind != "own_product" ||
		!validKey(subject.ID) || subject.CatalogVersion == "" || subject.PublicationID == "" {
		return false, aiworkbench.ErrInvalid
	}
	identity, err := json.Marshal(subject)
	if err != nil {
		return false, aiworkbench.ErrInvalid
	}
	var pending bool
	err = s.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM ai_workbench.commands
        WHERE organization_id=? AND actor_id=? AND conversation_id=? AND operation=?
          AND state IN (?,?) AND work_scope->'task_selection'->'subject' = CAST(? AS jsonb)
          AND work_scope->'task_selection'->>'capability' = ?
          AND (work_scope->'task_selection'->'parameters' @> '{"title":true}'
               OR work_scope->'task_selection'->'parameters' @> '{"description":true}'
               OR work_scope->'task_selection'->'parameters' @> '{"sellingPoints":true}'))`,
		scope.OrganizationID, scope.ActorID, conversation, messageOperation,
		aiworkbench.PlanningReadyToDispatch, aiworkbench.PlanningUnknown, string(identity), aiworkbench.ContentTaskKind).Scan(&pending).Error
	if err != nil {
		return false, unavailable(err)
	}
	return pending, nil
}
