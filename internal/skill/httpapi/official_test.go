package skillhttp

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	"github.com/stretchr/testify/require"
)

type officialRepo struct {
	d.Repository
	calls int
}

type imageCandidateRepo struct {
	d.Repository
	target   string
	selected *d.CandidateSelection
}

func (r *imageCandidateRepo) CandidatesForTarget(_ context.Context, p d.Principal, target string, selected *d.CandidateSelection) ([]d.Version, error) {
	if !p.UseOrganization {
		return nil, d.ErrForbidden
	}
	r.target = target
	r.selected = selected
	return []d.Version{}, nil
}

func TestImageCandidatesUseImageAuthorityInsteadOfTitleAdmission(t *testing.T) {
	repo := &imageCandidateRepo{}
	title, err := d.NewService(repo, func(context.Context) (d.Principal, error) { return d.Principal{UserID: "actor"}, nil })
	require.NoError(t, err)
	images, err := d.NewService(repo, func(context.Context) (d.Principal, error) {
		return d.Principal{UserID: "actor", UseOrganization: true}, nil
	})
	require.NoError(t, err)
	engine := gin.New()
	for _, r := range Routes(&Handler{Service: title, ImageService: images}) {
		if r.Path == Base+"/organization/image-candidates" {
			require.Equal(t, authz.PermissionImageAgentWrite, r.Permission)
		}
		engine.Handle(r.Method, r.Path, r.Handler)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest("GET", Base+"/organization/image-candidates", nil))
	require.Equal(t, 200, w.Code)
	require.Equal(t, d.ImageTarget, repo.target)
	require.Nil(t, repo.selected)
	w = httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest("GET", Base+"/organization/candidates", nil))
	require.Equal(t, 403, w.Code)
	id := uuid.NewString()
	query := "?skillId=" + id + "&version=2&digest=" + strings.Repeat("a", 64)
	for _, path := range []string{"candidates", "image-candidates"} {
		get := func(q string) int {
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, httptest.NewRequest("GET", Base+"/organization/"+path+q, nil))
			return w.Code
		}
		for _, invalid := range []string{"?version=2", query + "&version=2", query[:len(query)-1], strings.Replace(query, "version=2", "version=02", 1), query + "&x=1", query + "&x=%zz"} {
			require.Equal(t, 400, get(invalid), invalid)
		}
		if path == "candidates" {
			require.Equal(t, 403, get(query))
		} else {
			require.Equal(t, 400, get(query+"&target=product-title"))
			require.Equal(t, 200, get(query))
			require.Equal(t, &d.CandidateSelection{ID: id, Version: 2, Digest: strings.Repeat("a", 64)}, repo.selected)
		}
	}
}

func (r *officialRepo) InstallOfficial(_ context.Context, p d.Principal, resolve d.ResolvePrincipal) (d.OfficialInstallResult, error) {
	r.calls++
	return d.OfficialInstallResult{Installed: []agent.SkillVersionRef{}, Existing: []agent.SkillVersionRef{}}, nil
}

func TestOfficialInstallUsesOnlyVerifiedMaintainerAndServerRelease(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &officialRepo{}
	maintainer := true
	service, err := d.NewService(repo, func(context.Context) (d.Principal, error) {
		return d.Principal{UserID: "verified-user", PlatformMaintainer: maintainer}, nil
	})
	require.NoError(t, err)
	engine := gin.New()
	for _, r := range Routes(&Handler{Service: service}) {
		engine.Handle(r.Method, r.Path, r.Handler)
	}
	request := func(body string) int {
		req := httptest.NewRequest("POST", Base+"/official/install", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", uuid.NewString())
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec.Code
	}
	require.Equal(t, 200, request(`{}`))
	require.Equal(t, 1, repo.calls)
	require.Equal(t, 400, request(`{"owner":"PLATFORM","files":[]}`))
	require.Equal(t, 1, repo.calls)
	maintainer = false
	require.Equal(t, 403, request(`{}`))
	require.Equal(t, 1, repo.calls)
}
