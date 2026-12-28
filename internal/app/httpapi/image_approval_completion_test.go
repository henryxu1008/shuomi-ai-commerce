package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset/assettest"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

func postImageApproval(t *testing.T, router *gin.Engine, operation, kind, run string, body any) *httptest.ResponseRecorder {
	t.Helper()
	data, err := json.Marshal(body)
	require.NoError(t, err)
	path := "/api/v1/workbench/sourcing/1688/acquisitions/" + operation + "/" + kind + "/runs/" + run + "/approve"
	if kind == "gallery" {
		path = "/api/v1/workbench/supply-preparations/sources/" + operation + "/images/runs/" + run + "/approve"
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req.WithContext(authidentity.WithAuthenticatedIdentity(req.Context(), id)))
	return response
}

type closingMainImage struct {
	acquisitionImageServiceSpy
	closeRun func()
}

func (s *closingMainImage) ApproveResults(context.Context, string, int64, string, string) error {
	s.approvals++
	s.closeRun()
	return imageagent.ErrCommandBlocked // Temporal closed between projection read and Update.
}

func TestAcquisitionImageApproveDuringCompletion(t *testing.T) {
	for _, name := range []string{"exact", "wrong action", "member changed", "not completed", "wrong result", "wrong node", "wrong revision", "blocked", "pending"} {
		t.Run(name, func(t *testing.T) {
			operation, action := uuid.NewString(), uuid.NewString()
			id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
			input, err := acquisitionMainRunInput(id, operation, action, "catalog-image-1")
			require.NoError(t, err)
			owner, err := imageagent.ArtifactOwnerKey(id.UserID)
			require.NoError(t, err)
			hash := strings.Repeat("a", 64)
			durable := imageagent.DurableAssetIdentity{ObjectKey: "image-agent/public/org/" + owner + "/" + input.RunID + "/1/main/1/0-" + hash + ".png", SHA256: hash}
			service := &closingMainImage{}
			service.projection = imageagent.RunProjection{
				Run:  imageagent.Run{ScopeProtocol: imageagent.OrganizationScopeProtocol, ID: input.RunID, TenantID: "org", UserID: "actor", MemberID: "member", BusinessTaskID: operation, TargetPlatform: "product", ImagePolicyContext: input.ImagePolicyContext, Status: imageagent.RunStatusAwaitingFinalApproval, ActivePlanRevision: 1},
				Plan: input.Plan, ResultDigest: "digest", AssetCatalog: imageagent.AssetCatalog{ProductContext: imageagent.ProductContextRef{ProductID: "product", SourceSnapshotVersion: 1}},
				Slots: []imageagent.SlotProjection{{Slot: input.Plan.Slots[0], Attempt: 1, Candidates: []imageagent.AssetCandidate{{AssetID: "image", DurableAsset: durable}}}},
			}
			reader := &acquisitionImageApprovalReaderSpy{}
			service.closeRun = func() {
				service.projection.Run.Status = imageagent.RunStatusCompleted
				service.projection.Run.CurrentNode = "complete"
				key := imagetemporal.ApprovalActionPublicationKey(action, input.RunID, 1)
				switch name {
				case "wrong action":
					key = uuid.NewString()
				case "member changed":
					service.projection.Run.MemberID = "other"
				case "not completed":
					service.projection.Run.Status = imageagent.RunStatusAwaitingFinalApproval
				case "wrong result":
					service.projection.ResultDigest = "other"
				case "wrong node":
					service.projection.Run.CurrentNode = "final_approval"
				case "wrong revision":
					service.projection.Run.ActivePlanRevision++
				case "blocked":
					service.projection.Run.Block = &imageagent.Block{}
				case "pending":
					service.projection.PendingCommand = &imageagent.PendingCommandReceipt{ActionID: action, Kind: "approve_results"}
				}
				reader.commit = asset.ApprovalCommit{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1, ActionID: key,
					Assets: []asset.ApprovedAsset{{ID: "image", RunID: input.RunID, PlanRevision: 1, SlotID: input.Plan.Slots[0].ID, Attempt: 1, Role: asset.RoleMain, URL: acquisitionImagePublicURLs{}.PublicURL(durable.ObjectKey)}}}
			}
			router := gin.New()
			for _, r := range acquisitionImageRoutes(service, &acquisitionImageCandidatesSpy{}, reader, func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }, acquisitionImagePublicURLs{}) {
				router.Handle(r.Method, r.Path, r.Handler)
			}
			response := postImageApproval(t, router, operation, "main-image", input.RunID, gin.H{"actionId": action, "planRevision": 1, "resultDigest": "digest"})
			require.Equal(t, 1, service.approvals)
			if name == "exact" {
				require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
				require.Equal(t, 1, reader.calls)
			} else {
				require.True(t, response.Code == http.StatusConflict || response.Code == http.StatusNotFound, response.Body.String())
				if name != "wrong action" {
					require.Zero(t, reader.calls)
				}
			}
		})
	}
}

type closingImageWorkflow struct {
	imageagent.WorkflowClient
	closeRun func()
	calls    int
	unknown  bool
}

func (w *closingImageWorkflow) ApproveResults(context.Context, imageagent.ApproveResultsCommand) error {
	w.calls++
	w.closeRun()
	if w.unknown {
		return errors.New("update acknowledgement lost")
	}
	return imageagent.ErrRunNotFound
}

type approvalSource struct {
	asset.ImageCandidateSelectionReader
	source     asset.SourceSelection
	err        error
	beforeRead func()
}

func (s *approvalSource) ReadSourceSelection(context.Context, asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	if before := s.beforeRead; before != nil {
		s.beforeRead = nil
		before()
	}
	return s.source, s.err
}

func (*approvalSource) ReadImageSetInventory(context.Context, asset.InventoryScope) (asset.ImageSetInventory, error) {
	return asset.ImageSetInventory{}, nil
}

func (*approvalSource) ResolveImageSetTarget(context.Context, asset.SourceSelection, *asset.ImageSetTarget, []asset.ApprovedAsset) (asset.ImageSetTargetResolution, error) {
	return asset.ImageSetTargetResolution{}, nil
}

func (s *approvalSource) ReadManualImage(_ context.Context, media asset.ManualImageReference) (asset.SourceImage, error) {
	id, url := "source-media-"+media.Hash, s.source.Images[0].URL
	return asset.SourceImage{ID: id, URL: url, ReferenceHash: asset.ReferenceHash(id, url), Width: 1024, Height: 1024}, nil
}

func TestGalleryImageApproveDuringCompletion(t *testing.T) {
	for _, name := range []string{"exact", "chat archived", "admission lost", "result changed"} {
		t.Run(name, func(t *testing.T) {
			id := uuid.NewString
			scope := asset.GalleryScope{TenantID: "org", ActorID: "actor", MemberID: "member", ConversationID: id(), MessageID: id()}
			source := asset.SourceSelection{ContextKind: string(imageagent.ImageSourceListing), TenantID: "org", ActorID: "actor", MemberID: "member", ItemID: id(), ProductKey: "product", TargetPlatform: "product", OwnProduct: true, OriginalPublicationID: id(), OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1}
			hash, photo := strings.Repeat("a", 64), "https://images.example.org/a.png"
			original := collection.StableID("org", source.OriginalPublicationID, "source-image", photo)
			source.Images = []asset.SourceImage{{ID: original, URL: photo, ReferenceHash: asset.ReferenceHash(original, photo), Width: 1024, Height: 1024}}
			scene := &savedScene{PublicationID: source.OriginalPublicationID, ApprovalKey: id(), Gallery: &savedGallery{Originals: []string{photo}}, media: []collection.OwnIntakeImage{{URL: photo, Hash: hash, Bytes: 20}}}
			stage := imageagent.GalleryStage{ConversationID: scope.ConversationID, MessageID: scope.MessageID, FirstKey: id(), FirstAction: id(), Shots: []imageagent.ImageSetSlotOriginal{{TaskID: "usage_scene", OriginalID: original}}}
			p := testGalleryProjection(t, scope, source, 0, stage, stage.FirstKey, stage.FirstAction)
			p.Run.ActivePlanRevision = 1
			slot := &p.Slots[0]
			slot.Closure = &imageagent.ImageSlotClosure{UnitVersion: "ai-micropoint-v1", Kind: "settled", IntentID: hash, Fingerprint: hash, SettlementProofDigest: hash, Points: 20}
			owner, err := imageagent.ArtifactOwnerKey(scope.ActorID)
			require.NoError(t, err)
			slot.Candidates[0] = imageagent.AssetCandidate{AssetID: "scene-result", SourceAssetID: original, Width: 1024, Height: 1024, Operations: []string{"render_source_edit"}, GenerationProof: slot.Closure.CandidateProof(),
				DurableAsset: imageagent.DurableAssetIdentity{ObjectKey: fmt.Sprintf("%s/org/%s/%s/1/usage_scene/1/0-%s.png", imageagent.PublishedArtifactPrefix, owner, p.Run.ID, hash), SHA256: hash}}
			require.NoError(t, imageagent.ValidatePlan(p.Plan))
			p.ResultDigest, err = imageagent.ImageSetResultDigest(p.Plan, p.Slots, nil)
			require.NoError(t, err)
			require.True(t, imageagent.CompleteGalleryStage(p))
			repo, wf := &imageSetHTTPRepository{projection: p}, &closingImageWorkflow{}
			service, err := imageagent.NewService(repo, wf, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
			require.NoError(t, err)
			facts, assets := &approvalSource{source: source}, assettest.NewMemoryRepository()
			selections, err := asset.NewImageSetService(facts, assets, facts, assets, facts, facts)
			require.NoError(t, err)
			selections.WithManualImages(facts)
			app := &fullImageApplication{service: service, readSources: &imageSetHTTPSource{binding: p.Plan.Set.Source, owned: true}, selections: selections, approvals: assets}
			checks := 0
			app.verifyChatGallery = func(_ context.Context, _ imageagent.ExecutionIdentity, g *imageagent.GalleryStage, b imageagent.ImageSourceBinding) *savedScene {
				checks++
				require.Equal(t, stage, *g)
				require.Equal(t, p.Plan.Set.Source, b)
				if name == "chat archived" && repo.projection.Run.Status == imageagent.RunStatusCompleted {
					return nil
				}
				return scene
			}
			module := fullImageModule{application: app, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
			router := gin.New()
			for _, r := range module.routes() {
				router.Handle(r.Method, r.Path, r.Handler)
			}
			body := fullImageSelectionBody{ActionID: scene.ApprovalKey, PlanRevision: 1, ResultDigest: p.ResultDigest, Choices: []asset.ImageSetChoice{{Kind: "source", SourceID: original, Presentation: asset.ImagePresentation{Group: "carousel", Order: 1}}}}
			cmd, err := fullImageSelection(p, body)
			require.NoError(t, err)
			cmd = *imageagent.CloneImageSetCommand(&cmd)
			require.True(t, scene.bindSelection("org", &stage, &cmd))
			preview, err := selections.Preview(t.Context(), cmd)
			require.NoError(t, err)
			body.SelectionDigest, cmd.SelectionDigest = preview.Digest, preview.Digest
			wf.closeRun = func() {
				_, err := selections.Select(t.Context(), cmd)
				require.NoError(t, err)
				repo.projection.Run.Status, repo.projection.Run.CurrentNode = imageagent.RunStatusCompleted, "complete"
				switch name {
				case "admission lost":
					repo.projection.Run.ImageAdmission = nil
				case "result changed":
					repo.projection.Slots = nil
				}
			}
			response := postImageApproval(t, router, source.ItemID, "gallery", p.Run.ID, body)
			require.Equal(t, 1, wf.calls, response.Body.String())
			if name == "exact" {
				require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
			} else {
				require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
			}
			require.Equal(t, 2, checks)
		})
	}
}

func TestAcquisitionImageServiceSeesCompletionBeforeUpdate(t *testing.T) {
	id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}
	run := imageagent.Run{ID: uuid.NewString(), BusinessTaskID: uuid.NewString(), TenantID: "org", UserID: "actor", MemberID: "member", ScopeProtocol: imageagent.OrganizationScopeProtocol, Status: imageagent.RunStatusCompleted, CurrentNode: "complete", ActivePlanRevision: 1}
	wf := &closingImageWorkflow{closeRun: func() {}}
	service, err := imageagent.NewService(imageSetHTTPRepository{projection: imageagent.RunProjection{Run: run}}, wf, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
	require.NoError(t, err)
	err = service.ApproveResults(authidentity.WithAuthenticatedIdentity(t.Context(), id), run.ID, 1, "digest", uuid.NewString())
	require.Zero(t, wf.calls)
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
}

func TestFullImageApproveDuringCompletion(t *testing.T) {
	for _, name := range []string{"exact", "already complete", "during preview", "wrong action", "changed choice", "wrong digest", "member changed", "source revoked", "read revoked", "pending", "not completed", "unknown"} {
		t.Run(name, func(t *testing.T) {
			operation, run, action := uuid.NewString(), uuid.NewString(), uuid.NewString()
			binding := imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceAcquisition, ProductID: "product", OperationID: operation, OriginalPublicationID: "publication", OriginalVersion: 1, EffectiveVersion: 1}
			repo := &imageSetHTTPRepository{projection: imageagent.RunProjection{
				Run:  imageagent.Run{ID: run, TenantID: "org", UserID: "actor", MemberID: "member", ScopeProtocol: imageagent.OrganizationScopeProtocol, BusinessTaskID: operation, TargetPlatform: "product", ActivePlanRevision: 1, Status: imageagent.RunStatusAwaitingFinalApproval},
				Plan: imageagent.Plan{Revision: 1, Set: &imageagent.ImageSetPlan{Source: binding, Target: imageagent.ImageTarget{Platform: "product"}}}, ResultDigest: strings.Repeat("a", 64)}}
			wf := &closingImageWorkflow{unknown: name == "unknown"}
			service, err := imageagent.NewService(repo, wf, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
			require.NoError(t, err)
			facts := &approvalSource{source: asset.SourceSelection{ContextKind: string(binding.ContextKind), TenantID: "org", ActorID: "actor", MemberID: "member", ItemID: operation, ProductKey: "product", TargetPlatform: "product", OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1,
				Images: []asset.SourceImage{{ID: "source", URL: "https://images.example.org/a.png", ReferenceHash: asset.ReferenceHash("source", "https://images.example.org/a.png"), Width: 2, Height: 2}}}}
			assets := assettest.NewMemoryRepository()
			selections, err := asset.NewImageSetService(facts, assets, facts, assets, facts, facts)
			require.NoError(t, err)
			app := &fullImageApplication{service: service, readSources: &imageSetHTTPSource{binding: binding}, selections: selections, approvals: assets}
			module := fullImageModule{application: app, bind: func(ctx context.Context, _ string) (context.Context, error) { return ctx, nil }}
			router := gin.New()
			for _, r := range module.routes() {
				router.Handle(r.Method, r.Path, r.Handler)
			}
			body := fullImageSelectionBody{ActionID: action, PlanRevision: 1, ResultDigest: repo.projection.ResultDigest, Choices: []asset.ImageSetChoice{{Kind: "source", SourceID: "source", Presentation: asset.ImagePresentation{Group: "detail", Order: 1}}}}
			original, err := fullImageSelection(repo.projection, body)
			require.NoError(t, err)
			preview, err := selections.Preview(t.Context(), original)
			require.NoError(t, err)
			body.SelectionDigest = preview.Digest
			wf.closeRun = func() {
				other := *imageagent.CloneImageSetCommand(&original)
				switch name {
				case "wrong action":
					other.ActionID = uuid.NewString()
				case "changed choice":
					other.Choices[0].Presentation.Group = "carousel"
				case "wrong digest":
					facts.source.Images[0].Width++
				}
				p, err := selections.Preview(t.Context(), other)
				require.NoError(t, err)
				other.SelectionDigest = p.Digest
				_, err = selections.Select(t.Context(), other)
				require.NoError(t, err)
				repo.projection.Run.Status = imageagent.RunStatusCompleted
				repo.projection.Run.CurrentNode = "complete"
				switch name {
				case "member changed":
					repo.projection.Run.MemberID = "other"
				case "source revoked":
					facts.err = asset.ErrSourceApprovalForbidden
				case "read revoked":
					app.readSources = &imageSetHTTPSource{err: asset.ErrSourceApprovalForbidden}
				case "pending":
					repo.projection.PendingCommand = &imageagent.PendingCommandReceipt{ActionID: action, Kind: "approve_results"}
				case "not completed", "unknown":
					repo.projection.Run.Status = imageagent.RunStatusAwaitingFinalApproval
				}
			}
			switch name {
			case "already complete":
				wf.closeRun()
			case "during preview":
				facts.beforeRead = wf.closeRun
			}
			response := postImageApproval(t, router, operation, "images", run, body)
			if name == "already complete" || name == "during preview" {
				require.Zero(t, wf.calls)
			} else {
				require.Equal(t, 1, wf.calls, response.Body.String())
			}
			switch name {
			case "exact", "already complete", "during preview":
				require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
			case "source revoked", "read revoked":
				require.Equal(t, http.StatusForbidden, response.Code, response.Body.String())
			case "unknown":
				require.JSONEq(t, `{"code":"OUTCOME_UNKNOWN"}`, response.Body.String())
			default:
				require.NotEqual(t, http.StatusAccepted, response.Code, response.Body.String())
			}
		})
	}
}
