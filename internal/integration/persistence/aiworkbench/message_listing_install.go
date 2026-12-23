package aiworkbenchpersistence

import (
	"context"
	"fmt"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"gorm.io/gorm"
)

func installMessageListingTables(db *gorm.DB) error {
	sql, err := schemaFiles.ReadFile("message_listing.sql")
	if err != nil {
		return err
	}
	return db.Exec(string(sql)).Error
}

// InstallMessageListings prepares only the message listing tables in an approved Workbench database.
func InstallMessageListings(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget) error {
	return installMessageListings(ctx, db, role, target, listingBindings)
}
func InstallMessageDelivery(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget) error {
	return installMessageListings(ctx, db, role, target, listingDelivery)
}

type listingSchemaMode uint8

const (
	listingBindings listingSchemaMode = iota
	listingDelivery
	listingGoalSelections
	listingGoalImageActions
)

func installMessageListings(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget, mode listingSchemaMode) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" || role != "ai_workbench_runtime" ||
		target.Database == "" || target.Address == "" || target.Port < 1 || target.Port > 65535 {
		return aiworkbench.ErrInvalid
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL lock_timeout='5s'").Error; err != nil {
			return err
		}
		var approved bool
		if err := tx.Raw("SELECT current_database()=? AND host(inet_server_addr())=? AND inet_server_port()=?",
			target.Database, target.Address, target.Port).Scan(&approved).Error; err != nil || !approved {
			return fmt.Errorf("message listing database target: %w", aiworkbench.ErrInvalid)
		}
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':workbench-chat-turn-schema',0))").Error; err != nil {
			return err
		}
		if err := tx.Exec("LOCK TABLE ONLY ai_workbench.messages IN SHARE ROW EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		var owner bool
		if err := tx.Raw(`SELECT n.nspowner=c.relowner AND c.relowner=(current_user::regrole)::oid AND c.relkind='r'
			FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
			WHERE c.oid=to_regclass('ai_workbench.messages')`).Scan(&owner).Error; err != nil || !owner {
			return fmt.Errorf("message listing owner: %w", aiworkbench.ErrInvalid)
		}
		if err := verifyBusinessScopeSchema(ctx, tx); err != nil {
			return err
		}
		if err := validateChatTurnRuntimeRole(tx, role); err != nil {
			return err
		}

		var layout struct{ Bindings, Stages bool }
		if err := tx.Raw(`SELECT to_regclass('ai_workbench.message_listing_bindings') IS NOT NULL AS bindings,
			to_regclass('ai_workbench.message_listing_stages') IS NOT NULL AS stages`).Scan(&layout).Error; err != nil {
			return err
		}
		if layout.Bindings != layout.Stages || mode != listingBindings && !layout.Bindings {
			return fmt.Errorf("partial message listing layout: %w", aiworkbench.ErrUnavailable)
		}
		if layout.Bindings {
			if err := tx.Exec("LOCK TABLE ONLY ai_workbench.message_listing_bindings, ONLY ai_workbench.message_listing_stages IN SHARE UPDATE EXCLUSIVE MODE").Error; err != nil {
				return err
			}
		} else {
			if err := installMessageListingTables(tx); err != nil {
				return err
			}
			if err := tx.Exec("GRANT SELECT, INSERT ON ai_workbench.message_listing_bindings, ai_workbench.message_listing_stages TO ai_workbench_runtime").Error; err != nil {
				return err
			}
		}
		if err := validateWorkbenchPrivilegeBounds(tx, role, []string{"message_listing_bindings", "message_listing_stages"}, nil); err != nil {
			return err
		}
		if err := verifyMessageListingLayout(tx, role); err != nil || mode == listingBindings {
			return err
		}
		if mode == listingGoalImageActions {
			return prepareGoalImageActions(tx, role)
		}
		if mode == listingGoalSelections {
			return prepareListingGoalSelections(tx, role)
		}
		installed, err := hasDeliveryStage(tx)
		if err != nil || installed {
			return err
		}
		if err := tx.Exec("ALTER TABLE ai_workbench.message_listing_stages DROP CONSTRAINT message_listing_stages_kind_check, ADD CONSTRAINT message_listing_stages_kind_check CHECK(kind IN ('transfer','target','plan','draft','publish','delivery_repair'))").Error; err != nil {
			return err
		}
		return verifyMessageListingLayout(tx, role)
	})
}

type messageListingTableContract struct {
	name        string
	columns     string
	constraints []string
}

const deliveryStageCheck = "CHECK (kind = ANY (ARRAY['transfer'::text, 'target'::text, 'plan'::text, 'draft'::text, 'publish'::text, 'delivery_repair'::text]))"

func hasDeliveryStage(tx *gorm.DB) (bool, error) {
	var definition string
	err := tx.Raw("SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conrelid=to_regclass('ai_workbench.message_listing_stages') AND conname='message_listing_stages_kind_check' AND contype='c' AND convalidated").Row().Scan(&definition)
	return pgschema.SchemaConstraintEqual(definition, deliveryStageCheck), err
}
func verifyMessageListingLayout(tx *gorm.DB, role string) error {
	kindCheck := "CHECK (kind = ANY (ARRAY['transfer'::text, 'target'::text, 'plan'::text, 'draft'::text, 'publish'::text]))"
	if delivery, err := hasDeliveryStage(tx); err != nil {
		return err
	} else if delivery {
		kindCheck = deliveryStageCheck
	}
	for _, table := range []messageListingTableContract{
		{
			name:    "message_listing_bindings",
			columns: "message_id:uuid,organization_id:text,owner_user_id:text,conversation_id:uuid,member_id:text,request_key:uuid,selection:jsonb",
			constraints: []string{
				"PRIMARY KEY (message_id)",
				"UNIQUE (organization_id, owner_user_id, request_key)",
				"UNIQUE (organization_id, owner_user_id, message_id)",
				"FOREIGN KEY (organization_id, owner_user_id, conversation_id, message_id) REFERENCES ai_workbench.messages(organization_id, owner_user_id, conversation_id, id)",
				"CHECK (octet_length(member_id) >= 1 AND octet_length(member_id) <= 128)",
				"CHECK (jsonb_typeof(selection) = 'object'::text AND octet_length(selection::text) <= 1024)",
			},
		},
		{
			name:    "message_listing_stages",
			columns: "message_id:uuid,organization_id:text,owner_user_id:text,kind:text,request_key:uuid,fingerprint:text,input:text",
			constraints: []string{
				"PRIMARY KEY (message_id, kind)",
				"UNIQUE (organization_id, owner_user_id, request_key)",
				"FOREIGN KEY (organization_id, owner_user_id, message_id) REFERENCES ai_workbench.message_listing_bindings(organization_id, owner_user_id, message_id)",
				kindCheck,
				"CHECK (fingerprint ~ '^[a-f0-9]{64}$'::text)",
				"CHECK (octet_length(input) >= 2 AND octet_length(input) <= 4096 AND jsonb_typeof(input::jsonb) = 'object'::text)",
			},
		},
	} {
		if err := verifyMessageListingTable(tx, role, table); err != nil {
			return fmt.Errorf("%s: %w", table.name, err)
		}
	}
	return nil
}

func verifyMessageListingTable(tx *gorm.DB, role string, table messageListingTableContract) error {
	return verifyListingTableOwnedBy(tx, role, table, true)
}

// An owner operation must run as the actual table owner. A serving check
// instead compares the table owner with its schema owner from the catalog.
func verifyListingTableOwnedBy(tx *gorm.DB, role string, table messageListingTableContract, ownerSession bool) error {
	qualified := "ai_workbench." + table.name
	var exact bool
	if err := tx.Raw(`SELECT c.relkind='r' AND c.relpersistence='p' AND c.relowner=CASE WHEN ? THEN (current_user::regrole)::oid ELSE (SELECT nspowner FROM pg_namespace WHERE oid=c.relnamespace) END
		AND NOT c.relrowsecurity AND NOT c.relforcerowsecurity
		AND NOT EXISTS (SELECT 1 FROM pg_inherits WHERE inhrelid=c.oid OR inhparent=c.oid)
		AND NOT EXISTS (SELECT 1 FROM pg_trigger WHERE tgrelid=c.oid AND (NOT tgisinternal OR tgenabled<>'O'))
		AND NOT EXISTS (SELECT 1 FROM pg_policy WHERE polrelid=c.oid)
		AND NOT EXISTS (SELECT 1 FROM pg_rewrite WHERE ev_class=c.oid)
		AND NOT EXISTS (SELECT 1 FROM aclexplode(c.relacl) a WHERE a.grantee<>c.relowner AND
			(a.grantee<>(?::regrole)::oid OR a.is_grantable OR a.privilege_type NOT IN ('SELECT','INSERT')))
		AND (SELECT string_agg(a.attname||':'||format_type(a.atttypid,a.atttypmod),',' ORDER BY a.attnum)
			FROM pg_attribute a WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped)=?
		AND NOT EXISTS (SELECT 1 FROM pg_attribute a LEFT JOIN pg_type t ON t.oid=a.atttypid WHERE a.attrelid=c.oid AND a.attnum>0 AND
			(a.attisdropped OR t.oid IS NULL OR NOT a.attnotnull OR a.atthasdef OR a.attidentity<>'' OR a.attgenerated<>'' OR a.attcollation<>t.typcollation OR a.attacl IS NOT NULL))
		AND NOT EXISTS (SELECT 1 FROM pg_index i WHERE i.indrelid=c.oid AND i.indisunique AND
			NOT EXISTS (SELECT 1 FROM pg_constraint k WHERE k.conrelid=c.oid AND k.conindid=i.indexrelid AND k.contype IN ('p','u')))
		FROM pg_class c WHERE c.oid=to_regclass(?)`, ownerSession, role, table.columns, qualified).Scan(&exact).Error; err != nil || !exact {
		return aiworkbench.ErrUnavailable
	}

	return verifyMessageListingConstraints(tx, qualified, table.constraints)
}

func verifyMessageListingConstraints(tx *gorm.DB, qualified string, expectedConstraints []string) error {
	var constraints []struct {
		Definition string
		Valid      bool
	}
	if err := tx.Raw(`SELECT pg_get_constraintdef(k.oid) AS definition,
		k.convalidated AND NOT k.condeferrable AND NOT k.condeferred AND
		(k.contype NOT IN ('p','u') OR (i.indisvalid AND i.indisready AND i.indislive AND i.indisunique AND i.indimmediate)) AS valid
		FROM pg_constraint k LEFT JOIN pg_index i ON i.indexrelid=k.conindid
		WHERE k.conrelid=to_regclass(?)`, qualified).Scan(&constraints).Error; err != nil || len(constraints) != len(expectedConstraints) {
		return aiworkbench.ErrUnavailable
	}
	for _, expected := range expectedConstraints {
		matches := false
		for _, actual := range constraints {
			if actual.Valid && pgschema.SchemaConstraintEqual(actual.Definition, expected) {
				matches = true
				break
			}
		}
		if !matches {
			return fmt.Errorf("constraint %s: %w", expected, aiworkbench.ErrUnavailable)
		}
	}
	return nil
}
