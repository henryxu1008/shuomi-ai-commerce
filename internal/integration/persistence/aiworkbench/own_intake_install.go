package aiworkbenchpersistence

import (
	"context"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"gorm.io/gorm"
)

const oldIntakeKindCheck = `CHECK ((message_kind = ANY (ARRAY['TEXT'::text, 'STORE_OVERVIEW_REF'::text, 'AGENT_SKILL_REF'::text])))`
const oldIntakePresentation = `CHECK (((((message_kind = 'TEXT'::text) AND (store_query_status IS NULL) AND (turn_key IS NULL)) OR ((message_kind = 'STORE_OVERVIEW_REF'::text) AND (author_kind = 'ASSISTANT'::text) AND (content = '店铺概况'::text) AND (store_query_status = ANY (ARRAY['ALL_NON_DELETED'::text, 'ACTIVE'::text])) AND (turn_key IS NULL)) OR ((message_kind = 'AGENT_SKILL_REF'::text) AND (author_kind = 'ASSISTANT'::text) AND (content = '技能草稿'::text) AND (store_query_status IS NULL) AND (turn_key IS NOT NULL))) IS TRUE))`

var intakeKindCheck = strings.Replace(oldIntakeKindCheck, "'AGENT_SKILL_REF'::text]", "'AGENT_SKILL_REF'::text, 'OWN_PRODUCT_INTAKE'::text]", 1)
var intakePresentation = strings.Replace(oldIntakePresentation, ")) IS TRUE))",
	") OR ((message_kind = 'OWN_PRODUCT_INTAKE'::text) AND (author_kind = 'USER'::text) AND (content = '添加自有商品'::text) AND (store_query_status IS NULL) AND (turn_key IS NULL))) IS TRUE))", 1)

var ownIntakeTableContract = messageListingTableContract{
	name:    "message_own_product_intakes",
	columns: "message_id:uuid,organization_id:text,owner_user_id:text,conversation_id:uuid,member_id:text,request_key:uuid,input_hash:text,input:text,created_at:timestamp with time zone",
	constraints: []string{
		"PRIMARY KEY (message_id)",
		"UNIQUE (organization_id, owner_user_id, request_key)",
		"FOREIGN KEY (organization_id, owner_user_id, conversation_id, message_id) REFERENCES ai_workbench.messages(organization_id, owner_user_id, conversation_id, id)",
		"CHECK (octet_length(member_id) >= 1 AND octet_length(member_id) <= 128)",
		"CHECK (input_hash ~ '^[0-9a-f]{64}$'::text)",
		"CHECK (octet_length(input) >= 2 AND octet_length(input) <= 2359296 AND jsonb_typeof(input::jsonb) = 'object'::text)",
	},
}

func ownsIntakeMessageChecks(db *gorm.DB, existing bool) bool {
	var checks []struct {
		Name, Definition string
	}
	if db.Raw(`SELECT conname AS name,pg_get_constraintdef(oid) AS definition FROM pg_constraint
		WHERE conrelid=to_regclass('ai_workbench.messages') AND contype='c' AND convalidated
        AND NOT EXISTS (SELECT 1 FROM pg_trigger t WHERE t.tgconstraint=pg_constraint.oid AND t.tgenabled<>'O')
		AND conname IN ('messages_message_kind_check','ai_workbench_message_presentation') ORDER BY conname`).
		Scan(&checks).Error != nil || len(checks) != 2 {
		return false
	}
	presentation, kind := oldIntakePresentation, oldIntakeKindCheck
	if existing {
		presentation, kind = intakePresentation, intakeKindCheck
	}
	return pgschema.SchemaConstraintEqual(checks[0].Definition, presentation) &&
		pgschema.SchemaConstraintEqual(checks[1].Definition, kind)
}

// InstallOwnIntake prepares only the approved retained Workbench target.
func InstallOwnIntake(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" || role != "ai_workbench_runtime" ||
		target.Database == "" || target.Address == "" || target.Port < 1 || target.Port > 65535 {
		return aiworkbench.ErrInvalid
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL lock_timeout='5s'").Error; err != nil {
			return err
		}
		var allowed bool
		if err := tx.Raw("SELECT current_database()=? AND host(inet_server_addr())=? AND inet_server_port()=?",
			target.Database, target.Address, target.Port).Scan(&allowed).Error; err != nil || !allowed {
			return aiworkbench.ErrInvalid
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':workbench-chat-turn-schema',0))").Error; err != nil {
			return err
		}
		if err := tx.Exec("LOCK TABLE ONLY ai_workbench.messages IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		if err := tx.Raw(`SELECT n.nspowner=c.relowner AND c.relowner=(current_user::regrole)::oid AND c.relkind='r'
			FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE c.oid=to_regclass('ai_workbench.messages')`).
			Scan(&allowed).Error; err != nil || !allowed {
			return aiworkbench.ErrInvalid
		}
		if err := validateChatTurnRuntimeRole(tx, role); err != nil {
			return err
		}
		var existing bool
		if err := tx.Raw("SELECT to_regclass('ai_workbench.message_own_product_intakes') IS NOT NULL").Scan(&existing).Error; err != nil {
			return err
		}
		if !ownsIntakeMessageChecks(tx, existing) {
			return aiworkbench.ErrUnavailable
		}
		if existing {
			if err := tx.Exec("LOCK TABLE ONLY ai_workbench.message_own_product_intakes IN SHARE UPDATE EXCLUSIVE MODE").Error; err != nil {
				return err
			}
		}
		if !existing {
			if err := tx.Exec("ALTER TABLE ai_workbench.messages DROP CONSTRAINT messages_message_kind_check, DROP CONSTRAINT ai_workbench_message_presentation, ADD CONSTRAINT messages_message_kind_check " +
				intakeKindCheck + ", ADD CONSTRAINT ai_workbench_message_presentation " + intakePresentation).Error; err != nil {
				return err
			}
			if err := installOwnIntakeTable(tx); err != nil {
				return err
			}
			if err := tx.Exec("GRANT SELECT, INSERT ON ai_workbench.message_own_product_intakes TO ai_workbench_runtime").Error; err != nil {
				return err
			}
		}
		if err := validateWorkbenchPrivilegeBounds(tx, role, []string{ownIntakeTableContract.name}, nil); err != nil {
			return err
		}
		return verifyMessageListingTable(tx, role, ownIntakeTableContract)
	})
}
