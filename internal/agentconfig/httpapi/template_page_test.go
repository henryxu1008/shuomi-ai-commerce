package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/stretchr/testify/require"
)

type pageTemplates struct {
	agentconfig.Repository
	rows []agentconfig.Template
}

func (p pageTemplates) ReadCatalog(context.Context) ([]agentconfig.CatalogEntry, error) {
	first := p.rows[0]
	return []agentconfig.CatalogEntry{{Definition: commercetool.AgentDefinition{ID: first.AgentID, Version: "v1.0.0"}, ParameterSchema: first.SchemaVersion}}, nil
}

func (p pageTemplates) Templates(_ context.Context, scope agent.Scope, id, after, filter string, limit int) ([]agentconfig.Template, string, error) {
	if scope.OrganizationID != "org" || id != p.rows[0].AgentID || filter != "ACTIVE" {
		return nil, "", agentconfig.ErrInvalid
	}
	rows := p.rows
	for len(rows) > 0 && rows[0].TemplateID <= after {
		rows = rows[1:]
	}
	if len(rows) > limit {
		return rows[:limit], rows[limit-1].TemplateID, nil
	}
	return rows, "", nil
}

func TestProtectedTemplatePageFitsResponseLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	artwork := agentconfig.TemplateInput{Name: "图案", TargetPlatform: "sds", Artwork: &agentconfig.ArtworkTemplate{
		Schema: agentconfig.ArtworkParameterSchema, Style: "水彩", Constraints: strings.Repeat("a", 4096),
	}}
	content := agentconfig.TemplateInput{
		Name: strings.Repeat("&", 120), TargetPlatform: "product",
		DefaultKnowledgeBaseID: "45a227bb-b572-4138-8e2a-000000000001",
		Content:                &agentconfig.ContentTemplate{Schema: agentconfig.ContentParameterSchema},
	}
	fields := &content.Content.Selection
	fields.TargetLanguage = "en-x" + strings.Repeat("-abcdefgh", 13)
	fields.Title, fields.Description, fields.SellingPoints, fields.SEOKeywords = true, true, true, true
	for _, tc := range []struct {
		name, id     string
		input        agentconfig.TemplateInput
		count, limit int
		hidden       bool
		wantPages    int
	}{
		{"large POD templates", agentconfig.ArtworkAgentID, artwork, 62, 100, false, 3},
		{"escaped content names", agentconfig.ContentAgentID, content, 100, 100, false, 2},
		{"visibility applied before sizing", agentconfig.ContentAgentID, content, 100, 100, true, 1},
		{"one image template per page", agentconfig.ImageAgentID, agentconfig.HomeSceneInput(), 2, 1, false, 2},
		{"repository cursor and short final page", agentconfig.ArtworkAgentID, artwork, 5, 3, false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.True(t, tc.input.ValidForAgent(tc.id))
			rows := make([]agentconfig.Template, tc.count)
			for i := range rows {
				rows[i] = agentconfig.Template{
					TemplateID: fmt.Sprintf("45a227bb-b572-4138-8e2a-%012d", i+1), AgentID: tc.id,
					Lifecycle: "ACTIVE", Revision: "1", Version: "1", SchemaVersion: agentconfig.ParameterSchemaForAgent(tc.id),
					TemplateInput: tc.input, CreatedAt: time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC),
				}
			}
			fixture := pageTemplates{rows: rows}
			h := &Handler{Repository: fixture, Catalog: fixture, Authorize: func(_ context.Context, grants ...string) (agent.Scope, error) {
				require.Contains(t, grants, authz.PermissionWorkbenchAgentRead)
				return agent.Scope{OrganizationID: "org", ActorID: "actor"}, nil
			}, Knowledge: func(_ context.Context, _ agent.Scope, id string) error {
				require.Equal(t, content.DefaultKnowledgeBaseID, id)
				if tc.hidden {
					return agentconfig.ErrForbidden
				}
				return nil
			}}
			router := gin.New()
			for _, route := range Routes(h) {
				router.Handle(route.Method, route.Path, route.Handler)
			}
			next, seen, pages := "", 0, 0
			for {
				path := fmt.Sprintf("/%s/templates?lifecycle=ACTIVE&pageSize=%d", tc.id, tc.limit)
				if next != "" {
					path += "&cursor=" + next
				}
				response := call(router, http.MethodGet, path, "", nil)
				require.Equal(t, http.StatusOK, response.Code)
				require.LessOrEqual(t, response.Body.Len(), 128<<10)
				require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
				var page struct {
					Items []struct {
						agentconfig.Template
						KnowledgeAvailability string
					}
					NextCursor string
				}
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
				require.NotEmpty(t, page.Items)
				require.LessOrEqual(t, len(page.Items), tc.limit)
				for _, item := range page.Items {
					require.Less(t, seen, len(rows))
					want := rows[seen]
					if tc.hidden {
						want.DefaultKnowledgeBaseID = ""
						require.Equal(t, "UNAVAILABLE", item.KnowledgeAvailability)
					} else if want.DefaultKnowledgeBaseID != "" {
						require.Equal(t, "AVAILABLE", item.KnowledgeAvailability)
					}
					require.Equal(t, want, item.Template)
					seen++
				}
				pages++
				next = page.NextCursor
				if next == "" {
					break
				}
				require.Equal(t, cursor(rows[seen-1].TemplateID), next)
			}
			require.Equal(t, tc.count, seen)
			require.Equal(t, tc.wantPages, pages)
		})
	}
}

func TestTemplatePageEmptyOrUnrepresentable(t *testing.T) {
	replyPage := func(rows []agentconfig.Template) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		(&Handler{}).replyTemplates(c, agent.Scope{}, rows, "")
		return w
	}
	empty := replyPage(nil)
	require.Equal(t, http.StatusOK, empty.Code)
	require.JSONEq(t, `{"items":[],"nextCursor":""}`, empty.Body.String())
	// A malformed upstream row must not turn into a truncated item or a cursor loop.
	invalid := agentconfig.Template{TemplateInput: agentconfig.TemplateInput{Name: strings.Repeat("x", 128<<10)}}
	require.Equal(t, http.StatusServiceUnavailable, replyPage([]agentconfig.Template{invalid}).Code)
}
