package httpapi

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type catalogFixture struct{}

func (catalogFixture) ReadCatalog(context.Context) ([]agentconfig.CatalogEntry, error) {
	return []agentconfig.CatalogEntry{{Definition: commercetool.AgentDefinition{ID: "product.title.agent", Version: "v1.0.0"}, ParameterSchema: agentconfig.ParameterSchema}, {Definition: commercetool.AgentDefinition{ID: agentconfig.ImageAgentID, Version: "v1.0.0"}, ParameterSchema: agentconfig.ImageParameterSchema}}, nil
}

type repoFixture struct {
	agentconfig.Repository
	calls, lookups int
	command        agentconfig.Command
	stored         *agentconfig.Receipt
}

func (r *repoFixture) ReadAgent(context.Context, agent.Scope, string) (agentconfig.OrganizationAgent, error) {
	return agentconfig.OrganizationAgent{AgentID: "product.title.agent", Activation: "ENABLED", Revision: "1", ActivationEpoch: "1"}, nil
}
func (r *repoFixture) Execute(ctx context.Context, c agentconfig.Command, checks ...func(context.Context) error) (agentconfig.Receipt, error) {
	r.calls++
	r.command = c
	for _, check := range checks {
		if e := check(ctx); e != nil {
			return agentconfig.Receipt{}, e
		}
	}
	return agentconfig.Receipt{CommandID: uuid.NewString(), AgentID: c.AgentID, Operation: c.Operation, Revision: "2"}, nil
}
func (r *repoFixture) ReadTemplateReceipt(_ context.Context, command agentconfig.Command) (*agentconfig.Receipt, error) {
	r.lookups++
	r.command = command
	return r.stored, nil
}

func TestTemplateReceiptChecksNeverCallExecute(t *testing.T) {
	for _, operation := range []string{"create-template", "update-template"} {
		t.Run(operation, func(t *testing.T) {
			repo := &repoFixture{}
			router := harness(repo, map[string]bool{authz.PermissionWorkbenchAgentConfigure: true})
			key, base, template := uuid.NewString(), uuid.NewString(), uuid.NewString()
			headers := map[string]string{"Idempotency-Key": key}
			path := "/product.title.agent/templates/"
			body := `{"name":"Demo","targetPlatform":"shein","defaultKnowledgeBaseId":"` + base + `"}`
			if operation == "update-template" {
				path += template + "/"
				require.Equal(t, 428, call(router, "POST", path+"receipt", body, headers).Code)
				headers["If-Match"] = `"7"`
			}
			path += "receipt"
			denied := harness(repo, map[string]bool{authz.PermissionWorkbenchAgentRead: true})
			require.Equal(t, 403, call(denied, "POST", path, body, headers).Code)
			require.Zero(t, repo.lookups)
			w := call(router, "POST", path, body, headers)
			require.Equal(t, 200, w.Code)
			require.JSONEq(t, `{"requestKey":"`+key+`","receipt":null}`, w.Body.String())
			require.Equal(t, agent.Scope{OrganizationID: "B", ActorID: "actor"}, repo.command.Scope)
			require.Equal(t, operation, repo.command.Operation)
			require.Equal(t, key, repo.command.Key)
			require.Equal(t, base, repo.command.Input.DefaultKnowledgeBaseID)
			if operation == "update-template" {
				require.Equal(t, template, repo.command.TemplateID)
				require.Equal(t, uint64(7), repo.command.Expected)
			}
			repo.stored = &agentconfig.Receipt{CommandID: uuid.NewString(), Operation: operation, TemplateID: template}
			w = call(router, "POST", path, body, headers)
			require.Equal(t, 200, w.Code)
			require.Contains(t, w.Body.String(), repo.stored.CommandID)
			require.NotContains(t, w.Body.String(), base)
			require.Equal(t, 2, repo.lookups)
			require.Zero(t, repo.calls)
		})
	}
}

func harness(r *repoFixture, permissions map[string]bool) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	h := &Handler{Repository: r, Catalog: catalogFixture{}, Authorize: func(_ context.Context, p ...string) (agent.Scope, error) {
		for _, v := range p {
			if permissions[v] {
				return agent.Scope{OrganizationID: "B", ActorID: "actor"}, nil
			}
		}
		return agent.Scope{}, agentconfig.ErrForbidden
	}}
	for _, route := range Routes(h) {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	return router
}
func call(r *gin.Engine, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, Base+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}
func TestConfigureGrantReadsWithoutImplyingUse(t *testing.T) {
	repo := &repoFixture{}
	r := harness(repo, map[string]bool{authz.PermissionWorkbenchAgentConfigure: true})
	response := call(r, "GET", "/product.title.agent", "", nil)
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), `"canConfigure":true`)
	require.Contains(t, response.Body.String(), `"canUse":false`)
	require.Equal(t, 403, call(r, "GET", "/product.title.agent/recent-runs", "", nil).Code)
	r = harness(repo, map[string]bool{authz.PermissionWorkbenchAgentRead: true})
	require.Equal(t, 403, call(r, "POST", "/product.title.agent/disable", `{}`, map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": `"1"`}).Code)
	require.Zero(t, repo.calls)
}

func TestRecentPagePublishesOnlyCountForUnreadableTasks(t *testing.T) {
	h := &Handler{Repository: &repoFixture{}, Catalog: catalogFixture{}, Authorize: func(context.Context, ...string) (agent.Scope, error) {
		return agent.Scope{OrganizationID: "B", ActorID: "actor"}, nil
	}, Recent: func(context.Context, agent.Scope, string, string, int) (any, string, error) {
		return RecentItems{Items: []string{}, UnavailableCount: 20}, "", nil
	}}
	router := gin.New()
	for _, route := range Routes(h) {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	response := call(router, "GET", "/product.title.agent/recent-runs?pageSize=20", "", nil)
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"items":[],"nextCursor":"","unavailableCount":20}`, response.Body.String())
}
func TestDefaultClearAndStrongPreconditions(t *testing.T) {
	repo := &repoFixture{}
	r := harness(repo, map[string]bool{authz.PermissionWorkbenchAgentConfigure: true})
	headers := map[string]string{"Idempotency-Key": uuid.NewString(), "If-Match": `"1"`}
	for _, body := range []string{`{}`, `{"templateId":null}`, `{"revision":null}`, `{"templateId":null,"revision":"1"}`, `{"templateId":null,"revision":null,"revision":null}`} {
		require.Equal(t, http.StatusBadRequest, call(r, "PUT", "/product.title.agent/default-template", body, headers).Code)
	}
	require.Zero(t, repo.calls)
	require.Equal(t, 200, call(r, "PUT", "/product.title.agent/default-template", `{"templateId":null,"revision":null}`, headers).Code)
	require.Nil(t, repo.command.Default)
	for _, match := range []string{`W/"1"`, `"01"`, `1`, `"9223372036854775808"`, `"1","2"`} {
		headers["If-Match"] = match
		require.Equal(t, 400, call(r, "POST", "/product.title.agent/disable", `{}`, headers).Code)
	}
	delete(headers, "If-Match")
	require.Equal(t, 428, call(r, "POST", "/product.title.agent/disable", `{}`, headers).Code)
	require.Equal(t, 400, call(r, "GET", "/market?%zz=1", "", nil).Code)
}

func TestRequiredEvidenceReadinessControlsUseWithoutHidingRuns(t *testing.T) {
	h := &Handler{Repository: &repoFixture{}, Authorize: func(context.Context, ...string) (agent.Scope, error) {
		return agent.Scope{OrganizationID: "B", ActorID: "actor"}, nil
	}}
	for _, readiness := range []string{"REQUIRES_AUTHORIZATION", "AVAILABLE", "REQUIRES_AUTHORIZATION"} {
		h.Capabilities = func(context.Context, agentconfig.CatalogEntry) []agentconfig.Capability {
			return []agentconfig.Capability{{ID: "text.generate", Support: "REQUIRED", Readiness: "AVAILABLE"}, {ID: "product.source-evidence", Support: "REQUIRED", Readiness: readiness}}
		}
		entry, err := h.project(context.Background(), agent.Scope{OrganizationID: "B", ActorID: "actor"}, agentconfig.CatalogEntry{Definition: commercetool.AgentDefinition{ID: "product.title.agent", Version: "v1.0.0"}})
		require.NoError(t, err)
		require.Equal(t, readiness == "AVAILABLE", entry["canUse"])
		require.Equal(t, true, entry["canReadRuns"])
	}
}

func TestHomeScenePresetRequiresConfigureAndOnlyAcceptsThePreset(t *testing.T) {
	r := &repoFixture{}
	headers := map[string]string{"Idempotency-Key": uuid.NewString()}
	path := "/product.image.agent/templates"
	valid := `{"preset":"home-scene-v1"}`
	denied := harness(r, map[string]bool{authz.PermissionWorkbenchAgentUse: true})
	require.Equal(t, 403, call(denied, "POST", path, valid, headers).Code)
	router := harness(r, map[string]bool{authz.PermissionWorkbenchAgentConfigure: true})
	for _, bad := range []string{`{"preset":"other"}`, `{"preset":"home-scene-v1","name":"replace"}`, `{"preset":"home-scene-v1","image":null}`} {
		require.Equal(t, 400, call(router, "POST", path, bad, headers).Code)
	}
	require.Equal(t, 400, call(router, "POST", "/product.title.agent/templates", valid, headers).Code)
	require.Zero(t, r.calls)
	require.Equal(t, 200, call(router, "POST", path, valid, headers).Code)
	require.Equal(t, 1, r.calls)
	require.Equal(t, "product", r.command.Input.TargetPlatform)
	require.NotNil(t, r.command.Input.Image)
	require.Len(t, r.command.Input.Image.Carousel, 1)
	require.Equal(t, "usage_scene", r.command.Input.Image.Carousel[0].Purpose)
	require.Empty(t, r.command.Input.Image.Detail)
}
