package aiworkbenchpersistence

import (
	"context"
	_ "embed"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

//go:embed message_listing_goal_image_action.sql
var goalImageActionSQL string

// Explicit opt-in only. Neither existing goals nor ordinary listing bindings
// need this extension; installing it must not create or modify any goal.
func InstallMessageListingGoalImageActions(ctx context.Context, db *gorm.DB, role string, target ChatTurnTarget) error {
	return installMessageListings(ctx, db, role, target, listingGoalImageActions)
}

func prepareGoalImageActions(tx *gorm.DB, role string) error {
	if err := tx.Exec("LOCK TABLE ONLY " + goalTable + " IN SHARE UPDATE EXCLUSIVE MODE").Error; err != nil {
		return err
	}
	if err := verifyGoalSelectionLayout(tx, role); err != nil {
		return err
	}
	var exists bool
	if err := tx.Raw("SELECT to_regclass(?) IS NOT NULL", goalImageActionTable).Row().Scan(&exists); err != nil {
		return err
	}
	if exists {
		if err := tx.Exec("LOCK TABLE ONLY " + goalImageActionTable + " IN SHARE UPDATE EXCLUSIVE MODE").Error; err != nil {
			return err
		}
	} else {
		if err := tx.Exec(goalImageActionSQL).Error; err != nil {
			return err
		}
		if err := tx.Exec("GRANT SELECT, INSERT ON " + goalImageActionTable + " TO ai_workbench_runtime").Error; err != nil {
			return err
		}
	}
	return verifyGoalImageActionLayout(tx, role)
}

func verifyGoalImageActionLayout(tx *gorm.DB, role string) error {
	table := messageListingTableContract{
		name:    goalImageActionName,
		columns: "message_id:uuid,item_version:bigint,stage:text,request_key:uuid,input:text",
		constraints: []string{
			"FOREIGN KEY (message_id) REFERENCES ai_workbench.message_listing_goal_selections(message_id)",
			"CHECK (item_version > 0)",
			"CHECK (stage = ANY (ARRAY['prepare'::text, 'confirm'::text, 'approve'::text]))",
			"UNIQUE (request_key)",
			"CHECK (octet_length(input) >= 2 AND octet_length(input) <= 16384 AND jsonb_typeof(input::jsonb) = 'object'::text)",
			"PRIMARY KEY (message_id,item_version,stage)",
		},
	}
	if err := verifyListingTableOwnedBy(tx, role, table, false); err != nil {
		return err
	}
	return validateWorkbenchPrivilegeBounds(tx, role, []string{goalImageActionName}, nil)
}

// Serving verifies both the immutable parent and the action attachment; it never runs DDL.
func VerifyMessageListingGoalImageActions(ctx context.Context, db *gorm.DB) error {
	if err := VerifyMessageListingGoalSelections(ctx, db); err != nil {
		return err
	}
	if err := verifyGoalImageActionLayout(db.WithContext(ctx), "ai_workbench_runtime"); err != nil {
		return aiworkbench.ErrUnavailable
	}
	return nil
}
