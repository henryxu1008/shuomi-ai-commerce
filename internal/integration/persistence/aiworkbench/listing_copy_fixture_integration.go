//go:build integration

package aiworkbenchpersistence

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

func InstallListingCopyIntegrationFixture(db *gorm.DB) error {
	return db.Exec(listingCopyFixtureSchema).Error
}

const listingCopyFixtureSchema = `
		CREATE TABLE ai_workbench.isolated_listing_copy_plans (
			organization_id text NOT NULL, actor_id text NOT NULL, conversation_id uuid NOT NULL, command_key uuid NOT NULL,
			version text NOT NULL, subject jsonb NOT NULL, language text NOT NULL, selling_points_count int NOT NULL,
			fields jsonb NOT NULL,
			PRIMARY KEY (organization_id,actor_id,command_key),
			FOREIGN KEY (organization_id,actor_id,conversation_id,command_key)
				REFERENCES ai_workbench.commands (organization_id,actor_id,conversation_id,idempotency_key)
		);
		CREATE TABLE ai_workbench.isolated_listing_copy_claims (
			organization_id text NOT NULL, actor_id text NOT NULL, command_key uuid NOT NULL,
			position int NOT NULL CHECK (position BETWEEN 0 AND 2), action_key uuid NOT NULL,
			continuation boolean NOT NULL, is_claim boolean NOT NULL,
			PRIMARY KEY (organization_id,actor_id,action_key),
			FOREIGN KEY (organization_id,actor_id,command_key)
				REFERENCES ai_workbench.isolated_listing_copy_plans (organization_id,actor_id,command_key)
		);
		CREATE UNIQUE INDEX isolated_listing_copy_one_claim
			ON ai_workbench.isolated_listing_copy_claims (organization_id,actor_id,command_key,position) WHERE is_claim;
	`

// StageOfflineListingCopy creates a plan for the isolated HTTP acceptance test.
func (s *Store) StageOfflineListingCopy(ctx context.Context, scope aiworkbench.Scope, chat, key string,
	input aiworkbench.MessageInput, prepare aiworkbench.PlanPreparer, points *aiworkbench.ExecutionProposal, pendingReview string,
	description aiworkbench.ExecutionProposal, count int,
) (aiworkbench.PlanningCommand, error) {
	s.isolatedListingCopy = true
	draft := listingCopyDraft{SellingPointsCount: count, Items: [3]listingCopyItem{
		{Reference: "fixture-saved-title"}, {Proposal: points, Reference: pendingReview}, {Proposal: &description},
	}}
	command, _, err := s.appendUser(ctx, scope, chat, key, input, prepare, &draft)
	return command, err
}

func (s *Store) ClaimOfflineListingCopy(ctx context.Context, scope aiworkbench.Scope, chat, key, member, action string,
	continuation bool, authorize func(context.Context, aiworkbench.ExecutionProposal) error,
	run func(context.Context, agent.Scope, agent.Binding, string) (agent.Record, bool, error),
) (string, string, bool, error) {
	claim, err := s.claimListingCopy(ctx, scope, chat, key, member, action, continuation, listingCopyReaders{Authorize: authorize, Run: run})
	return claim.Field.ProposalID, claim.Field.ExecutionKey, claim.MayCreate, err
}
