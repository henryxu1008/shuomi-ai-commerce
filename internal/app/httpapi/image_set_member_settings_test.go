package httpapi

import (
	"context"
	"net/http/httptest"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"

	"net/http"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/stretchr/testify/require"
)

func TestProductImageMemberSettingsUseListingReadRoutes(t *testing.T) {
	for _, name := range []string{"/member-settings", "/member-templates", "/member-default-template"} {
		t.Run(name, func(t *testing.T) {
			var found int
			for _, route := range (fullImageModule{}).routes() {
				if !strings.HasSuffix(route.Path, "/images"+name) {
					continue
				}
				found++
				require.Equal(t, listingImageSetBase+name, route.Path)
				require.Equal(t, http.MethodGet, route.Method)
				require.Equal(t, authz.PermissionImageAgentRead, route.Permission)
				require.Equal(t, httproute.AuthPolicyVerifiedIdentity, route.AuthPolicy)
				require.Equal(t, httproute.OrganizationAccessPolicyLiveWrite, route.OrganizationAccessPolicy)
			}
			require.Equal(t, 1, found)
		})
	}
}

type imageMemberConfigFixture struct {
	activation    string
	reads         int
	templateReads int
}

func (f *imageMemberConfigFixture) ReadAgent(_ context.Context, scope agent.Scope, id string) (agentconfig.OrganizationAgent, error) {
	f.reads++
	if scope != (agent.Scope{OrganizationID: "org", ActorID: "actor"}) || id != agentconfig.ImageAgentID {
		return agentconfig.OrganizationAgent{}, agentconfig.ErrForbidden
	}
	if f.activation == "" {
		return agentconfig.OrganizationAgent{}, agentconfig.ErrNotFound
	}
	return agentconfig.OrganizationAgent{Activation: f.activation}, nil
}

func (f *imageMemberConfigFixture) ReadExecutionMode(_ context.Context, id agent.ExecutionIdentity, subject agentconfig.ResolvedModeSubject) (agentconfig.ExecutionModeRecord, error) {
	if id != (agent.ExecutionIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member"}) || !subject.Valid() {
		return agentconfig.ExecutionModeRecord{}, agentconfig.ErrForbidden
	}
	return agentconfig.ExecutionModeRecord{Mode: agent.ModeDefault, Revision: "0"}, nil
}

func (f *imageMemberConfigFixture) ReadTemplate(context.Context, agent.Scope, string, string, uint64) (agentconfig.Template, error) {
	f.templateReads++
	return agentconfig.Template{}, agentconfig.ErrNotFound
}

func (f *imageMemberConfigFixture) ActiveProductImageTemplates(context.Context, agent.Scope, string) ([]agentconfig.Template, string, error) {
	f.templateReads++
	return []agentconfig.Template{}, "", nil
}

type imageMemberSourceFixture struct{ own bool }

func (s imageMemberSourceFixture) ReadImageSetSource(_ context.Context, id imageagent.ExecutionIdentity, in imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	if id.TenantID != "org" || id.MemberID != "member" || in.Target.Platform != "product" || in.ContextID != id.BusinessTaskID {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	return imageagent.ImageSetPreparation{OwnProduct: s.own, Source: imageagent.ImageSourceBinding{ContextKind: in.ContextKind, OperationID: in.ContextID}}, nil
}

func TestProductImageMemberSettingsChecksEveryRead(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	for _, tt := range []struct {
		name, path, activation                 string
		allowed, own                           bool
		status, activationReads, templateReads int
		response                               string
	}{
		{"active", "member-settings", "ENABLED", true, true, 200, 1, 0, `"revision":"0"`},
		{"not enabled", "member-settings", "", true, true, 200, 1, 0, `"activation":"NOT_ENABLED"`},
		{"missing permission on setup", "member-settings", "ENABLED", false, true, 403, 0, 0, `"FORBIDDEN"`},
		{"missing permission on page", "member-templates", "ENABLED", false, true, 403, 0, 0, `"FORBIDDEN"`},
		{"missing permission on default", "member-default-template", "ENABLED", false, true, 403, 0, 0, `"FORBIDDEN"`},
		{"not an own product", "member-templates", "ENABLED", true, false, 403, 0, 0, `"FORBIDDEN"`},
		{"disabled page", "member-templates", "DISABLED", true, true, 409, 1, 0, `"IMAGE_AGENT_DISABLED"`},
		{"disabled default", "member-default-template", "DISABLED", true, true, 409, 1, 0, `"IMAGE_AGENT_DISABLED"`},
		{"active page", "member-templates", "ENABLED", true, true, 200, 1, 1, `"items":[]`},
		{"no default", "member-default-template", "ENABLED", true, true, 200, 1, 0, `"template":null`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			configuration := &imageMemberConfigFixture{activation: tt.activation}
			app := &fullImageApplication{
				history: &imageagent.Service{}, memberConfiguration: configuration, readSources: imageMemberSourceFixture{own: tt.own},
				memberSettingsAccess: func(_ context.Context, scope collection.Scope) error {
					require.Equal(t, collection.Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"}, scope)
					if !tt.allowed {
						return agentconfig.ErrForbidden
					}
					return nil
				},
			}
			module := fullImageModule{application: app, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
			router := gin.New()
			for _, route := range module.routes() {
				router.Handle(route.Method, route.Path, route.Handler)
			}
			request := httptest.NewRequest(http.MethodGet, "/api/v1/workbench/supply-preparations/sources/"+sourceID+"/images/"+tt.path, nil)
			request = request.WithContext(authidentity.WithAuthenticatedIdentity(request.Context(), authidentity.AuthenticatedIdentity{
				TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member",
			}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.Equal(t, tt.status, response.Code, response.Body.String())
			require.Contains(t, response.Body.String(), tt.response)
			require.Equal(t, tt.activationReads, configuration.reads)
			require.Equal(t, tt.templateReads, configuration.templateReads)
		})
	}
}
