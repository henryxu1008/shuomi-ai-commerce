package aiworkbenchpersistence

import (
	"context"
	_ "embed"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"gorm.io/gorm"
)

//go:embed chat_turn_upgrade.sql
var chatTurnUpgradeSQL string

// Original current checks are retained here solely to verify the bounded
// installation target; this is not a legacy reader or data migration.
const chatTurnOriginalChecks = `ALTER TABLE ai_workbench.messages DROP CONSTRAINT IF EXISTS messages_message_kind_check; ALTER TABLE ai_workbench.messages ADD CONSTRAINT messages_message_kind_check CHECK (message_kind IN ('TEXT','STORE_OVERVIEW_REF'));
ALTER TABLE ai_workbench.messages DROP CONSTRAINT IF EXISTS messages_check; ALTER TABLE ai_workbench.messages ADD CONSTRAINT messages_check CHECK (((message_kind = 'TEXT' AND store_query_status IS NULL) OR
           (message_kind = 'STORE_OVERVIEW_REF' AND author_kind = 'ASSISTANT' AND content = '店铺概况' AND store_query_status IN ('ALL_NON_DELETED','ACTIVE'))) IS TRUE);
ALTER TABLE ai_workbench.commands DROP CONSTRAINT IF EXISTS commands_route_result_check; ALTER TABLE ai_workbench.commands ADD CONSTRAINT commands_route_result_check CHECK (route_result IS NULL OR route_result IN ('STORE_OVERVIEW','PRODUCT_TASK','CLARIFY'));
ALTER TABLE ai_workbench.commands DROP CONSTRAINT IF EXISTS commands_check; ALTER TABLE ai_workbench.commands ADD CONSTRAINT commands_check CHECK ((operation = 'conversation_create' AND state = 'COMPLETE'
            AND user_message_id IS NULL AND planner_invocation_id IS NULL)
        OR (operation IN ('chat_message_plan','chat_intent_route') AND user_message_id IS NOT NULL
            AND source_sequence IS NOT NULL AND planner_invocation_id IS NOT NULL
            AND member_id IS NOT NULL
            AND work_scope IS NOT NULL
            AND (state = 'FAILED_BEFORE_DISPATCH' OR
                (planner_input_hash IS NOT NULL AND planner_model_profile IS NOT NULL
                 AND planner_started_at IS NOT NULL AND planner_deadline IS NOT NULL)))
        AND (operation <> 'chat_intent_route' OR route_commit_deadline IS NOT NULL OR (state='FAILED_BEFORE_DISPATCH' AND planner_model_profile IS NULL AND planner_input_hash IS NULL AND planner_started_at IS NULL AND planner_deadline IS NULL AND assistant_message_id IS NOT NULL))
        OR (operation = 'chat_store_overview' AND state = 'COMPLETE' AND member_id IS NOT NULL AND user_message_id IS NOT NULL AND source_sequence IS NOT NULL AND assistant_message_id IS NOT NULL AND planner_invocation_id IS NULL AND planner_input_hash IS NULL AND planner_model_profile IS NULL AND route_result = 'STORE_OVERVIEW'));`

// ChatTurnTarget identifies the approved database from the server's own view.
type ChatTurnTarget struct {
	Database string
	Address  string
	Port     int
}

func InstallChatTurnSchema(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" || role != "ai_workbench_runtime" || target.Database == "" || target.Address == "" || target.Port < 1 || target.Port > 65535 {
		return aiworkbench.ErrInvalid
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var approved bool
		if err := tx.Raw(`SELECT COALESCE(current_database()=? AND host(inet_server_addr())=? AND inet_server_port()=?
		    AND current_user<>? AND pg_has_role(current_user, relowner, 'USAGE'), false)
		    FROM pg_class WHERE oid=to_regclass('ai_workbench.commands')`,
			target.Database, target.Address, target.Port, role).Scan(&approved).Error; err != nil || !approved {
			return fmt.Errorf("chat turn target or owner: %w", aiworkbench.ErrInvalid)
		}
		if err := tx.Exec("SET LOCAL lock_timeout='5s'").Error; err != nil {
			return err
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':workbench-chat-turn-schema',0))").Error; err != nil {
			return err
		}
		if err := validateChatTurnRuntimeRole(tx, role); err != nil {
			return err
		}
		layout, err := chatTurnLayout(tx)
		if err != nil {
			return err
		}
		if layout == 1 {
			return installExistingChatTurnLayout(tx, role)
		}
		for _, check := range []struct{ Table, Name, Definition string }{
			{"messages", "messages_message_kind_check", `CHECK ((message_kind = ANY (ARRAY['TEXT'::text, 'STORE_OVERVIEW_REF'::text])))`},
			{"messages", "messages_check", `CHECK (((((message_kind = 'TEXT'::text) AND (store_query_status IS NULL)) OR ((message_kind = 'STORE_OVERVIEW_REF'::text) AND (author_kind = 'ASSISTANT'::text) AND (content = '店铺概况'::text) AND (store_query_status = ANY (ARRAY['ALL_NON_DELETED'::text, 'ACTIVE'::text])))) IS TRUE))`},
			{"commands", "commands_route_result_check", `CHECK (((route_result IS NULL) OR (route_result = ANY (ARRAY['STORE_OVERVIEW'::text, 'PRODUCT_TASK'::text, 'CLARIFY'::text]))))`},
			{"commands", "commands_check", `CHECK ((((operation = 'conversation_create'::text) AND (state = 'COMPLETE'::text) AND (user_message_id IS NULL) AND (planner_invocation_id IS NULL)) OR ((operation = ANY (ARRAY['chat_message_plan'::text, 'chat_intent_route'::text])) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (planner_invocation_id IS NOT NULL) AND (member_id IS NOT NULL) AND (work_scope IS NOT NULL) AND ((state = 'FAILED_BEFORE_DISPATCH'::text) OR ((planner_input_hash IS NOT NULL) AND (planner_model_profile IS NOT NULL) AND (planner_started_at IS NOT NULL) AND (planner_deadline IS NOT NULL))) AND ((operation <> 'chat_intent_route'::text) OR (route_commit_deadline IS NOT NULL) OR ((state = 'FAILED_BEFORE_DISPATCH'::text) AND (planner_model_profile IS NULL) AND (planner_input_hash IS NULL) AND (planner_started_at IS NULL) AND (planner_deadline IS NULL) AND (assistant_message_id IS NOT NULL)))) OR ((operation = 'chat_store_overview'::text) AND (state = 'COMPLETE'::text) AND (member_id IS NOT NULL) AND (user_message_id IS NOT NULL) AND (source_sequence IS NOT NULL) AND (assistant_message_id IS NOT NULL) AND (planner_invocation_id IS NULL) AND (planner_input_hash IS NULL) AND (planner_model_profile IS NULL) AND (route_result = 'STORE_OVERVIEW'::text))))`},
		} {
			var actual struct {
				Definition string
				Validated  bool
			}
			if tx.Raw("SELECT pg_get_constraintdef(oid) AS definition,convalidated AS validated FROM pg_constraint WHERE conrelid=to_regclass(?) AND conname=? AND contype='c'", "ai_workbench."+check.Table, check.Name).Scan(&actual).Error != nil || !actual.Validated || !pgschema.SchemaConstraintEqual(actual.Definition, check.Definition) {
				return fmt.Errorf("chat turn target check %s.%s: %w", check.Table, check.Name, aiworkbench.ErrUnavailable)
			}
		}
		if err := tx.Exec(chatTurnUpgradeSQL).Error; err != nil {
			return err
		}
		if err := tx.Exec("GRANT UPDATE(tool_state,tool_key) ON ai_workbench.commands TO ai_workbench_runtime").Error; err != nil {
			return err
		}
		if err := validateBoundedWorkbenchPrivileges(tx, role); err != nil {
			return err
		}
		if !(&Store{db: tx}).CanChatTurns(ctx) {
			return aiworkbench.ErrUnavailable
		}
		return nil
	})
}

func validateChatTurnRuntimeRole(tx *gorm.DB, role string) error {
	if err := validateRuntimeRoleIdentity(tx, role); err != nil {
		return err
	}
	member, err := hasRoleMembership(tx, role)
	if err != nil || member {
		return aiworkbench.ErrInvalid
	}
	unsafe, err := hasCrossOwnerRelationPrivilege(tx, role)
	if err != nil || unsafe {
		return aiworkbench.ErrInvalid
	}
	return validateBoundedWorkbenchPrivileges(tx, role)
}

func installExistingChatTurnLayout(tx *gorm.DB, role string) error {
	inputConstraint := chatTurnInputConstraint
	if canChatTurnLayout(tx, inputConstraint) {
		if hasDirectContentCommandShape(tx) {
			return verifyChatTurnUpgradeBoundary(tx)
		}
	} else {
		inputConstraint = chatTurnV1InputConstraint
		if !canChatTurnLayout(tx, inputConstraint) {
			return aiworkbench.ErrUnavailable
		}
	}
	// Keep the constraint validation and related catalog/ACL checks on the
	// same locked layout. Do not lock inheriting relations or rewrite data.
	for _, lock := range []string{
		"LOCK TABLE ONLY ai_workbench.commands IN ACCESS EXCLUSIVE MODE",
		"LOCK TABLE ONLY ai_workbench.messages, ONLY ai_workbench.skill_authoring_drafts IN SHARE UPDATE EXCLUSIVE MODE",
	} {
		if err := tx.Exec(lock).Error; err != nil {
			return err
		}
	}
	if !canChatTurnLayout(tx, inputConstraint) {
		return aiworkbench.ErrUnavailable
	}
	if err := verifyChatTurnUpgradeBoundary(tx); err != nil {
		return err
	}
	if err := validateChatTurnRuntimeRole(tx, role); err != nil {
		return err
	}
	if inputConstraint == chatTurnV1InputConstraint {
		if err := tx.Exec(`ALTER TABLE ai_workbench.commands DROP CONSTRAINT commands_turn_input_check,
			ADD CONSTRAINT commands_turn_input_check ` + chatTurnInputConstraint).Error; err != nil {
			return err
		}
	}
	// The locked layout admits only the exact prior and current command shapes.
	if !hasDirectContentCommandShape(tx) {
		if err := tx.Exec(`ALTER TABLE ONLY ai_workbench.commands DROP CONSTRAINT ai_workbench_command_shape,
			ADD CONSTRAINT ai_workbench_command_shape ` + directContentCommandShape).Error; err != nil {
			return err
		}
	}
	if !canChatTurnLayout(tx, chatTurnInputConstraint) || !hasDirectContentCommandShape(tx) {
		return aiworkbench.ErrUnavailable
	}
	if err := verifyChatTurnUpgradeBoundary(tx); err != nil {
		return err
	}
	return validateChatTurnRuntimeRole(tx, role)
}

func verifyChatTurnUpgradeBoundary(tx *gorm.DB) error {
	var exact bool
	if err := tx.Raw(`SELECT (SELECT count(DISTINCT pg_get_constraintdef(c.oid))=2
	    FROM pg_constraint c JOIN pg_index i ON i.indexrelid=c.conindid
	    WHERE c.conrelid='ai_workbench.commands'::regclass AND c.contype='u'
	      AND c.convalidated AND NOT c.condeferrable AND i.indisvalid AND i.indisready
	      AND pg_get_constraintdef(c.oid) IN (
	        'UNIQUE (organization_id, actor_id, conversation_id, idempotency_key)',
	        'UNIQUE (organization_id, actor_id, conversation_id, tool_key)'))
	  AND EXISTS (
	    SELECT 1 FROM pg_constraint c
	    WHERE c.conrelid='ai_workbench.commands'::regclass AND c.contype='c'
	      AND c.conname='commands_work_scope_check' AND c.convalidated
	      AND pg_get_constraintdef(c.oid)='CHECK (((work_scope IS NULL) OR (octet_length((work_scope)::text) <= 1024)))')
	  AND NOT EXISTS (
	    SELECT 1 FROM pg_constraint c JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=ANY(c.conkey)
	    WHERE c.contype='c' AND (
	      (c.conrelid='ai_workbench.commands'::regclass
	        AND a.attname IN ('turn_input','tool_state','tool_key','work_scope','planner_invocation_id')
	        AND c.conname NOT IN ('commands_turn_input_check','commands_tool_state_check','commands_work_scope_check','ai_workbench_turn_tool','ai_workbench_command_shape'))
	      OR (c.conrelid='ai_workbench.messages'::regclass
	        AND a.attname='turn_key' AND c.conname<>'ai_workbench_message_presentation')))
	  AND NOT EXISTS (
	    SELECT 1 FROM pg_inherits
	    WHERE inhrelid IN ('ai_workbench.commands'::regclass,'ai_workbench.messages'::regclass,'ai_workbench.skill_authoring_drafts'::regclass)
	       OR inhparent IN ('ai_workbench.commands'::regclass,'ai_workbench.messages'::regclass,'ai_workbench.skill_authoring_drafts'::regclass))
	  AND NOT EXISTS (
	    SELECT 1 FROM pg_trigger WHERE NOT tgisinternal
	      AND tgrelid IN ('ai_workbench.commands'::regclass,'ai_workbench.messages'::regclass,'ai_workbench.skill_authoring_drafts'::regclass))
	  AND NOT EXISTS (
	    SELECT 1 FROM pg_attribute WHERE NOT attisdropped AND (atthasdef OR attgenerated<>'' OR attidentity<>'')
	    AND ((attrelid='ai_workbench.commands'::regclass AND attname IN ('turn_input','tool_state','tool_key'))
	      OR (attrelid='ai_workbench.messages'::regclass AND attname='turn_key')))`).Scan(&exact).Error; err != nil {
		return err
	}
	if !exact {
		return aiworkbench.ErrUnavailable
	}
	return nil
}
