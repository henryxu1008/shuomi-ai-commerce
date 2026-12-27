package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	confighttp "github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	agentstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAgentConfigurationUsesCurrentEnterpriseWithoutTextRuntime(t *testing.T) {
	f := newAcquisitionHTTPFixture(t)
	require.NoError(t, configstore.InstallSchema(f.owner))
	auth, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	deps := newRouteAuthDependencies()
	deps.workbenchVerifier = titleVerifier{}
	deps.organizationResolver = workbenchcontext.NewResolver(agentFixtureGrants{base: f.grants}, "project", "v1", nil)
	deps.authorizer = auth
	module, e := buildAgentConfigurationModule(context.Background(), f.owner, deps.organizationResolver, auth, nil, nil, nil, nil, nil, nil)
	require.NoError(t, e)
	reg := modulecontract.NewRegistry()
	require.NoError(t, module.Register(reg))
	app := buildCurrentApplicationHTTPServer(reg.Routes(), deps)
	server := httptest.NewServer(app.Handler)
	defer server.Close()
	call := func(actor, org, method, path, body, key, match string) (int, []byte) {
		r, e := http.NewRequest(method, server.URL+confighttp.Base+path, strings.NewReader(body))
		require.NoError(t, e)
		r.Header.Set("Authorization", "Bearer "+actor)
		r.Header.Set("X-Requested-Organization-ID", org)
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if match == "*" {
			r.Header.Set("If-None-Match", "*")
		} else if match != "" {
			r.Header.Set("If-Match", `"`+match+`"`)
		}
		resp, e := http.DefaultClient.Do(r)
		require.NoError(t, e)
		defer resp.Body.Close()
		raw, e := io.ReadAll(resp.Body)
		require.NoError(t, e)
		require.Contains(t, resp.Header.Get("Cache-Control"), "no-store")
		return resp.StatusCode, raw
	}
	code, raw := call("admin", "B", "GET", "/product.title.agent", "", "", "")
	require.Equal(t, 200, code, string(raw))
	require.Contains(t, string(raw), `"activation":"NOT_ENABLED"`)
	require.Contains(t, string(raw), `"canUse":false`)
	require.Contains(t, string(raw), `"support":"REQUIRED"`)
	key := uuid.NewString()
	code, raw = call("viewer", "B", "POST", "/product.title.agent/enable", `{}`, key, "*")
	require.Equal(t, 403, code, string(raw))
	code, raw = call("admin", "B", "POST", "/product.title.agent/enable", `{}`, key, "*")
	require.Equal(t, 200, code, string(raw))
	receipt := string(raw)
	modePath := "/execution-modes/registered_agent/product.title.agent"
	code, raw = call("admin", "B", "GET", modePath, "", "", "")
	require.Equal(t, 200, code, string(raw))
	require.Contains(t, string(raw), `"mode":"default"`)
	modeKey := uuid.NewString()
	code, raw = call("admin", "B", "PUT", modePath, `{"mode":"full_access","expectedRevision":"0"}`, modeKey, "")
	require.Equal(t, 200, code, string(raw))
	modeReceipt := string(raw)
	var savedMode struct {
		Receipt map[string]any `json:"receipt"`
	}
	require.NoError(t, json.Unmarshal(raw, &savedMode))
	require.Equal(t, modeKey, savedMode.Receipt["requestKey"], "receipt must bind the original browser intent")
	require.NotEqual(t, modeKey, savedMode.Receipt["commandId"], "server command identity remains independent")
	code, raw = call("admin", "B", "PUT", modePath, `{"mode":"full_access","expectedRevision":"0"}`, modeKey, "")
	require.Equal(t, 200, code, string(raw))
	require.Equal(t, modeReceipt, string(raw))
	code, raw = call("admin", "B", "GET", modePath, "", "", "")
	require.Equal(t, 200, code, string(raw))
	require.Contains(t, string(raw), `"mode":"full_access"`)
	code, raw = call("admin", "B", "PUT", modePath, `{"mode":"read_only","expectedRevision":"1"}`, uuid.NewString(), "")
	require.Equal(t, 200, code, string(raw))
	code, raw = call("admin", "B", "PUT", modePath, `{"mode":"full_access","expectedRevision":"0"}`, modeKey, "")
	require.Equal(t, 200, code, string(raw))
	require.Equal(t, modeReceipt, string(raw), "original receipt is stable even after a later mode change")
	code, raw = call("viewer", "B", "PUT", modePath, `{"mode":"read_only","expectedRevision":"1"}`, uuid.NewString(), "")
	require.Equal(t, 403, code, string(raw))
	code, raw = call("admin", "B", "POST", "/product.title.agent/disable", `{}`, uuid.NewString(), "1")
	require.Equal(t, 200, code, string(raw))
	code, raw = call("admin", "B", "POST", "/product.title.agent/enable", `{}`, key, "*")
	require.Equal(t, 200, code, string(raw))
	require.Equal(t, receipt, string(raw))
	code, raw = call("viewer", "B", "GET", "/mine", "", "", "")
	require.Equal(t, 403, code, string(raw), "unprotected legacy viewer role does not grant current enterprise access")
	code, raw = call("admin", "B", "GET", "/mine", "", "", "")
	require.Equal(t, 200, code, string(raw))
	require.Contains(t, string(raw), `"activation":"DISABLED"`)
	code, raw = call("admin", "B", "POST", "/product.title.agent/templates", `{"name":"模板","targetPlatform":"shein"}`, uuid.NewString(), "")
	require.Equal(t, 200, code, string(raw))
	var created agentconfig.Receipt
	require.NoError(t, json.Unmarshal(raw, &created))
	code, raw = call("admin", "A", "GET", "/product.title.agent/templates/"+created.TemplateID, "", "", "")
	require.Equal(t, 404, code, string(raw))
	code, raw = call("admin", "B", "GET", "/product.image.agent", "", "", "")
	require.Equal(t, 200, code, string(raw))
	require.Contains(t, string(raw), `"parameterSchema":"image-config-v1"`)
	require.Contains(t, string(raw), `"canUse":false`)
	require.Contains(t, string(raw), `"canReadRuns":false`)
	code, raw = call("admin", "B", "POST", "/product.image.agent/enable", `{}`, uuid.NewString(), "*")
	require.Equal(t, 200, code, string(raw))
	code, raw = call("admin", "B", "POST", "/product.image.agent/templates", `{"name":"完整图片模板","targetPlatform":"product","image":{"schema":"image-config-v1","mode":"standard","shareOriginals":true,"background":"白色","language":"en","carousel":[{"id":"main","purpose":"product_identity"}],"detail":[{"id":"details","purpose":"detail_closeup"}]}}`, uuid.NewString(), "")
	require.Equal(t, 200, code, string(raw))
	require.NoError(t, json.Unmarshal(raw, &created))
	code, raw = call("admin", "B", "GET", "/product.image.agent/templates/"+created.TemplateID, "", "", "")
	require.Equal(t, 200, code, string(raw))
	require.Contains(t, string(raw), `"image":{"`)
	require.Contains(t, string(raw), `"shareOriginals":true`)
	require.NotContains(t, string(raw), "defaultKnowledgeBaseId")
	code, raw = call("admin", "A", "GET", "/product.image.agent/templates/"+created.TemplateID, "", "", "")
	require.Equal(t, 404, code, string(raw))
	f.grants.revoked.Store(true)
	code, raw = call("admin", "B", "GET", modePath, "", "", "")
	require.Equal(t, 403, code, string(raw))
	code, raw = call("admin", "B", "POST", "/product.title.agent/enable", `{}`, uuid.NewString(), "2")
	require.Equal(t, 403, code, string(raw))
}
func TestAgentConfigurationRejectsDifferentServingPools(t *testing.T) {
	_, e := buildAgentConfigurationModule(context.Background(), &gorm.DB{}, nil, nil, nil, &productAgentApplication{config: ProductAgentDependencies{RunDB: &gorm.DB{}}}, nil, nil, nil, nil)
	require.ErrorIs(t, e, agentconfig.ErrUnavailable)
}

func TestTitleAgentReportsSourceEvidencePermissionDependency(t *testing.T) {
	sourcing := false
	authorize := func(_ context.Context, permission ...string) (agent.Scope, error) {
		if len(permission) == 1 && permission[0] == authz.PermissionProductSourcingWrite && sourcing {
			return agent.Scope{OrganizationID: "org-a", ActorID: "actor"}, nil
		}
		return agent.Scope{}, agentconfig.ErrForbidden
	}
	for _, allowed := range []bool{false, true, false} {
		sourcing = allowed
		caps := productAgentCapabilities(context.Background(), nil, authorize, nil, nil)
		var evidence *agentconfig.Capability
		for i := range caps {
			if caps[i].ID == "product.source-evidence" {
				evidence = &caps[i]
			}
		}
		require.NotNil(t, evidence, "title execution must report its source-evidence dependency")
		require.Equal(t, "REQUIRED", evidence.Support)
		if allowed {
			require.Equal(t, "AVAILABLE", evidence.Readiness)
		} else {
			require.Equal(t, "REQUIRES_AUTHORIZATION", evidence.Readiness)
			require.Contains(t, evidence.Reason, "1688采集")
		}
	}
}

func TestContentConfigurationOnlyLimitsAgentSettings(t *testing.T) {
	f := newAcquisitionHTTPFixture(t)
	ctx := context.Background()
	require.NoError(t, configstore.InstallSchema(f.owner))
	run, err := agentstore.New(f.owner)
	require.NoError(t, err)
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	deps := newRouteAuthDependencies()
	deps.workbenchVerifier = titleVerifier{}
	deps.organizationResolver = workbenchcontext.NewResolver(agentFixtureGrants{base: f.grants}, "project", "v1", nil)
	deps.authorizer = auth

	start := func(restricted, withImages bool, additional ...string) *httptest.Server {
		t.Helper()
		runtime := &productAgentApplication{store: run, config: ProductAgentDependencies{
			RunDB: f.owner, ContentOnly: true, ContentConfigurationOnly: restricted, ContentImageConfigurationOnly: withImages, AllowedOrganizationIDs: append(additional, "B"),
		}}
		var images *fullImageApplication
		if withImages {
			images = &fullImageApplication{restrictedOrganization: "B"}
			if len(additional) > 0 {
				images.artworkOrganization = "B"
				images.service = &imageagent.Service{}
				images.artwork = artworkReadinessPublisher{}
				images.quotes = ownedImageReadinessQuote{}
			}
		}
		module, err := buildAgentConfigurationModule(ctx, f.owner, deps.organizationResolver, auth, nil, runtime, nil, nil, nil, nil, images)
		require.NoError(t, err)
		registry := modulecontract.NewRegistry()
		require.NoError(t, module.Register(registry))
		server := httptest.NewServer(buildCurrentApplicationHTTPServer(registry.Routes(), deps).Handler)
		t.Cleanup(server.Close)
		return server
	}
	call := func(server *httptest.Server, org, method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+confighttp.Base+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer admin")
		req.Header.Set("X-Requested-Organization-ID", org)
		if method != http.MethodGet {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", uuid.NewString())
		}
		if strings.HasSuffix(path, "/enable") {
			req.Header.Set("If-None-Match", "*")
		}
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, want, res.StatusCode, string(raw))
		return string(raw)
	}

	image := "/" + agentconfig.ImageAgentID
	content := "/" + agentconfig.ContentAgentID
	full := start(false, false)
	call(full, "B", "GET", image, "", http.StatusOK)
	combined := start(false, true)
	call(combined, "B", "GET", image, "", http.StatusOK)
	call(combined, "B", "GET", content, "", http.StatusOK)
	call(combined, "B", "GET", "/"+agentconfig.ArtworkAgentID, "", http.StatusNotFound)
	call(combined, "A", "GET", image, "", http.StatusForbidden)
	call(combined, "A", "POST", image+"/enable", "{}", http.StatusForbidden)
	call(combined, "A", "POST", image+"/templates", "{}", http.StatusForbidden)
	call(combined, "A", "PUT", "/execution-modes/registered_agent"+image, "{}", http.StatusForbidden)

	t.Run("content does not grant a second enterprise the pinned image consumer", func(t *testing.T) {
		both := start(false, true, "A")
		call(both, "A", "GET", content, "", http.StatusOK)
		call(both, "B", "GET", image, "", http.StatusOK)
		call(both, "B", "GET", "/"+agentconfig.ArtworkAgentID, "", http.StatusOK)
		require.NotContains(t, call(both, "A", "GET", "/market", "", http.StatusOK), agentconfig.ImageAgentID)
		for _, id := range []string{image, "/" + agentconfig.ArtworkAgentID} {
			call(both, "A", "GET", id, "", http.StatusNotFound)
			call(both, "A", "GET", id+"/recent-runs", "", http.StatusNotFound)
			call(both, "A", "GET", id+"/templates", "", http.StatusNotFound)
			call(both, "A", "POST", id+"/enable", "{}", http.StatusNotFound)
			call(both, "A", "POST", id+"/templates", "{}", http.StatusNotFound)
			call(both, "A", "POST", id+"/templates/receipt", "{}", http.StatusNotFound)
			call(both, "A", "PUT", "/execution-modes/registered_agent"+id, "{}", http.StatusNotFound)
		}
	})
	server := start(true, false)
	require.NotContains(t, call(server, "B", "GET", "/market", "", http.StatusOK), agentconfig.ImageAgentID)
	require.NotContains(t, call(server, "B", "GET", "/mine", "", http.StatusOK), agentconfig.ImageAgentID)
	call(server, "B", "GET", image, "", http.StatusNotFound)
	call(server, "B", "POST", image+"/enable", "{}", http.StatusNotFound)
	call(server, "B", "POST", image+"/templates", `{"name":"excluded","targetPlatform":"shopify"}`, http.StatusNotFound)
	call(server, "B", "PUT", "/execution-modes/registered_agent"+image, `{"mode":"default","expectedRevision":"0"}`, http.StatusNotFound)
	call(server, "A", "GET", content, "", http.StatusForbidden)
	call(server, "A", "POST", content+"/enable", "{}", http.StatusForbidden)
	call(server, "B", "GET", content, "", http.StatusOK)
	call(server, "B", "POST", content+"/enable", "{}", http.StatusOK)
	var count int64
	require.NoError(t, f.owner.Raw("SELECT count(*) FROM agent_configuration.commands WHERE agent_id=? OR organization_id='A'", agentconfig.ImageAgentID).Scan(&count).Error)
	require.Zero(t, count)

	// Configuration rows can predate a narrower runtime. Neither hidden rows
	// nor their IDs may appear in a page or its continuation cursor.
	title := "/" + agentconfig.TitleAgentID
	call(server, "B", "GET", title, "", http.StatusNotFound)
	call(server, "B", "POST", title+"/enable", "{}", http.StatusNotFound)
	require.Contains(t, call(full, "B", "GET", title, "", http.StatusOK), `"activation":"NOT_ENABLED"`)
	for _, id := range []string{agentconfig.ArtworkAgentID, agentconfig.ImageAgentID, agentconfig.TitleAgentID} {
		call(full, "B", "POST", "/"+id+"/enable", "{}", http.StatusOK)
	}
	minePage := func(s *httptest.Server, query, wantID string) string {
		t.Helper()
		var page struct {
			Items []struct {
				Agent  agentconfig.OrganizationAgent
				CanUse bool
			}
			NextCursor string
		}
		raw := call(s, "B", "GET", "/mine?pageSize=1"+query, "", http.StatusOK)
		require.NoError(t, json.Unmarshal([]byte(raw), &page))
		require.Len(t, page.Items, 1, raw)
		require.Equal(t, wantID, page.Items[0].Agent.AgentID)
		require.False(t, page.Items[0].CanUse)
		return page.NextCursor
	}
	require.Empty(t, minePage(server, "", agentconfig.ContentAgentID))
	next := minePage(combined, "&activation=ENABLED", agentconfig.ContentAgentID)
	require.Equal(t, base64.RawURLEncoding.EncodeToString([]byte(agentconfig.ContentAgentID)), next)
	require.Empty(t, minePage(combined, "&activation=ENABLED&cursor="+next, agentconfig.ImageAgentID))
	require.NotEmpty(t, minePage(full, "", agentconfig.ArtworkAgentID))
	require.JSONEq(t, `{"items":[],"nextCursor":""}`, call(combined, "B", "GET", "/mine?activation=DISABLED", "", http.StatusOK))
}
