package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

// WithProductGapGuard installs the ordinary service's lock-free admission.
func (s *Store) WithProductGapGuard(prepare func(context.Context, aiworkbench.Scope, string, aiworkbench.TaskSelection) ([]ProductGapSource, error)) *Store {
	copy := *s
	copy.prepareProductGap = prepare
	return &copy
}

// Called under the original conversation lock. Both reads use only this
// Workbench transaction. Sorted immutable proposals and confirmed task records
// must exactly match what the other owners allowed outside the lock.
func (s *Store) matchProductGapSources(tx *gorm.DB, scope aiworkbench.Scope, conversation string, subject aiworkbench.Subject, observed []ProductGapSource) error {
	pending, err := hasOutstandingProductGapPlan(tx, scope, conversation, subject)
	if err != nil {
		return err
	}
	if pending {
		return aiworkbench.ErrProposalStale
	}
	current, err := s.productGapSources(tx, scope, conversation, subject)
	if err != nil {
		return err
	}
	if !slices.EqualFunc(observed, current, func(a, b ProductGapSource) bool { return reflect.DeepEqual(a, b) }) {
		return aiworkbench.ErrProposalStale
	}
	return nil
}

// A paid planner may have committed its source command without a proposal yet.
// UNKNOWN does not authorize a new attempt. Ordinary (non-gap) requests count
// too: a different message key or field must not hide ongoing product work.
func (s *Store) HasOutstandingProductGapPlan(ctx context.Context, scope aiworkbench.Scope, conversation string, subject aiworkbench.Subject) (bool, error) {
	if s == nil || s.db == nil {
		return false, aiworkbench.ErrUnavailable
	}
	if !validProductGapSource(scope, conversation, subject) {
		return false, aiworkbench.ErrInvalid
	}
	return hasOutstandingProductGapPlan(s.db.WithContext(ctx), scope, conversation, subject)
}

func hasOutstandingProductGapPlan(db *gorm.DB, scope aiworkbench.Scope, conversation string, subject aiworkbench.Subject) (bool, error) {
	identity, err := json.Marshal(subject)
	if err != nil {
		return false, aiworkbench.ErrInvalid
	}
	var pending bool
	err = db.Raw(`SELECT EXISTS (SELECT 1 FROM ai_workbench.commands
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
