package reviewpersistence

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/stretchr/testify/require"
)

func draftMember(ctx context.Context, org, actor, member string) context.Context {
	i, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	i.UserID, i.TenantID, i.EffectiveOrganizationID, i.EffectiveMemberID = actor, org, org, member
	return authidentity.WithAuthenticatedIdentity(ctx, i)
}

func TestPostgresPrivateDraftCASAndProposalAdvancement(t *testing.T) {
	service, repo, snapshots, db, ctx, base, input := contentPostgresFixture(t)
	require.NoError(t, InstallDraftSchema(db))
	ctx = draftMember(ctx, "org", "owner", "member")
	proposal, err := service.CreateFromCandidate(ctx, "agent:"+input.Execution.RunID, input)
	require.NoError(t, err)
	read := review.DraftInput{Action: "read", ProductKey: "product", BaseVersion: "1", ExpectedRevision: "1", ExpectedState: "pending"}
	call := func(in review.DraftInput) (review.DraftView, error) {
		return service.Draft(ctx, proposal.ID, "member", in)
	}
	empty, err := call(read)
	require.NoError(t, err)
	require.Equal(t, review.DraftView{DraftVersion: "0"}, empty)
	save := read
	save.Action, save.DraftVersion, save.MutationID, save.Scope = "save", "0", uuid.NewString(), "all"
	save.Values = map[string]string{"title": " ", "description": "", "seo_keywords": "a\nb"}
	got, err := call(save)
	require.NoError(t, err)
	require.Equal(t, review.DraftView{DraftVersion: "1", MutationID: save.MutationID, Scope: save.Scope, Values: save.Values}, got)
	for _, in := range []review.DraftInput{read, save} {
		v, err := call(in)
		require.NoError(t, err)
		require.Equal(t, got, v)
	}
	different := save
	different.Values = map[string]string{"title": "other"}
	_, err = call(different)
	require.ErrorIs(t, err, review.ErrConflict)
	different.DraftVersion = "1"
	_, err = call(different)
	require.ErrorIs(t, err, review.ErrConflict)
	for _, change := range []func(*review.DraftInput){
		func(in *review.DraftInput) { in.ExpectedRevision = "2" },
		func(in *review.DraftInput) { in.ExpectedState = "accepted" },
		func(in *review.DraftInput) { in.ProductKey = "other" },
		func(in *review.DraftInput) { in.BaseVersion = "2" },
	} {
		in := read
		change(&in)
		_, err = call(in)
		require.ErrorIs(t, err, review.ErrConflict)
	}
	for _, other := range []struct{ actor, member string }{{"admin", "admin-member"}, {"owner", "other-member"}} {
		v, e := service.Draft(draftMember(ctx, "org", other.actor, other.member), proposal.ID, other.member, read)
		require.NoError(t, e)
		require.Equal(t, empty, v)
	}
	_, err = service.Draft(draftMember(ctx, "other", "owner", "member"), proposal.ID, "member", read)
	require.ErrorIs(t, err, review.ErrNotFound)
	mode := agent.ModeReadOnly
	_, resolver := contentPolicyFixture(t, repo, snapshots, &mode)
	service.WithExecutionPolicy(resolver)
	for _, in := range []review.DraftInput{read, save} {
		_, err = call(in)
		require.ErrorIs(t, err, review.ErrForbidden)
	}
	mode = agent.ModeDefault
	clear := read
	clear.Action, clear.MutationID, clear.DraftVersion = "clear", uuid.NewString(), "1"
	for _, in := range []review.DraftInput{clear, clear, read} {
		v, e := call(in)
		require.NoError(t, e)
		require.Equal(t, review.DraftView{DraftVersion: "2", MutationID: clear.MutationID}, v)
	}
	_, err = call(save)
	require.ErrorIs(t, err, review.ErrConflict, "an offline write cannot resurrect a cleared draft")
	save.DraftVersion, save.MutationID = "2", uuid.NewString()
	_, err = call(save)
	require.NoError(t, err)
	_, err = call(clear)
	require.ErrorIs(t, err, review.ErrConflict, "a delayed cancellation cannot discard the later draft")
	var operations int64
	require.NoError(t, db.Table("product_title_operations").Count(&operations).Error)
	require.EqualValues(t, 1, operations)
	current, err := service.Get(ctx, proposal.ID)
	require.NoError(t, err)
	require.Equal(t, proposal, current)
	snapshot, err := snapshots.GetCurrentSnapshot(ctx, base.Identity)
	require.NoError(t, err)
	require.Equal(t, base, snapshot)
	_, err = service.Decide(ctx, "accept", proposal.ID, review.DecisionInput{Action: "accept", ExpectedRevision: 1})
	require.NoError(t, err)
	_, err = call(save)
	require.ErrorIs(t, err, review.ErrConflict)
	read.ExpectedRevision, read.ExpectedState = "2", "accepted"
	next, err := call(read)
	require.NoError(t, err)
	require.Equal(t, review.DraftView{DraftVersion: "3"}, next)
	_, err = service.Apply(ctx, "apply", proposal.ID, review.ApplyInput{ExpectedRevision: 2})
	require.NoError(t, err)
	_, err = call(read)
	require.ErrorIs(t, err, review.ErrConflict)
}

func TestPostgresDraftRejectsSupersededProductWithoutProposalChange(t *testing.T) {
	service, _, _, db, ctx, _, input := contentPostgresFixture(t)
	require.NoError(t, InstallDraftSchema(db))
	ctx = draftMember(ctx, "org", "owner", "member")
	original, err := service.CreateFromCandidate(ctx, "agent:"+input.Execution.RunID, input)
	require.NoError(t, err)
	read := review.DraftInput{Action: "read", ProductKey: "product", BaseVersion: "1", ExpectedRevision: "1", ExpectedState: "pending"}
	save := read
	save.Action, save.DraftVersion, save.MutationID, save.Scope = "save", "0", uuid.NewString(), "all"
	save.Values = map[string]string{"title": "my private edit"}
	_, err = service.Draft(ctx, original.ID, "member", save)
	require.NoError(t, err)

	// A second proposal publishes the next Catalog version, without touching
	// either the first proposal or its editor's version.
	input.Execution.RunID, input.Execution.RequestKey = uuid.NewString(), uuid.NewString()
	other, err := service.CreateFromCandidate(ctx, "agent:"+input.Execution.RunID, input)
	require.NoError(t, err)
	_, err = service.Decide(ctx, "accept-other", other.ID, review.DecisionInput{Action: "accept", ExpectedRevision: 1})
	require.NoError(t, err)
	_, err = service.Apply(ctx, "publish-other", other.ID, review.ApplyInput{ExpectedRevision: 2})
	require.NoError(t, err)
	current, err := service.Get(ctx, original.ID)
	require.NoError(t, err)
	require.Equal(t, "pending", current.State)
	require.EqualValues(t, 1, current.Revision)
	next := save
	next.DraftVersion, next.MutationID = "1", uuid.NewString()
	for _, in := range []review.DraftInput{read, save, next} {
		got, err := service.Draft(ctx, original.ID, "member", in)
		require.ErrorIs(t, err, review.ErrConflict)
		require.Empty(t, got.Values)
	}
}

func TestPostgresDraftOnlyOneConcurrentWriterWins(t *testing.T) {
	service, _, _, db, ctx, _, input := contentPostgresFixture(t)
	require.NoError(t, InstallDraftSchema(db))
	ctx = draftMember(ctx, "org", "owner", "member")
	proposal, err := service.CreateFromCandidate(ctx, "agent:"+input.Execution.RunID, input)
	require.NoError(t, err)
	read := review.DraftInput{Action: "read", ProductKey: "product", BaseVersion: "1", ExpectedRevision: "1", ExpectedState: "pending"}
	type result struct {
		in  review.DraftInput
		err error
	}
	done := make(chan result, 2)
	start := make(chan struct{})
	for _, title := range []string{"window one", "window two"} {
		go func() {
			save := read
			save.Action, save.DraftVersion, save.MutationID, save.Scope = "save", "0", uuid.NewString(), "title"
			save.Values = map[string]string{"title": title}
			<-start
			_, e := service.Draft(ctx, proposal.ID, "member", save)
			done <- result{save, e}
		}()
	}
	close(start)
	first, second := <-done, <-done
	if first.err != nil {
		first, second = second, first
	}
	require.NoError(t, first.err)
	require.ErrorIs(t, second.err, review.ErrConflict)
	got, err := service.Draft(ctx, proposal.ID, "member", read)
	require.NoError(t, err)
	require.Equal(t, "1", got.DraftVersion)
	require.Equal(t, first.in.Values, got.Values)
	require.Equal(t, first.in.MutationID, got.MutationID)
}
