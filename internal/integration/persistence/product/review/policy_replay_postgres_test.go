//go:build integration

package reviewpersistence

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	pg "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

// Commit the other transaction after the real Preflight lock is released,
// before the original caller can read the proposal revision.
type afterPolicyMiss struct {
	review.Store
	commit func()
}

func (s *afterPolicyMiss) Preflight(ctx context.Context, op review.Operation) (review.View, bool, error) {
	v, found, err := s.Store.Preflight(ctx, op)
	if err == nil && !found && s.commit != nil {
		commit := s.commit
		s.commit = nil
		commit()
	}
	return v, found, err
}

func TestPolicyAdoptionConcurrentReplayPostgres(t *testing.T) {
	ctx := t.Context()
	password := uuid.NewString()
	db, err := pg.Run(ctx, "postgres:16-alpine", pg.WithDatabase("review"), pg.WithUsername("review"), pg.WithPassword(password), pg.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Terminate(context.Background()) })
	host, err := db.Host(ctx)
	require.NoError(t, err)
	port, err := db.MappedPort(ctx, "5432/tcp")
	require.NoError(t, err)
	t.Setenv("ISSUE382_TEST_DSN", fmt.Sprintf("host=%s port=%s dbname=review user=review password=%s sslmode=disable", host, port.Port(), password))

	for _, scenario := range []string{"same command", "other key", "changed revision", "source revoked", "member changed"} {
		t.Run(scenario, func(t *testing.T) {
			service, repo, snapshots, _, ctx, base, input := contentPostgresFixture(t)
			proposal, err := service.CreateFromCandidate(ctx, "agent:"+input.Execution.RunID, input)
			require.NoError(t, err)
			mode := agent.ModeFullAccess
			winner, _ := contentPolicyFixture(t, repo, snapshots, &mode)
			command := review.PolicyAdoptionCommand{ProposalID: proposal.ID, ExpectedRevision: proposal.Revision, Execution: *input.Execution}
			var saved review.View
			scope := review.CandidateExecutionScope{OrganizationID: "org", ActorID: "owner", MemberID: "member"}
			store := &afterPolicyMiss{Store: repo, commit: func() {
				var decision agent.ExecutionPolicyDecision
				saved, decision, err = winner.Adopt(ctx, "native-apply", command)
				require.NoError(t, err)
				require.Equal(t, agent.PolicyAllow, decision.Outcome)
				require.Equal(t, "applied", saved.State)
				if scenario == "member changed" {
					scope.MemberID = "other"
				}
				if scenario == "source revoked" {
					source, err := repo.sourceReaderFactory(repo.db)
					require.NoError(t, err)
					source.(*contentSourceFixture).denied = true
				}
			}}
			late, _ := contentPolicyWithStore(t, repo, snapshots, &mode, store, &scope)
			key, request := "native-apply", command
			switch scenario {
			case "other key":
				key = "different"
			case "changed revision":
				request.ExpectedRevision++
			}
			got, decision, err := late.Adopt(ctx, key, request)
			require.Nil(t, store.commit, "test must perform the competing commit")
			if scenario == "same command" {
				require.NoError(t, err)
				require.Equal(t, saved, got)
				require.Equal(t, agent.PolicyAllow, decision.Outcome)
				require.Equal(t, "committed_receipt", decision.Reason)
				require.Empty(t, got.History)
				require.Empty(t, got.Content.Decisions)
			} else {
				want := review.ErrConflict
				if scenario == "source revoked" || scenario == "member changed" {
					want = review.ErrForbidden
				}
				require.ErrorIs(t, err, want)
				require.Equal(t, agent.PolicyDeny, decision.Outcome)
				require.Empty(t, got)
				if scenario == "changed revision" {
					// A mismatch must also be denied on the initial lookup.
					got, decision, err = late.Adopt(ctx, key, request)
					require.ErrorIs(t, err, review.ErrConflict)
					require.Equal(t, agent.PolicyDeny, decision.Outcome)
					require.Empty(t, got)
				}
			}
			current, err := snapshots.GetCurrentSnapshot(ctx, base.Identity)
			require.NoError(t, err)
			require.EqualValues(t, 2, current.Version)
			require.Equal(t, "translated title", current.Snapshot.Title)
		})
	}
}
