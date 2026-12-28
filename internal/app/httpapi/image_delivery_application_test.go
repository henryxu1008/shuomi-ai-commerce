package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/stretchr/testify/require"
)

type imageDeliveryModeFixture struct{ mode agent.ExecutionMode }

type imageDeliveryRolePolicy struct{}

func (imageDeliveryRolePolicy) RoleModules(_ context.Context, organization string, _ []string) (map[string][]string, error) {
	return map[string][]string{authz.EnterpriseRoleKey(organization, 1): {"images"}}, nil
}

func (f imageDeliveryModeFixture) ReadAgent(context.Context, agent.Scope, string) (agentconfig.OrganizationAgent, error) {
	return agentconfig.OrganizationAgent{Activation: "ENABLED"}, nil
}

func (f imageDeliveryModeFixture) ReadExecutionMode(context.Context, agent.ExecutionIdentity, agentconfig.ResolvedModeSubject) (agentconfig.ExecutionModeRecord, error) {
	return agentconfig.ExecutionModeRecord{Mode: f.mode}, nil
}

func TestImageDeliveryAdmissionChecksCurrentImageGrantAndManualWriteMode(t *testing.T) {
	imageRole := authz.EnterpriseRoleKey("org-a", 1)
	for _, tc := range []struct {
		name   string
		member string
		role   string
		mode   agent.ExecutionMode
		want   error
	}{
		{"current image grant", "member-a", imageRole, agent.ModeDefault, nil},
		{"no image grant", "member-a", "viewer", agent.ModeDefault, collection.ErrForbidden},
		{"replaced membership", "replacement-member", imageRole, agent.ModeDefault, collection.ErrForbidden},
		{"read-only mode", "member-a", imageRole, agent.ModeReadOnly, imageagent.ErrCommandBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"pagination":{"totalResult":"1"},"authorizations":[{"id":%q,"project":{"id":"project-a"},"organization":{"id":"org-a"},"user":{"id":"actor-a"},"state":"STATE_ACTIVE","roles":[{"key":%q}]}]}`, tc.member, tc.role)
			}))
			defer server.Close()
			permissions, err := authz.NewListingKitAuthorizer(nil, nil)
			require.NoError(t, err)
			permissions.SetRolePolicyReader(imageDeliveryRolePolicy{})
			live := listingapp.OrganizationExecutionAuthorizer{
				Client: zitadel.NewAuthorizationClient(server.URL, server.Client()), ProjectID: "project-a", Permissions: permissions,
				ServiceToken: func(context.Context) (string, error) { return "fixture", nil },
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			admit := imageDeliveryAdmission(imageDeliveryModeFixture{mode: tc.mode}, live)
			err = admit(ctx, asset.SourceSelection{TenantID: "org-a", ActorID: "actor-a", MemberID: "member-a"})
			require.ErrorIs(t, err, tc.want)
		})
	}
}
