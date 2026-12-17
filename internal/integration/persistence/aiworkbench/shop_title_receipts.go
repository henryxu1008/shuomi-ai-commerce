package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"strconv"

	"gorm.io/gorm"
	sigjson "sigs.k8s.io/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

// VisitShopTitleCandidates visits IDs, not grants, newest first until visit
// signals that enough authorized receipts have been found. A general Chat's
// store lives on the original message, not its conversation. The exact TEXT
// user/assistant pair and a proven single-user-turn window are required here;
// neither earlier message bodies nor earlier product/store owners are read.
// Do not cast untrusted JSON to UUID, numeric or boolean SQL types.
func (s *Store) VisitShopTitleCandidates(ctx context.Context, owner aiworkbench.Scope, member string, shop aiworkbench.SelectedStoreScope, taskID string, visit func(string) (bool, error)) error {
	if s == nil || s.db == nil || ctx == nil || visit == nil || !validScope(owner) || !validName(member) ||
		!validName(shop.StoreID) || shop.Platform != "shopify" || shop.StoreVersion == 0 || shop.ConnectionVersion == 0 ||
		taskID != "" && !validKey(taskID) {
		return aiworkbench.ErrInvalid
	}
	q := s.db.WithContext(ctx).Table("ai_workbench.business_tasks t").
		Joins(`JOIN ai_workbench.conversations c ON (c.id,c.organization_id,c.owner_user_id) =
           (t.conversation_id,t.organization_id,t.owner_user_id)
           AND c.lifecycle='ACTIVE' AND c.business_scope=jsonb_build_object('kind','general','version',?::text)`, aiworkbench.BusinessScopeVersion).
		Joins(`JOIN ai_workbench.execution_proposals p ON (p.id,p.organization_id,p.owner_user_id,p.conversation_id,p.source_user_message_id,p.digest,p.kind)=
           (t.proposal_id,t.organization_id,t.owner_user_id,t.conversation_id,t.source_message_id,t.proposal_digest,t.kind)
           AND p.workbench_context_ref=t.execution_request->'WorkbenchContextRef'`).
		Joins(`JOIN ai_workbench.commands m ON (m.organization_id,m.actor_id,m.conversation_id,m.user_message_id,m.assistant_message_id,m.source_sequence,m.proposal_id)=
            (p.organization_id,p.owner_user_id,p.conversation_id,p.source_user_message_id,p.assistant_message_id,p.source_sequence,p.id)
            AND m.idempotency_key::text=p.workbench_context_ref->>'CommandKey'
            AND p.workbench_context_ref=jsonb_build_object('Contract',?::text,
                'ConversationID',m.conversation_id::text,'CommandKey',m.idempotency_key::text,'Digest',m.scope_digest::text)
            AND m.member_id=? AND m.operation=? AND m.state='COMPLETE' AND m.mode='READY'`, agent.WorkbenchProductTaskContextContract, member, messageOperation).
		Joins(`JOIN ai_workbench.messages u ON (u.id,u.organization_id,u.owner_user_id,u.conversation_id,u.sequence)=
            (m.user_message_id,m.organization_id,m.actor_id,m.conversation_id,m.source_sequence) AND u.author_kind='USER' AND u.message_kind='TEXT'
            JOIN ai_workbench.messages a ON (a.id,a.organization_id,a.owner_user_id,a.conversation_id,a.sequence-1)=
            (m.assistant_message_id,m.organization_id,m.actor_id,m.conversation_id,m.source_sequence) AND a.author_kind='ASSISTANT' AND a.message_kind='TEXT'`).
		Where(`t.organization_id=? AND t.owner_user_id=? AND t.source_kind='CHAT_PROPOSAL' AND t.kind=?
            AND t.target_platform='product' AND p.context_kind='own_product'
            AND jsonb_typeof(p.execution_model_profile)='object'
            AND m.planner_invocation_id IS NULL
            AND m.work_scope->>'direct_content_version'=? AND m.work_scope->'revision_task_id' IS NULL
            AND m.work_scope->'product_task_context'='true'::jsonb
            AND m.work_scope->'history_start_sequence'=to_jsonb(m.source_sequence)
            AND m.work_scope#>>'{task_selection,subject,kind}'='own_product'
            AND m.work_scope#>'{task_selection,parameters}'=p.content_selection
            AND p.content_selection=jsonb_build_object('title',true,'targetLanguage',p.content_selection->'targetLanguage')
            AND jsonb_typeof(p.content_selection->'targetLanguage')='string'`,
			owner.OrganizationID, owner.ActorID, aiworkbench.ContentTaskKind, aiworkbench.DirectContentVersion).
		Where(`m.frozen_scope->'Scope'=c.business_scope AND m.frozen_scope->>'MemberID'=m.member_id
            AND m.frozen_scope#>>'{StoreChoice,Kind}'='store'
            AND m.frozen_scope#>>'{StoreChoice,Store,Platform}'='shopify'
            AND jsonb_typeof(m.frozen_scope#>'{StoreChoice,Store,StoreVersion}')='number'
            AND jsonb_typeof(m.frozen_scope#>'{StoreChoice,Store,ConnectionVersion}')='number'
            AND jsonb_typeof(m.work_scope#>'{store_choice,connectionVersion}')='number'
            AND m.frozen_scope#>>'{StoreChoice,Store,StoreID}'=? AND m.frozen_scope#>>'{StoreChoice,Store,StoreVersion}'=?
            AND m.frozen_scope#>>'{StoreChoice,Store,ConnectionVersion}'=?
            AND m.work_scope#>>'{store_choice,kind}'='store' AND m.work_scope#>>'{store_choice,storeId}'=?
            AND m.work_scope#>>'{store_choice,connectionVersion}'=?
            AND EXISTS (SELECT 1 FROM ai_workbench.commands cc WHERE cc.organization_id=m.organization_id
                AND cc.actor_id=m.actor_id AND cc.conversation_id=m.conversation_id AND cc.member_id=m.member_id
                AND cc.operation=?)`, shop.StoreID, strconv.FormatUint(shop.StoreVersion, 10), strconv.FormatUint(shop.ConnectionVersion, 10),
			shop.StoreID, strconv.FormatUint(shop.ConnectionVersion, 10), createOperation)
	if taskID != "" {
		q = q.Where("t.id=?", taskID)
	}
	// Keep data validation separate from transport errors. The ordinary
	// owner readers deliberately treat a corrupt record as unavailable.
	// Decode the bounded candidates before invoking those readers so a
	// malformed JSON field cannot suppress unrelated valid receipts.
	var rows []struct {
		Task   taskRow         `gorm:"embedded"`
		Frozen json.RawMessage `gorm:"column:frozen_scope;type:jsonb"`
		Work   json.RawMessage `gorm:"column:work_scope;type:jsonb"`
		Limits json.RawMessage `gorm:"column:execution_limits;type:jsonb"`
	}
	// Keep the fetch size independent of the display limit. Even a full
	// batch can fail validation or current product authorization. Seek on
	// the last raw row including malformed rows, and release the DB
	// connection before the visitor consults the original owners.
	const batchSize = 12
	q = q.Select("t.*, m.frozen_scope, m.work_scope, p.execution_limits").
		Order("t.created_at DESC, t.id DESC").Limit(batchSize)
	for {
		if ctx.Err() != nil {
			return aiworkbench.ErrUnavailable
		}
		page := q.Session(&gorm.Session{})
		if len(rows) > 0 {
			last := rows[len(rows)-1].Task
			page = page.Where("(t.created_at, t.id) < (?, ?::uuid)", last.CreatedAt, last.ID)
		}
		rows = nil
		if err := page.Find(&rows).Error; err != nil {
			return unavailable(err)
		}
		for _, row := range rows {
			task, err := recordedTask(row.Task)
			if err != nil {
				continue
			}
			var frozen aiworkbench.FrozenScope
			var cmd aiworkbench.PlanningCommand
			errs, err := sigjson.UnmarshalStrict(row.Frozen, &frozen)
			if err != nil || len(errs) != 0 || frozen.Digest() != task.WorkbenchContextRef.Digest ||
				json.Unmarshal(row.Work, &cmd.WorkScope) != nil || len(row.Limits) > 0 && json.Unmarshal(row.Limits, &agent.Limits{}) != nil {
				continue
			}
			if done, err := visit(task.ID); err != nil || done {
				return err
			}
		}
		if len(rows) < batchSize || taskID != "" {
			return nil
		}
	}
}
