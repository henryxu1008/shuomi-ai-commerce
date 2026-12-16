package aiworkbenchpersistence

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

const ownDraftRuntime = "ai_workbench_runtime"
const ownDraftName = "own_product_intake_draft_revisions"

var ownDraftConstraints = []string{
	"PRIMARY KEY (message_id, revision)",
	"UNIQUE (organization_id, owner_user_id, key)",
	"FOREIGN KEY (organization_id, owner_user_id, conversation_id, message_id) REFERENCES ai_workbench.messages(organization_id, owner_user_id, conversation_id, id)",
	"CHECK (octet_length(member_id) >= 1 AND octet_length(member_id) <= 128)",
	"CHECK (revision > 0)",
	"CHECK (expected = (revision - 1))",
	"CHECK (kind = ANY (ARRAY['edit'::text, 'claim'::text, 'adopt'::text, 'reference'::text]))",
	"CHECK (command_hash ~ '^[0-9a-f]{64}$'::text)",
	"CHECK (model_hash ~ '^[0-9a-f]{64}$'::text)",
	"CHECK (model_revision >= 1 AND model_revision <= revision)",
	"CHECK (save_hash = ''::text OR save_hash ~ '^[0-9a-f]{64}$'::text)",
	"CHECK (octet_length(data) >= 2 AND octet_length(data) <= 2359296 AND jsonb_typeof(data::jsonb) = 'object'::text)",
	"CHECK (octet_length(receipt) <= 16384)",
}

func PrepareOwnDrafts(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" || role != ownDraftRuntime ||
		target.Database == "" || target.Address == "" || target.Port < 1 || target.Port > 65535 {
		return aiworkbench.ErrInvalid
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var allowed bool
		if err := tx.Raw(`SELECT current_database()=? AND host(inet_server_addr())=? AND inet_server_port()=?
			AND EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
			WHERE c.oid=to_regclass('ai_workbench.messages') AND c.relkind='r'
			AND n.nspowner=c.relowner AND c.relowner=(current_user::regrole)::oid)`,
			target.Database, target.Address, target.Port).Scan(&allowed).Error; err != nil || !allowed {
			return aiworkbench.ErrInvalid
		}
		if err := tx.Exec("SET LOCAL lock_timeout='5s'").Error; err != nil {
			return err
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':workbench-chat-turn-schema',0))").Error; err != nil {
			return err
		}
		if err := tx.Exec("LOCK TABLE ONLY ai_workbench.messages IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		if err := validateChatTurnRuntimeRole(tx, role); err != nil {
			return err
		}
		if !ownsIntakeMessageChecks(tx, true) {
			return aiworkbench.ErrUnavailable
		}
		if err := verifyMessageListingTable(tx, role, ownIntakeTableContract); err != nil {
			return err
		}
		var exists bool
		if err := tx.Raw("SELECT to_regclass(?) IS NOT NULL", draftTable).Scan(&exists).Error; err != nil {
			return err
		}
		if exists {
			if err := tx.Exec("LOCK TABLE ONLY " + draftTable + " IN SHARE UPDATE EXCLUSIVE MODE").Error; err != nil {
				return err
			}
		} else {
			if err := InstallOwnDrafts(tx); err != nil {
				return err
			}
			if err := tx.Exec("GRANT SELECT, INSERT ON " + draftTable + " TO ai_workbench_runtime").Error; err != nil {
				return err
			}
		}
		return VerifyOwnDrafts(ctx, tx)
	})
}

// VerifyOwnDrafts uses catalog and effective-grant reads only. The serving
// role can check the same owner-approved layout without schema privileges.
func VerifyOwnDrafts(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return aiworkbench.ErrInvalid
	}
	db = db.WithContext(ctx)
	if err := validateWorkbenchPrivilegeBounds(db, ownDraftRuntime, []string{ownDraftName}, nil); err != nil {
		return err
	}
	const columns = "message_id:uuid,organization_id:text,owner_user_id:text,conversation_id:uuid,member_id:text,revision:bigint,expected:bigint,key:uuid,kind:text,command_hash:text,model_hash:text,model_revision:bigint,request:text,save_hash:text,data:text,receipt:text,created_at:timestamp with time zone:now()"
	var exact bool
	err := db.Raw(`SELECT c.relkind='r' AND c.relpersistence='p' AND c.relowner=n.nspowner
		AND NOT c.relrowsecurity AND NOT c.relforcerowsecurity
		AND NOT EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid=c.oid OR inhparent=c.oid)
		AND NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid=c.oid AND (NOT tgisinternal OR tgenabled<>'O'))
		AND NOT EXISTS (SELECT 1 FROM pg_rewrite WHERE ev_class=c.oid)
		AND NOT EXISTS (SELECT 1 FROM aclexplode(c.relacl) a WHERE a.grantee<>c.relowner AND
			(a.grantee<>(?::regrole)::oid OR a.is_grantable OR a.privilege_type NOT IN ('SELECT','INSERT')))
		AND (SELECT string_agg(a.attname||':'||format_type(a.atttypid,a.atttypmod)||
			COALESCE(':'||pg_get_expr(d.adbin,d.adrelid),''),',' ORDER BY a.attnum)
			FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
			WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped)=?
		AND NOT EXISTS (SELECT 1 FROM pg_attribute a JOIN pg_type t ON t.oid=a.atttypid
			WHERE a.attrelid=c.oid AND a.attnum>0 AND (a.attisdropped OR NOT a.attnotnull
			OR a.attidentity<>'' OR a.attgenerated<>'' OR a.attcollation<>t.typcollation OR a.attacl IS NOT NULL))
		AND (SELECT count(*) FROM pg_index i WHERE i.indrelid=c.oid AND
			NOT EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid=c.oid AND k.conindid=i.indexrelid AND k.contype IN ('p','u')))=1
		AND EXISTS (SELECT 1 FROM pg_index i JOIN pg_class ic ON ic.oid=i.indexrelid JOIN pg_am am ON am.oid=ic.relam
			WHERE i.indrelid=c.oid AND ic.relname='own_product_intake_one_claim' AND am.amname='btree'
			AND i.indisvalid AND i.indisready AND i.indislive AND i.indisunique AND i.indimmediate AND i.indnatts=2 AND i.indnkeyatts=2
			AND pg_get_indexdef(i.indexrelid,1,true)='message_id' AND pg_get_indexdef(i.indexrelid,2,true)='model_hash'
			AND pg_get_expr(i.indpred,i.indrelid)='(kind = ''claim''::text)')
		FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE c.oid=to_regclass(?)`, ownDraftRuntime, columns, draftTable).Scan(&exact).Error
	if err != nil || !exact {
		return aiworkbench.ErrUnavailable
	}
	return verifyMessageListingConstraints(db, draftTable, ownDraftConstraints)
}
