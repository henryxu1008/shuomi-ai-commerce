package aiworkbenchpersistence

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"gorm.io/gorm"
)

// These are the installed PostgreSQL definitions of the current bounded Chat
// extension, checked read-only before new-format traffic is admitted.
const chatTurnInputConstraint = `CHECK (((turn_input IS NULL) OR (((jsonb_typeof(turn_input) = 'object'::text) AND ((turn_input ->> 'version'::text) = ANY (ARRAY['1'::text, '2'::text])) AND (octet_length((turn_input)::text) <= 98304)) IS TRUE)))`

// The only installed input constraint the explicit owner command may replace.
const chatTurnV1InputConstraint = `CHECK (((turn_input IS NULL) OR ((jsonb_typeof(turn_input) = 'object'::text) AND ((turn_input ->> 'version'::text) = '1'::text) AND (octet_length((turn_input)::text) <= 98304))))`

// Existing V2 turns can keep using their exact installed constraint. The canonical
// schema also permits the new, disjoint direct content receipt shape.
const priorChatTurnCommandShape = `CHECK ((((operation = 'conversation_create'::text) AND (state = 'COMPLETE'::text) AND (user_message_id IS NULL) AND (planner_invocation_id IS NULL)) OR ((operation = ANY (ARRAY['chat_message_plan'::text, 'chat_intent_route'::text])) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (planner_invocation_id IS NOT NULL) AND (member_id IS NOT NULL) AND (work_scope IS NOT NULL) AND ((state = 'FAILED_BEFORE_DISPATCH'::text) OR ((planner_input_hash IS NOT NULL) AND (planner_model_profile IS NOT NULL) AND (planner_started_at IS NOT NULL) AND (planner_deadline IS NOT NULL))) AND ((operation <> 'chat_intent_route'::text) OR (route_commit_deadline IS NOT NULL) OR ((state = 'FAILED_BEFORE_DISPATCH'::text) AND (planner_model_profile IS NULL) AND (planner_input_hash IS NULL) AND (planner_started_at IS NULL) AND (planner_deadline IS NULL) AND (assistant_message_id IS NOT NULL)))) OR ((operation = 'chat_store_overview'::text) AND (state = 'COMPLETE'::text) AND (member_id IS NOT NULL) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (assistant_message_id IS NOT NULL) AND (planner_invocation_id IS NULL) AND (planner_input_hash IS NULL) AND (planner_model_profile IS NULL) AND (route_result = 'STORE_OVERVIEW'::text)) OR ((operation = 'chat_intent_route'::text) AND (turn_input IS NOT NULL) AND (jsonb_typeof(((turn_input -> 'input'::text) -> 'skill'::text)) = 'object'::text) AND (state = 'COMPLETE'::text) AND (route_result = 'CREATE_TITLE_SKILL'::text) AND (tool_state IS NOT NULL) AND (member_id IS NOT NULL) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (assistant_message_id IS NOT NULL) AND (planner_invocation_id IS NULL) AND (planner_input_hash IS NULL) AND (planner_model_profile IS NULL) AND (planner_started_at IS NULL) AND (planner_deadline IS NULL) AND (route_commit_deadline IS NULL))))`
const directShapePrefix = `CHECK ((((operation = 'conversation_create'::text) AND (state = 'COMPLETE'::text) AND (user_message_id IS NULL) AND (planner_invocation_id IS NULL)) OR (((operation = 'chat_message_plan'::text) AND (state = 'COMPLETE'::text) AND (mode = 'READY'::text) AND ((work_scope ->> 'direct_content_version'::text) `
const directShapeSuffix = `) AND (frozen_scope IS NOT NULL) AND (scope_digest IS NOT NULL) AND (member_id IS NOT NULL) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (assistant_message_id IS NOT NULL) AND (proposal_id IS NOT NULL) AND (terminal_digest IS NOT NULL) AND (committed_at IS NOT NULL) AND (planner_invocation_id IS NULL) AND (planner_input_hash IS NULL) AND (planner_model_profile IS NULL) AND (planner_started_at IS NULL) AND (planner_deadline IS NULL) AND (route_commit_deadline IS NULL) AND (route_result IS NULL)) IS TRUE) OR ((operation = ANY (ARRAY['chat_message_plan'::text, 'chat_intent_route'::text])) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (planner_invocation_id IS NOT NULL) AND ((work_scope -> 'direct_content_version'::text) IS NULL) AND (member_id IS NOT NULL) AND (work_scope IS NOT NULL) AND ((state = 'FAILED_BEFORE_DISPATCH'::text) OR ((planner_input_hash IS NOT NULL) AND (planner_model_profile IS NOT NULL) AND (planner_started_at IS NOT NULL) AND (planner_deadline IS NOT NULL))) AND ((operation <> 'chat_intent_route'::text) OR (route_commit_deadline IS NOT NULL) OR ((state = 'FAILED_BEFORE_DISPATCH'::text) AND (planner_model_profile IS NULL) AND (planner_input_hash IS NULL) AND (planner_started_at IS NULL) AND (planner_deadline IS NULL) AND (assistant_message_id IS NOT NULL)))) OR ((operation = 'chat_store_overview'::text) AND (state = 'COMPLETE'::text) AND (member_id IS NOT NULL) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (assistant_message_id IS NOT NULL) AND (planner_invocation_id IS NULL) AND (planner_input_hash IS NULL) AND (planner_model_profile IS NULL) AND (route_result = 'STORE_OVERVIEW'::text)) OR ((operation = 'chat_intent_route'::text) AND (turn_input IS NOT NULL) AND (jsonb_typeof(((turn_input -> 'input'::text) -> 'skill'::text)) = 'object'::text) AND (state = 'COMPLETE'::text) AND (route_result = 'CREATE_TITLE_SKILL'::text) AND (tool_state IS NOT NULL) AND (member_id IS NOT NULL) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (assistant_message_id IS NOT NULL) AND (planner_invocation_id IS NULL) AND (planner_input_hash IS NULL) AND (planner_model_profile IS NULL) AND (planner_started_at IS NULL) AND (planner_deadline IS NULL) AND (route_commit_deadline IS NULL))))`
const directContentV1Shape = directShapePrefix + `= 'saved-product-content-v1'::text` + directShapeSuffix
const directContentCommandShape = directShapePrefix + `= ANY (ARRAY['saved-product-content-v1'::text, 'saved-product-title-v2'::text])` + directShapeSuffix

// CanPrepareDirectContent checks the installed constraint without changing
// retained schemas or affecting the existing Chat Turn capability.
func (s *Store) CanPrepareDirectContent(ctx context.Context) bool {
	if s == nil || s.db == nil || ctx == nil {
		return false
	}
	return hasDirectContentShape(s.db.WithContext(ctx), true)
}

// An installed v1 layout can still serve other direct purposes. Only the
// explicit schema owner enables new title turns on that database.
func (s *Store) CanPrepareTitleHistory(ctx context.Context) bool {
	return s != nil && s.db != nil && ctx != nil && hasDirectContentCommandShape(s.db.WithContext(ctx))
}

func hasDirectContentCommandShape(db *gorm.DB) bool {
	return hasDirectContentShape(db, false)
}

func hasDirectContentShape(db *gorm.DB, allowV1 bool) bool {
	var definition string
	err := db.Raw(`SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid=to_regclass('ai_workbench.commands') AND conname='ai_workbench_command_shape' AND convalidated`).Scan(&definition).Error
	return err == nil && (pgschema.SchemaConstraintEqual(definition, directContentCommandShape) ||
		allowV1 && pgschema.SchemaConstraintEqual(definition, directContentV1Shape))
}

func verifyChatTurnConstraints(db *gorm.DB, inputConstraint string) bool {
	// Message kind and presentation must match one complete, owner-defined pair.
	if !ownsIntakeMessageChecks(db, true) && !ownsIntakeMessageChecks(db, false) {
		return false
	}
	for _, check := range []struct{ Table, Name, Definition string }{
		{"ai_workbench.commands", "ai_workbench_command_shape", directContentCommandShape},
		{"ai_workbench.messages", "ai_workbench_message_turn", `FOREIGN KEY (organization_id, owner_user_id, conversation_id, turn_key) REFERENCES ai_workbench.commands(organization_id, actor_id, conversation_id, idempotency_key) DEFERRABLE INITIALLY DEFERRED`},
		{"ai_workbench.commands", "ai_workbench_turn_authoring", `FOREIGN KEY (organization_id, actor_id, conversation_id, tool_key) REFERENCES ai_workbench.skill_authoring_drafts(organization_id, actor_id, conversation_id, key)`},
		{"ai_workbench.commands", "ai_workbench_turn_tool", `CHECK (((((tool_key IS NULL) AND (tool_state IS DISTINCT FROM 'BOUND'::text)) OR ((tool_key IS NOT NULL) AND (tool_state = 'BOUND'::text))) AND ((tool_state IS NULL) OR ((turn_input IS NOT NULL) AND (state = 'COMPLETE'::text) AND (route_result = 'CREATE_TITLE_SKILL'::text))) AND ((route_result IS DISTINCT FROM 'CREATE_TITLE_SKILL'::text) OR (turn_input IS NOT NULL))))`},
		{"ai_workbench.commands", "commands_route_result_check", `CHECK (((route_result IS NULL) OR (route_result = ANY (ARRAY['STORE_OVERVIEW'::text, 'PRODUCT_TASK'::text, 'CLARIFY'::text, 'CREATE_TITLE_SKILL'::text]))))`},
		{"ai_workbench.commands", "commands_tool_state_check", `CHECK (((tool_state IS NULL) OR (tool_state = ANY (ARRAY['PENDING'::text, 'BOUND'::text, 'NOT_STARTED'::text]))))`},
		{"ai_workbench.commands", "commands_turn_input_check", inputConstraint},
	} {
		var actual struct {
			Definition string
			Validated  bool
			Triggers   bool
		}
		if db.Raw(`SELECT pg_get_constraintdef(c.oid) AS definition,c.convalidated AS validated,NOT EXISTS(SELECT 1 FROM pg_trigger t WHERE t.tgconstraint=c.oid AND t.tgenabled<>'O') AS triggers FROM pg_constraint c WHERE c.conrelid=to_regclass(?) AND c.conname=?`, check.Table, check.Name).Scan(&actual).Error != nil || !actual.Validated || !actual.Triggers {
			return false
		}
		if !pgschema.SchemaConstraintEqual(actual.Definition, check.Definition) &&
			(check.Name != "ai_workbench_command_shape" || !pgschema.SchemaConstraintEqual(actual.Definition, priorChatTurnCommandShape) &&
				!pgschema.SchemaConstraintEqual(actual.Definition, directContentV1Shape)) {
			return false
		}
	}
	return true
}
