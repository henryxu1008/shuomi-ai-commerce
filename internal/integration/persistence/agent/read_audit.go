package agentpersistence

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Read is actor- and acquisition-scoped. Authorization belongs to the caller;
// possession of a run/request ID never broadens this lookup.
func (s *Store) Read(ctx context.Context, scope agent.Scope, contextID, key string) (agent.Record, error) {
	if s == nil || s.db == nil || !agent.ValidID(scope.OrganizationID) || !agent.ValidID(scope.ActorID) || !agent.ValidID(contextID) || !agent.ValidID(key) {
		return agent.Record{}, agent.ErrInvalid
	}
	var row runRow
	if err := s.db.WithContext(ctx).Where("org = ? AND actor = ? AND context_kind = ? AND context_id = ? AND request_key = ?", scope.OrganizationID, scope.ActorID, "acquisition", contextID, key).Take(&row).Error; err != nil {
		return agent.Record{}, agent.ErrUnavailable
	}
	return decode(row)
}

type toolAuditRow struct {
	RunID, CallID string
	Payload       []byte
}

// Lookup distinguishes an absent run from unavailable storage; callers must
// never treat an uncertain database read as permission to prepare new work.
func (s *Store) Lookup(ctx context.Context, scope agent.Scope, binding agent.Binding, key string) (agent.Record, bool, error) {
	if s == nil || s.db == nil {
		return agent.Record{}, false, agent.ErrUnavailable
	}
	return s.LookupInTransaction(ctx, s.db.WithContext(ctx), scope, binding, key)
}

func (s *Store) LookupInTransaction(ctx context.Context, tx *gorm.DB, scope agent.Scope, binding agent.Binding, key string) (agent.Record, bool, error) {
	if s == nil || tx == nil || !agent.ValidID(scope.OrganizationID) || !agent.ValidID(scope.ActorID) || !binding.Valid() || !agent.ValidID(key) {
		return agent.Record{}, false, agent.ErrInvalid
	}
	var row runRow
	err := tx.WithContext(ctx).Where("org = ? AND actor = ? AND context_kind = ? AND context_id = ? AND request_key = ?", scope.OrganizationID, scope.ActorID, binding.ContextKind, binding.ContextID, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return agent.Record{}, false, nil
	}
	if err != nil {
		return agent.Record{}, false, err
	}
	record, err := decode(row)
	return record, err == nil, err
}

// LookupContext reads an exact retained receipt without inventing a Product
// binding. It keeps the original organization/actor/context/key boundary;
// consumers must authorize the complete decoded binding before disclosure.
func (s *Store) LookupContext(ctx context.Context, scope agent.Scope, kind, contextID, key string) (agent.Record, bool, error) {
	if s == nil || s.db == nil {
		return agent.Record{}, false, agent.ErrUnavailable
	}
	if !agent.ValidID(scope.OrganizationID) || !agent.ValidID(scope.ActorID) || !agent.ValidID(kind) || !agent.ValidID(contextID) || !agent.ValidID(key) {
		return agent.Record{}, false, agent.ErrInvalid
	}
	var row runRow
	err := s.db.WithContext(ctx).Where("org = ? AND actor = ? AND context_kind = ? AND context_id = ? AND request_key = ?", scope.OrganizationID, scope.ActorID, kind, contextID, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return agent.Record{}, false, nil
	}
	if err != nil {
		return agent.Record{}, false, err
	}
	record, err := decode(row)
	return record, err == nil, err
}

// LookupRunID resolves the immutable run identity for the original actor.
// Consumers must still authorize the decoded binding before disclosure.
func (s *Store) LookupRunID(ctx context.Context, scope agent.Scope, runID string) (agent.Record, bool, error) {
	if s == nil || s.db == nil || !agent.ValidID(scope.OrganizationID) || !agent.ValidID(scope.ActorID) || !agent.ValidID(runID) {
		return agent.Record{}, false, agent.ErrInvalid
	}
	var row runRow
	err := s.db.WithContext(ctx).Where("org = ? AND actor = ? AND run_id = ?", scope.OrganizationID, scope.ActorID, runID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return agent.Record{}, false, nil
	}
	if err != nil {
		return agent.Record{}, false, err
	}
	record, err := decode(row)
	return record, err == nil, err
}

func (toolAuditRow) TableName() string { return "product_agent_tool_calls" }

// VisitMessageGoalRuns reads one bounded usage page. Decode one retained
// envelope at a time, and leave unverifiable rows without a projection.
func (s *Store) VisitMessageGoalRuns(ctx context.Context, scope agent.Scope, member string, ids []string, visit func(agent.Record)) error {
	if s == nil || s.db == nil || ctx == nil || visit == nil || len(ids) == 0 || len(ids) > 50 ||
		!agent.ValidID(scope.OrganizationID) || !agent.ValidID(scope.ActorID) || !agent.ValidID(member) {
		return agent.ErrInvalid
	}
	for _, id := range ids {
		if !agent.ValidID(id) {
			return agent.ErrInvalid
		}
	}
	db := s.db.WithContext(ctx)
	rows, err := db.Model(&runRow{}).
		Where("org = ? AND actor = ? AND context_kind = ? AND request_key = context_id AND run_id IN ? AND length(payload) <= ?",
			scope.OrganizationID, scope.ActorID, agent.MessageGoalContextKind, ids, agent.MaxStateBytes).
		Limit(len(ids)).Rows()
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var row runRow
		if err := db.ScanRows(rows, &row); err != nil {
			return err
		}
		r, err := decode(row)
		if err == nil && r.State.Request.Binding.MessageGoal.MemberID == member {
			visit(r)
		}
	}
	return rows.Err()
}

// RecordToolCall persists the existing safe audit envelope with this run owner.
// It contains hashes/correlation, never tool arguments or raw source/model text.
func (s *Store) RecordToolCall(ctx context.Context, audit commercetool.AuditRecord) error {
	if s == nil || s.db == nil || !agent.ValidID(audit.CallID) || !agent.ValidID(audit.AgentRunID) || audit.StartedAt.IsZero() || audit.FinishedAt.IsZero() {
		return agent.ErrInvalid
	}
	raw, err := json.Marshal(audit)
	if err != nil || len(raw) > 8192 {
		return agent.ErrInvalid
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var run runRow
		if err := tx.Where("run_id = ? AND org = ? AND actor = ? AND context_id = ?", audit.AgentRunID, audit.TenantID, audit.UserID, audit.BusinessTaskID).Take(&run).Error; err != nil {
			return agent.ErrConflict
		}
		row := toolAuditRow{RunID: audit.AgentRunID, CallID: audit.CallID, Payload: raw}
		created := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if created.Error != nil {
			return created.Error
		}
		if created.RowsAffected == 1 {
			return nil
		}
		var existing toolAuditRow
		if err := tx.Where("run_id = ? AND call_id = ?", row.RunID, row.CallID).Take(&existing).Error; err != nil {
			return err
		}
		if !bytes.Equal(existing.Payload, raw) {
			return agent.ErrConflict
		}
		return nil
	})
}

var _ commercetool.AuditRecorder = (*Store)(nil)
