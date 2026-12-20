//go:build integration

package knowledge_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	capstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storagecapacity"
	k "github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	knowledgehttp "github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
)

type listOriginalStore struct {
	k.KnowledgeObjectStore
	deletes int
}

func (*listOriginalStore) Inspect(context.Context, k.Object) (k.Inspection, error) {
	return k.Inspection{}, nil
}
func (*listOriginalStore) PutImmutableOnce(context.Context, k.Object) error { return nil }
func (*listOriginalStore) VerifyNamespace(context.Context, string) error    { return nil }
func (s *listOriginalStore) InspectOriginal(_ context.Context, _ string, o k.Object) (k.Inspection, error) {
	return k.Inspection{Exists: s.deletes == 0, SHA256: o.SHA256, SizeBytes: o.SizeBytes}, nil
}
func (s *listOriginalStore) DeleteOriginal(context.Context, string, k.Object) error {
	s.deletes++
	return nil
}

func TestOriginalFileListPostgresRecoversDisabledBaseHistory(t *testing.T) {
	ctx := t.Context()
	f := newContextFixture(t)
	gen := uuid.NewString()
	require.NoError(t, f.db.Exec("INSERT INTO public.knowledge_original_generation(singleton,generation) VALUES (true,?)", gen).Error)
	require.NoError(t, f.repo.ConfigureOriginalGeneration(ctx, gen))
	require.NoError(t, capstore.AutoMigrate(f.db))
	ledger, err := capstore.New(f.db)
	require.NoError(t, err)
	objects := &listOriginalStore{}
	svc, err := k.NewService(f.repo, objects)
	require.NoError(t, err)
	svc.ConfigureStorageCapacity(&storagecapacity.Meter{Writer: ledger, Namespace: "knowledge-test"})
	require.NoError(t, svc.ConfigureOriginalDeletion(objects, true))
	result, err := svc.Upload(ctx, k.Command{Scope: f.scope, Kind: "source_create", Key: uuid.NewString(), Name: "private", BaseID: f.base.ID}, "private.txt", []byte("abcdefg"))
	require.NoError(t, err)
	claim, err := f.repo.ClaimProcessing(ctx, uuid.NewString(), 1)
	require.NoError(t, err)
	require.Len(t, claim, 1)
	require.NoError(t, f.repo.Finish(ctx, claim[0], k.ParseResult{Text: "private"}))
	source, err := svc.GetSource(ctx, f.scope, result.Source.ID)
	require.NoError(t, err)
	disabled := f.apply(k.Command{Kind: "source_disable", SourceID: source.ID, Version: source.Version}).Source
	key := uuid.NewString()
	_, err = svc.DeleteOriginal(ctx, f.scope, source.ID, result.Revision.ID, key, disabled.Version, func(context.Context) error { return k.ErrForbidden })
	require.ErrorIs(t, err, k.ErrForbidden)
	op, err := svc.OriginalFile(ctx, f.scope, source.ID)
	require.NoError(t, err)
	require.Equal(t, k.OriginalFenced, op.State)
	require.NotEmpty(t, op.OperationID)

	// 100 newer disabled originals, equal timestamps. Neither the list nor its
	// order should depend on a per-object capacity query or the source list cap.
	require.NoError(t, f.db.Exec(`WITH created AS (
 INSERT INTO public.knowledge_sources(organization_id,id,base_id,name,state,version,fence_version,latest_revision_id,created_by,updated_by,created_at,updated_at)
 SELECT organization_id,gen_random_uuid(),base_id,name,state,version,fence_version,gen_random_uuid(),created_by,updated_by,now(),now()
 FROM public.knowledge_sources CROSS JOIN generate_series(1,100) WHERE id=?
 RETURNING organization_id,id,latest_revision_id
 ), revisions AS (
 INSERT INTO public.knowledge_revisions(organization_id,source_id,id,number,filename,content_type,size_bytes,sha256,object_key,state,text,next_attempt_at,created_at,updated_at)
 SELECT organization_id,id,latest_revision_id,1,'private.txt','text/plain',7,repeat('a',64),id::text,'AVAILABLE','private',now(),now(),now()
 FROM created RETURNING organization_id,id)
 INSERT INTO public.knowledge_original_uploads(organization_id,revision_id,generation,state,reservation_id)
 SELECT organization_id,id,?,'CONFIRMED',gen_random_uuid()::text FROM revisions`, source.ID, gen).Error)

	type page struct {
		Base       string `json:"knowledgeBaseId"`
		Items      []k.OriginalFile
		Pagination struct{ Page, PageSize, Total int }
	}
	h, err := knowledgehttp.NewHandler(svc)
	require.NoError(t, err)
	router := gin.New()
	for _, r := range knowledgehttp.Routes(h) {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	read := func(org, base, query string, status int) page {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "/api/v1/workbench/knowledge-bases/"+base+"/original-files"+query, nil)
		request = request.WithContext(authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{UserID: "another-admin", EffectiveOrganizationID: org}))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, request)
		require.Equal(t, status, rec.Code, rec.Body.String())
		var data page
		if status == 200 {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &data))
			require.Equal(t, base, data.Base)
			for _, s := range []string{"private", "objectKey", "reservation", "sha256", "namespace", "canDelete", "proof", "lease"} {
				require.NotContains(t, rec.Body.String(), s)
			}
		} else {
			require.NotContains(t, rec.Body.String(), op.OperationID)
		}
		return data
	}
	read("org-b", f.base.ID, "", 404)
	read(f.scope.OrganizationID, uuid.NewString(), "", 404)
	otherBase := f.apply(k.Command{Kind: "base_create", Name: "Other"}).Base
	require.Empty(t, read(f.scope.OrganizationID, otherBase.ID, "", 200).Items)
	first := read(f.scope.OrganizationID, f.base.ID, "", 200)
	require.Equal(t, 101, first.Pagination.Total)
	require.Len(t, first.Items, 20)
	require.Equal(t, op, first.Items[0])
	last := read(f.scope.OrganizationID, f.base.ID, "?page=6&pageSize=20", 200)
	require.Len(t, last.Items, 1)
	require.Empty(t, last.Items[0].OperationID)
	require.NotEqual(t, first.Items[1].SourceID, last.Items[0].SourceID)
	require.NoError(t, svc.ConfigureOriginalDeletion(objects, false))
	require.Equal(t, []k.OriginalFile{op}, read(f.scope.OrganizationID, f.base.ID, "", 200).Items)
	require.NoError(t, svc.ConfigureOriginalDeletion(objects, true))
	f.apply(k.Command{Kind: "base_disable", BaseID: f.base.ID, Version: f.base.Version})
	require.Equal(t, []k.OriginalFile{op}, read(f.scope.OrganizationID, f.base.ID, "", 200).Items)
	require.NoError(t, svc.ConfigureOriginalDeletion(objects, false))
	require.Zero(t, objects.deletes)
	next := k.Scope{OrganizationID: f.scope.OrganizationID, ActorID: "another-admin"}
	allow := func(context.Context) error { return nil }
	_, err = svc.DeleteOriginal(ctx, next, source.ID, uuid.NewString(), key, disabled.Version, allow)
	require.ErrorIs(t, err, k.ErrConflict)
	done, err := svc.ContinueOriginalDeletion(ctx, next, source.ID, op.OperationID, allow)
	require.NoError(t, err)
	require.Equal(t, k.OriginalReleased, done.State)
	require.Equal(t, []k.OriginalFile{done}, read(next.OrganizationID, f.base.ID, "", 200).Items)
	replay, err := svc.DeleteOriginal(ctx, next, source.ID, result.Revision.ID, key, disabled.Version, allow)
	require.NoError(t, err)
	require.Equal(t, done, replay)
	require.Equal(t, 1, objects.deletes)
	summary, err := ledger.ReadSummary(ctx, next.OrganizationID)
	require.NoError(t, err)
	require.Equal(t, "0", summary.OccupiedBytes)
}
