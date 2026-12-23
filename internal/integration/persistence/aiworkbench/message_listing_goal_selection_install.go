package aiworkbenchpersistence

import (
	"context"
	_ "embed"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

//go:embed message_listing_goal_selection.sql
var messageListingGoalSelectionSQL string

func installMessageListingGoalSelectionTable(db *gorm.DB) error {
	return db.Exec(messageListingGoalSelectionSQL).Error
}

// InstallMessageListingGoalSelections only extends a complete, recognized listing schema.
// No historical messages become selections and an existing table is never repaired in place.
func InstallMessageListingGoalSelections(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget) error {
	return installMessageListings(ctx, db, role, target, listingGoalSelections)
}

const goalSelectionName = "message_listing_goal_selections"

func prepareListingGoalSelections(tx *gorm.DB, role string) error {
	var existing bool
	if err := tx.Raw("SELECT to_regclass('ai_workbench.message_listing_goal_selections') IS NOT NULL").Scan(&existing).Error; err != nil {
		return err
	}
	if existing {
		if err := tx.Exec("LOCK TABLE ONLY ai_workbench.message_listing_goal_selections IN SHARE UPDATE EXCLUSIVE MODE").Error; err != nil {
			return err
		}
	} else {
		if err := installMessageListingGoalSelectionTable(tx); err != nil {
			return err
		}
		if err := tx.Exec("GRANT SELECT, INSERT ON ai_workbench.message_listing_goal_selections TO ai_workbench_runtime").Error; err != nil {
			return err
		}
	}
	return verifyGoalSelectionLayout(tx, role)
}

func verifyGoalSelectionLayout(db *gorm.DB, role string) error {
	table := messageListingTableContract{
		name:    goalSelectionName,
		columns: "message_id:uuid,organization_id:text,owner_user_id:text,conversation_id:uuid,member_id:text,item_id:uuid,store_id:uuid,request_key:uuid",
		constraints: []string{
			"PRIMARY KEY (message_id)",
			"UNIQUE (organization_id, owner_user_id, request_key)",
			"FOREIGN KEY (organization_id, owner_user_id, conversation_id, message_id) REFERENCES ai_workbench.messages(organization_id, owner_user_id, conversation_id, id)",
			"CHECK (octet_length(member_id) >= 1 AND octet_length(member_id) <= 128)",
		},
	}
	if err := verifyListingTableOwnedBy(db, role, table, false); err != nil {
		return err
	}
	return validateWorkbenchPrivilegeBounds(db, role, []string{goalSelectionName}, nil)
}

// VerifyMessageListingGoalSelections gates only the new entry point. Runtime never runs DDL.
func VerifyMessageListingGoalSelections(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return aiworkbench.ErrUnavailable
	}
	const role = "ai_workbench_runtime"
	db = db.WithContext(ctx)
	var serving bool
	if err := db.Raw("SELECT current_user=? AND NOT pg_has_role(current_user,(SELECT nspowner FROM pg_namespace WHERE nspname='ai_workbench'),'MEMBER')", role).Scan(&serving).Error; err != nil || !serving {
		return aiworkbench.ErrUnavailable
	}
	if err := validateRuntimeRoleIdentity(db, role); err != nil {
		return aiworkbench.ErrUnavailable
	}
	if member, err := hasRoleMembership(db, role); err != nil || member {
		return aiworkbench.ErrUnavailable
	}
	if err := verifyGoalSelectionLayout(db, role); err != nil {
		return aiworkbench.ErrUnavailable
	}
	return nil
}
