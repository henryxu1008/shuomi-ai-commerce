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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// The real Preflight has released its operation lock. Commit just before or
// after reading the proposal, without relying on scheduler timing.
type afterPolicyMiss struct {
	review.Store
	commit    func()
	afterRead bool
}

func (s *afterPolicyMiss) Read(ctx context.Context, scope review.Scope, id string) (review.Record, error) {
	if s.commit != nil {
		commit := s.commit
		s.commit = nil
		if s.afterRead {
			defer commit()
		} else {
			commit()
		}
	}
	return s.Store.Read(ctx, scope, id)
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

	for _, scenario := range []string{"same command", "other key", "changed revision", "source revoked", "member changed", "policy tightened after read", "activation changed after read", "workbench revoked", "workbench authorized"} {
		t.Run(scenario, func(t *testing.T) {
			service, repo, snapshots, _, ctx, base, input := contentPostgresFixture(t)
			if scenario == "workbench revoked" || scenario == "workbench authorized" {
				input.Execution.WorkbenchContextRef = agent.WorkbenchContextRef{Contract: agent.WorkbenchContextContract, ConversationID: "conversation", CommandKey: "message", Digest: input.Execution.Mode.Digest}
			}
			proposal, err := service.CreateFromCandidate(ctx, "agent:"+input.Execution.RunID, input)
			require.NoError(t, err)
			mode := agent.ModeFullAccess
			winner, resolve := contentPolicyFixture(t, repo, snapshots, &mode)
			source, err := repo.sourceReaderFactory(repo.db)
			require.NoError(t, err)
			auth, err := authz.NewListingKitAuthorizer(nil, nil)
			require.NoError(t, err)
			command := review.PolicyAdoptionCommand{ProposalID: proposal.ID, ExpectedRevision: proposal.Revision, Execution: *input.Execution}
			var saved review.View
			scope := review.CandidateExecutionScope{OrganizationID: "org", ActorID: "owner", MemberID: "member"}
			afterRead := scenario == "policy tightened after read" || scenario == "activation changed after read"
			store := &afterPolicyMiss{Store: repo, afterRead: afterRead, commit: func() {
				var decision agent.ExecutionPolicyDecision
				saved, decision, err = winner.Adopt(ctx, "native-apply", command)
				require.NoError(t, err)
				require.Equal(t, agent.PolicyAllow, decision.Outcome)
				require.Equal(t, "applied", saved.State)
				if afterRead {
					mode = agent.ModeReadOnly
				}
				if scenario == "member changed" {
					scope.MemberID = "other"
				}
				if scenario == "source revoked" {
					source.(*contentSourceFixture).denied = true
				}
			}}
			late, err := review.NewPolicyAdoptionService(snapshots, source.(review.SourcePublicationGateway), store, auth, func(context.Context) (review.CandidateExecutionScope, error) {
				return scope, nil
			}, func(ctx context.Context, execution review.ExecutionProvenance, candidate reviewproposal.Candidate, human bool) (review.PolicyProvenance, error) {
				if scenario == "activation changed after read" {
					return review.PolicyProvenance{}, agentconfig.ErrChanged
				}
				return resolve(ctx, execution, candidate, human)
			})
			require.NoError(t, err)
			late.WithWorkbenchAccess(func(context.Context, review.ExecutionProvenance) error {
				if scenario == "workbench revoked" && saved.State == "applied" {
					return review.ErrForbidden
				}
				return nil
			})
			key, request := "native-apply", command
			switch scenario {
			case "other key":
				key = "different"
			case "changed revision":
				request.ExpectedRevision++
			}
			got, decision, err := late.Adopt(ctx, key, request)
			require.Nil(t, store.commit, "test must perform the competing commit")
			if scenario == "same command" || afterRead || scenario == "workbench authorized" {
				require.NoError(t, err)
				require.Equal(t, saved, got)
				require.Equal(t, agent.PolicyAllow, decision.Outcome)
				require.Equal(t, "committed_receipt", decision.Reason)
				require.Empty(t, got.History)
				require.Empty(t, got.Content.Decisions)
			} else {
				want := review.ErrConflict
				if scenario == "source revoked" || scenario == "member changed" || scenario == "workbench revoked" {
					want = review.ErrForbidden
				}
				require.ErrorIs(t, err, want)
				require.Equal(t, agent.PolicyDeny, decision.Outcome)
				require.Empty(t, got)
				if scenario == "changed revision" || scenario == "workbench revoked" || scenario == "member changed" {
					// The initial lookup must enforce the same restrictions.
					got, decision, err = late.Adopt(ctx, key, request)
					require.ErrorIs(t, err, want)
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
