package aiworkbenchpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

const legacyTaskCapabilityCheck = `CHECK ((((kind = 'product.title.optimize'::text) AND (target_platform = ANY (ARRAY['shein'::text, 'temu'::text, 'amazon'::text]))) OR ((kind = 'product.content.localize'::text) AND (target_platform = 'product'::text))))`
const imageTaskCapabilityCheck = `CHECK ((((kind = 'product.title.optimize'::text) AND (target_platform = ANY (ARRAY['shein'::text, 'temu'::text, 'amazon'::text]))) OR ((kind = 'product.content.localize'::text) AND (target_platform = 'product'::text)) OR ((kind = 'product.image.delivery'::text) AND (target_platform = 'product'::text))))`

func (s *Store) CanReadImageTasks(ctx context.Context) bool {
	if s == nil || s.db == nil || ctx == nil {
		return false
	}
	installed, err := imageTaskSchemaInstalled(s.db.WithContext(ctx))
	return err == nil && installed
}

func imageTaskSchemaInstalled(db *gorm.DB) (bool, error) {
	var installed bool
	err := db.Raw(`SELECT
		 EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('ai_workbench.business_tasks') AND conname='ai_workbench_task_source' AND convalidated)
		 AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('ai_workbench.business_tasks') AND conname='ai_workbench_image_task_kind' AND convalidated)
		 AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('ai_workbench.task_action_receipts') AND conname='ai_workbench_image_action_payload' AND convalidated)
		 AND EXISTS (SELECT 1 FROM pg_attribute WHERE attrelid=to_regclass('ai_workbench.task_action_receipts')
		     AND attname='image_payload' AND atttypid='jsonb'::regtype AND NOT attisdropped AND NOT attnotnull)
		 AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('ai_workbench.business_tasks')
		     AND conname='ai_workbench_task_capability' AND convalidated AND pg_get_constraintdef(oid)=?)`, imageTaskCapabilityCheck).Scan(&installed).Error
	return installed, err
}

// InstallImageTasks changes only the existing task/action owner on the
// explicitly selected retained database.
func InstallImageTasks(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" || role != "ai_workbench_runtime" ||
		target.Database == "" || target.Address == "" || target.Port < 1 || target.Port > 65535 {
		return aiworkbench.ErrInvalid
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var approved bool
		if err := tx.Raw(`SELECT current_database()=? AND host(inet_server_addr())=? AND inet_server_port()=? AND current_user<>?
		    AND EXISTS (SELECT 1 FROM pg_class WHERE oid=to_regclass('ai_workbench.business_tasks') AND pg_has_role(current_user, relowner, 'USAGE'))
		    AND EXISTS (SELECT 1 FROM pg_class WHERE oid=to_regclass('ai_workbench.task_action_receipts') AND pg_has_role(current_user, relowner, 'USAGE'))`,
			target.Database, target.Address, target.Port, role).Scan(&approved).Error; err != nil || !approved {
			return aiworkbench.ErrInvalid
		}
		if err := tx.Exec("SET LOCAL lock_timeout='5s'").Error; err != nil {
			return err
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':workbench-image-task-schema',0))").Error; err != nil {
			return err
		}
		if err := validateChatTurnRuntimeRole(tx, role); err != nil {
			return err
		}
		if installed, err := imageTaskSchemaInstalled(tx); err != nil || installed {
			return err
		}
		var baseline bool
		if err := tx.Raw(`SELECT
		    EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('ai_workbench.business_tasks') AND
		     conname='ai_workbench_task_capability' AND convalidated AND pg_get_constraintdef(oid)=?)
		    AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('ai_workbench.business_tasks') AND conname='business_tasks_source_kind_check' AND convalidated)
		    AND EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid=to_regclass('ai_workbench.business_tasks') AND conname='business_tasks_check' AND convalidated)`,
			legacyTaskCapabilityCheck).Scan(&baseline).Error; err != nil || !baseline {
			return aiworkbench.ErrUnavailable
		}
		if err := installImageTaskSchema(tx); err != nil {
			return err
		}
		if installed, err := imageTaskSchemaInstalled(tx); err != nil || !installed {
			return aiworkbench.ErrUnavailable
		}
		return nil
	})
}

// This is called by the existing owner installer. The runtime role does not
// execute DDL. Existing chat and scheduled rows satisfy the expanded checks.
func installImageTaskSchema(db *gorm.DB) error {
	return db.Exec(`
DO $image_task$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'ai_workbench.business_tasks'::regclass AND conname = 'ai_workbench_task_source'
    ) THEN
        RETURN;
    END IF;
    ALTER TABLE ai_workbench.business_tasks
        DROP CONSTRAINT business_tasks_source_kind_check,
        DROP CONSTRAINT business_tasks_check,
        DROP CONSTRAINT ai_workbench_task_capability,
        ALTER COLUMN proposal_digest DROP NOT NULL,
        ADD CONSTRAINT ai_workbench_task_source CHECK (
            (source_kind = 'CHAT_PROPOSAL' AND conversation_id IS NOT NULL AND source_message_id IS NOT NULL AND proposal_id IS NOT NULL AND scheduled_occurrence_id IS NULL AND proposal_digest IS NOT NULL)
            OR (source_kind = 'SCHEDULE_OCCURRENCE' AND conversation_id IS NULL AND source_message_id IS NULL AND proposal_id IS NULL AND scheduled_occurrence_id IS NOT NULL AND proposal_digest IS NOT NULL)
            OR (source_kind = 'PRODUCT_IMAGE_REQUEST' AND conversation_id IS NULL AND source_message_id IS NULL AND proposal_id IS NULL AND scheduled_occurrence_id IS NULL AND proposal_digest IS NULL)),
        ADD CONSTRAINT ai_workbench_task_capability CHECK (
            (kind = 'product.title.optimize' AND target_platform IN ('shein','temu','amazon'))
            OR (kind = 'product.content.localize' AND target_platform = 'product')
            OR (kind = 'product.image.delivery' AND target_platform = 'product')),
        ADD CONSTRAINT ai_workbench_image_task_kind CHECK ((source_kind = 'PRODUCT_IMAGE_REQUEST') = (kind = 'product.image.delivery'));
    ALTER TABLE ai_workbench.task_action_receipts
        ADD COLUMN image_payload jsonb CONSTRAINT ai_workbench_image_action_payload CHECK (
            image_payload IS NULL OR (
                action IN ('start','review') AND jsonb_typeof(image_payload) = 'object' AND
                octet_length(image_payload::text) <= 24576 AND image_payload->>'version' IS NOT NULL));
END
$image_task$;
`).Error
}
