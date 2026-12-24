package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/commercegoal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/commercetoolauth"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
)

type failingGoalProjectDetails struct {
	pc.Repository
	rows   []pc.Project
	gets   map[string]int
	failOn map[string]error
}

func (r *failingGoalProjectDetails) List(context.Context, pc.Scope, pc.Query) ([]pc.Project, string, error) {
	return r.rows, "", nil
}
func (r *failingGoalProjectDetails) Get(_ context.Context, s pc.Scope, id string) (pc.Project, []pc.Reference, error) {
	r.gets[id]++
	// First read is the real ProjectCenter.List projection. Break only the
	// per-project authorization read, after the bounded list already succeeded.
	if err := r.failOn[id]; r.gets[id] > 1 && err != nil {
		return pc.Project{}, nil, err
	}
	for _, p := range r.rows {
		if p.Scope == s && p.ID == id {
			return p, nil, nil
		}
	}
	return pc.Project{}, nil, pc.ErrNotFound
}

type discoveryTrace struct {
	principal commercetool.Principal
	records   []commercetool.AuditRecord
}

func (f *discoveryTrace) ResolvePrincipal(context.Context) (commercetool.Principal, error) {
	return f.principal, nil
}
func (f *discoveryTrace) RecordToolCall(_ context.Context, x commercetool.AuditRecord) error {
	f.records = append(f.records, x)
	return nil
}

func TestCommerceGoalDiscoveryDoesNotGiveCertaintyOnAProjectOwnerFailure(t *testing.T) {
	for _, c := range []struct {
		name       string
		secondErr  error
		both       bool
		archived   bool
		wantRows   int
		wantStatus string
	}{
		{"second project times out", context.DeadlineExceeded, false, false, 0, ""},
		{"both projects time out", context.DeadlineExceeded, true, false, 0, ""},
		{"unknown dependency failure", errors.New("db unavailable"), false, false, 0, ""},
		{"opaque denied lookup", pc.ErrForbidden, false, false, 0, ""},
		{"both authorized", nil, false, false, 2, "PROJECT_CHOICE_REQUIRED"},
		{"confirmed absent", pc.ErrNotFound, false, false, 1, "READY"},
		{"explicitly archived", nil, false, true, 1, "READY"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := collection.Scope{OrganizationID: "200", ActorID: "fixture-actor", MemberID: "fixture-member"}
			ps := pc.Scope{OrganizationID: s.OrganizationID, ActorID: s.ActorID}
			first, second := uuid.NewString(), uuid.NewString()
			f := &failingGoalProjectDetails{rows: []pc.Project{{ID: first, Scope: ps, Fields: pc.Fields{Kind: "PRODUCT_RESEARCH", Title: "A"}}, {ID: second, Scope: ps, Fields: pc.Fields{Kind: "PRODUCT_RESEARCH", Title: "B"}, Archived: c.archived}}, gets: map[string]int{}, failOn: map[string]error{second: c.secondErr}}
			if c.both {
				f.failOn[first] = c.secondErr
			}
			role := authz.EnterpriseRoleKey(s.OrganizationID, 3)
			policy, err := authz.NewListingKitAuthorizer(nil, nil)
			require.NoError(t, err)
			policy.SetRolePolicyReader(&fixtureRoleModules{key: role, modules: []string{"projects", "supply-mine", "acquisition", "data-mine", "data-market"}})
			id := authidentity.AuthenticatedIdentity{TenantID: s.OrganizationID, EffectiveOrganizationID: s.OrganizationID, HomeOrganizationID: "home", UserID: s.ActorID, EffectiveMemberID: s.MemberID, Roles: []string{role}, TokenExpiresAt: time.Now().Add(time.Hour)}
			access := &projectSources{resolver: &fixtureLiveResolver{productReviewResolverStub: productReviewResolverStub{value: id}}, policy: policy}
			p := researchProjects{service: &pc.Service{Store: f, Authorize: access.authorize}, auth: access}
			original := research.New(struct{ research.Repository }{}, p, struct{ research.Sources }{})
			reader, err := commerceGoalResearchReader(original, p)
			require.NoError(t, err)
			ctx, err := (productReviewCapabilityBinder{}).Bind(authidentity.WithAuthenticatedIdentity(context.Background(), id), "Bearer fixture-only")
			require.NoError(t, err)
			trace := &discoveryTrace{principal: commercetool.Principal{TenantID: s.OrganizationID, UserID: s.ActorID, Roles: id.Roles}}
			perms, err := commercetoolauth.NewCasbinAuthorizer(policy)
			require.NoError(t, err)
			gw, err := goalread.New(p.service, reader, struct{ goalread.Inspector }{}, commercegoal.Definition(), commercetool.InvocationDependencies{PrincipalResolver: trace, Authorizer: perms, Recorder: trace, Now: time.Now, AuditTimeout: time.Second, Tracer: otel.Tracer("goal-scope-test")})
			require.NoError(t, err)
			b, err := agent.NewMessageGoalBinding(uuid.NewString(), uuid.NewString(), s.MemberID, "")
			require.NoError(t, err)
			res, err := gw.Invoke(ctx, goalread.DiscoverRef(), commercetool.CallMetadata{AgentID: "commerce.chat", AgentVersion: "v1.0.0", AgentRunID: "run", BusinessTaskID: "task", CallID: agent.StepCallID("run", 1)}, b)
			require.Len(t, trace.records, 1)
			if c.wantStatus == "" {
				require.Error(t, err)
				require.Equal(t, commercetool.ErrorDependencyUnavailable, commercetool.CodeOf(err))
				require.Empty(t, res.Output, "no READY or NO_VISIBLE, nor a partial source that can be followed")
				if !c.both {
					require.Greater(t, f.gets[first], 1)
					require.Greater(t, f.gets[second], 1)
				}
				require.ErrorIs(t, original.AuthorizeAnalysisProject(ctx, s, second, true), research.ErrNotFound, "legacy single-record lookup remains masked")
				return
			}
			require.NoError(t, err)
			var out struct {
				Status string
				Rows   []struct{ Title string }
			}
			require.NoError(t, json.Unmarshal(res.Output, &out))
			require.Equal(t, c.wantStatus, out.Status)
			require.Len(t, out.Rows, c.wantRows)
			require.Equal(t, "A", out.Rows[0].Title)
		})
	}
}
