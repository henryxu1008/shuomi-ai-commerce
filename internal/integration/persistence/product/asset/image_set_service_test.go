package assetpersistence

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	productasset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"
)

type completeSetReadBudget struct{ calls int }

func (r *completeSetReadBudget) ResolveImageSetTarget(ctx context.Context, _ productasset.SourceSelection, _ *productasset.ImageSetTarget, selected []productasset.ApprovedAsset) (productasset.ImageSetTargetResolution, error) {
	r.calls++
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) < 20*time.Second {
		return productasset.ImageSetTargetResolution{}, context.DeadlineExceeded
	}
	if len(selected) != 40 {
		return productasset.ImageSetTargetResolution{}, productasset.ErrInvalidApproval
	}
	return productasset.ImageSetTargetResolution{}, nil
}

func TestCompleteImageSetPreviewAndSelectAllowDeclaredMaterialBudget(t *testing.T) {
	sources, input := setSelectionFixture()
	sources.selection.Images, input.Choices = nil, nil
	for i := 1; i <= 40; i++ {
		id := fmt.Sprintf("source-%d", i)
		url := "https://images.example.org/" + id + ".png"
		sources.selection.Images = append(sources.selection.Images, productasset.SourceImage{ID: id, URL: url, ReferenceHash: productasset.ReferenceHash(id, url), Width: 1024, Height: 1024})
		input.Choices = append(input.Choices, productasset.ImageSetChoice{Kind: "source", SourceID: id, Presentation: productasset.ImagePresentation{Group: "detail", Order: i}})
	}
	candidates := &setCandidateReader{}
	_, repo := setSelectionService(t, sources, candidates)
	reader := &completeSetReadBudget{}
	service, err := productasset.NewImageSetService(sources, repo, repo.(productasset.ImageSetInventoryReader), repo.(productasset.ApprovalCommitReader), candidates, reader)
	require.NoError(t, err)
	short, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = service.Preview(short, input)
	require.ErrorIs(t, err, context.DeadlineExceeded, "a shorter caller deadline remains authoritative")
	preview, err := service.Preview(context.Background(), input)
	require.NoError(t, err, "complete material verification receives its declared 20-second window")
	require.Len(t, preview.Assets, 40)
	input.SelectionDigest = preview.Digest
	receipt, err := service.Select(context.Background(), input)
	require.NoError(t, err)
	require.Len(t, receipt.AssetIDs, 40)
	reads := reader.calls
	replayed, err := service.Select(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, receipt, replayed)
	require.Equal(t, reads, reader.calls, "immutable replay does not start new material reads")
	require.Zero(t, candidates.calls)
}

type setSourceReader struct {
	selection productasset.SourceSelection
	calls     int
}

func (r *setSourceReader) ReadSourceSelection(context.Context, productasset.SourceSelectionRequest) (productasset.SourceSelection, error) {
	r.calls++
	return r.selection, nil
}

type setCandidateReader struct {
	calls           int
	deny            error
	differentResult bool
}

type manualSetReader struct {
	calls  int
	denied bool
}

func (r *manualSetReader) ReadManualImage(_ context.Context, ref productasset.ManualImageReference) (productasset.SourceImage, error) {
	r.calls++
	if r.denied {
		return productasset.SourceImage{}, productasset.ErrSourceApprovalForbidden
	}
	id := "source-media-" + ref.Hash
	url := "https://images.example.org/manual.png"
	return productasset.SourceImage{ID: id, URL: url, ReferenceHash: productasset.ReferenceHash(id, url), Width: 800, Height: 1000}, nil
}
func TestImageSetManualReplacementReadsExistingMediaOwnerAndRecordsItsOrigin(t *testing.T) {
	sources, input := setSelectionFixture()
	candidates := &setCandidateReader{}
	service, _ := setSelectionService(t, sources, candidates)
	manual := &manualSetReader{}
	service.WithManualImages(manual)
	input.Choices = []productasset.ImageSetChoice{{Kind: "manual", ManualMedia: &productasset.ManualImageReference{Hash: strings.Repeat("a", 64), Bytes: 100}, Presentation: productasset.ImagePresentation{Group: "carousel", Order: 1}}}
	preview, err := service.Preview(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, input.Choices[0].ManualMedia, preview.Assets[0].SourceApproval.ManualMedia)
	require.Zero(t, candidates.calls)
	require.Equal(t, 1, manual.calls)
	manual.denied = true
	_, err = service.Preview(context.Background(), input)
	require.ErrorIs(t, err, productasset.ErrSourceApprovalForbidden)
}

func (r *setCandidateReader) ReadImageSetCandidate(_ context.Context, source productasset.SourceSelection, _ productasset.ImageSetResultBinding, choice productasset.ImageSetChoice) (productasset.ImageSetCandidate, error) {
	r.calls++
	if r.deny != nil {
		return productasset.ImageSetCandidate{}, r.deny
	}
	hash := strings.Repeat("a", 64)
	digest := hash
	if r.differentResult && choice.SlotID == "second" {
		digest = strings.Repeat("b", 64)
	}
	candidate := productasset.ImageSetCandidate{Asset: productasset.ApprovedAsset{ID: choice.AssetID, RunID: choice.RunID, PlanRevision: choice.PlanRevision, SlotID: choice.SlotID, Attempt: choice.Attempt, Role: productasset.RoleGallery, URL: "https://images.example.org/" + choice.AssetID + ".png", SourceAssetID: "source-1", Width: 1024, Height: 1024, Operations: []string{"render_source_edit"}, GenerationEvidence: &productasset.GenerationEvidence{IntentID: hash, Fingerprint: hash, SettlementProofDigest: hash, ArtifactHash: hash}}, Result: productasset.ImageSetResultBinding{RunID: choice.RunID, PlanRevision: choice.PlanRevision, ResultDigest: digest}}
	if choice.Presentation.Color != "" {
		candidate.Asset.Presentation = &choice.Presentation
	}
	return candidate, nil
}

func TestColorImageReworkOnlyReplacesOneOfTwelveApprovedPositions(t *testing.T) {
	sources, input := setSelectionFixture()
	service, repo := setSelectionService(t, sources, &setCandidateReader{})
	ctx := context.Background()
	input.Choices = nil
	for _, color := range []string{"Black", "Gray", "White"} {
		for order := 1; order <= 4; order++ {
			id := fmt.Sprintf("%s-%d", color, order)
			input.Choices = append(input.Choices, productasset.ImageSetChoice{
				Kind: "generated", RunID: input.ApprovingResult.RunID, PlanRevision: 1, Attempt: 1, SlotID: id,
				ResultDigest: input.ApprovingResult.ResultDigest, AssetID: id + "-generated",
				Presentation: productasset.ImagePresentation{Color: color, Order: order, Group: "detail"},
			})
		}
	}
	preview, err := service.Preview(ctx, input)
	require.NoError(t, err)
	input.SelectionDigest = preview.Digest
	_, err = service.Select(ctx, input)
	require.NoError(t, err)
	inventories := repo.(productasset.ImageSetInventoryReader)
	scope := productasset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1}
	before, err := inventories.ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	require.Len(t, before.Assets, 12)
	const target = 10
	rework := productasset.ImageSetCommand{ActionID: "single-rework", Source: input.Source, ExpectedHead: before.Head,
		ApprovingResult:      productasset.ImageSetResultBinding{RunID: "new-single-run", PlanRevision: 1, ResultDigest: input.ApprovingResult.ResultDigest},
		ReplacedColorAssetID: before.Assets[target].ID}
	for i, img := range before.Assets {
		choice := productasset.ImageSetChoice{Kind: "approved", ApprovalActionID: input.ActionID, AssetID: img.ID, Presentation: *img.Presentation}
		if i == target {
			choice = productasset.ImageSetChoice{Kind: "generated", RunID: rework.ApprovingResult.RunID, PlanRevision: 1,
				Attempt: 1, SlotID: img.SlotID, AssetID: "replacement-candidate", ResultDigest: input.ApprovingResult.ResultDigest, Presentation: *img.Presentation}
		}
		rework.Choices = append(rework.Choices, choice)
	}
	wrong := rework
	wrong.Choices = append([]productasset.ImageSetChoice(nil), rework.Choices...)
	wrong.Choices[0], wrong.Choices[1] = wrong.Choices[1], wrong.Choices[0]
	_, err = service.Preview(ctx, wrong)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict)
	preview, err = service.Preview(ctx, rework)
	require.NoError(t, err)
	beforeSaving, err := inventories.ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, before, beforeSaving, "rejection or returning after preview leaves every formal image intact")
	rework.SelectionDigest = preview.Digest
	saved, err := service.Select(ctx, rework)
	require.NoError(t, err)
	require.Len(t, saved.AssetIDs, 12)
	after, err := inventories.ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	require.Len(t, after.Assets, 12)
	for i, img := range after.Assets {
		old := before.Assets[i]
		require.Equal(t, old.Presentation, img.Presentation)
		if i == target {
			require.Equal(t, rework.ApprovingResult.RunID, img.RunID)
			require.NotEqual(t, old.URL, img.URL)
			continue
		}
		require.Equal(t, old.RunID, img.RunID)
		require.Equal(t, old.SlotID, img.SlotID)
		require.Equal(t, old.URL, img.URL)
		require.Equal(t, old.GenerationEvidence, img.GenerationEvidence)
		require.Equal(t, &productasset.SelectionReceipt{ActionID: input.ActionID, AssetID: old.ID}, img.SelectionReceipt)
	}
	original, err := repo.(productasset.ApprovalCommitReader).ReadApprovalCommit(ctx, scope.TenantID, input.ActionID)
	require.NoError(t, err)
	require.Equal(t, before.Assets, original.Assets)
}

func setSelectionFixture() (*setSourceReader, productasset.ImageSetCommand) {
	imageURL := "https://images.example.org/source.png"
	source := &setSourceReader{selection: productasset.SourceSelection{TenantID: "org", ActorID: "actor", MemberID: "member", ItemID: "item", ProductKey: "product", OriginalPublicationID: "original", TargetPlatform: "product", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, Images: []productasset.SourceImage{{ID: "source-1", URL: imageURL, ReferenceHash: productasset.ReferenceHash("source-1", imageURL), Width: 1024, Height: 1024}}}}
	input := productasset.ImageSetCommand{ApprovingResult: productasset.ImageSetResultBinding{RunID: "run", PlanRevision: 1, ResultDigest: strings.Repeat("a", 64)}, ActionID: "select-1", Source: productasset.SourceSelectionRequest{ItemID: "item", OriginalPublicationID: "original", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}, Choices: []productasset.ImageSetChoice{{Kind: "source", SourceID: "source-1", Presentation: productasset.ImagePresentation{Group: "carousel", Order: 1}}, {Kind: "generated", AssetID: "candidate-1", RunID: "run", PlanRevision: 1, SlotID: "first", Attempt: 1, ResultDigest: strings.Repeat("a", 64), Presentation: productasset.ImagePresentation{Group: "detail", Order: 1}}}}
	return source, input
}

func setSelectionService(t *testing.T, sources *setSourceReader, candidates *setCandidateReader) (*productasset.ImageSetService, productasset.Repository) {
	t.Helper()
	db := openRepositoryTestDB(t)
	require.NoError(t, AutoMigrate(db))
	repo, err := NewRepository(db)
	require.NoError(t, err)
	service, err := productasset.NewImageSetService(sources, repo, repo.(productasset.ImageSetInventoryReader), repo.(productasset.ApprovalCommitReader), candidates, genericMaterialIdentity{})
	require.NoError(t, err)
	return service, repo
}

func TestImageSetCanExplicitlyReuseVersionAssetsAfterAnotherVersionIsApproved(t *testing.T) {
	sources, input := setSelectionFixture()
	sources.selection.EffectiveCatalogVersion, input.Source.EffectiveCatalogVersion = 2, 2
	input.ActionID = "approve-version-two"
	input.Choices = input.Choices[:1]
	candidates := &setCandidateReader{}
	service, repo := setSelectionService(t, sources, candidates)
	ctx := context.Background()
	preview, err := service.Preview(ctx, input)
	require.NoError(t, err)
	input.SelectionDigest = preview.Digest
	versionTwoReceipt, err := service.Select(ctx, input)
	require.NoError(t, err)
	reader := repo.(productasset.ImageSetInventoryReader)
	scope := productasset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 2}
	versionTwo, err := reader.ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	sources.selection.EffectiveCatalogVersion, input.Source.EffectiveCatalogVersion = 1, 1
	input.ActionID, input.ExpectedHead, input.SelectionDigest = "restore-version-one", versionTwo.Head, ""
	preview, err = service.Preview(ctx, input)
	require.NoError(t, err)
	input.SelectionDigest = preview.Digest
	_, err = service.Select(ctx, input)
	require.NoError(t, err)
	available, err := reader.ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	require.Len(t, available.Assets, 1, "the version-two approved image remains selectable")
	require.Equal(t, versionTwo.Assets, available.Assets)
	require.Equal(t, "restore-version-one", available.Head.ActionID)
	require.Equal(t, versionTwoReceipt.ActionID, available.ApprovalActionID)
	sources.selection.EffectiveCatalogVersion, input.Source.EffectiveCatalogVersion = 2, 2
	input.ActionID, input.ExpectedHead, input.SelectionDigest = "reselect-version-two", available.Head, ""
	input.Choices = []productasset.ImageSetChoice{{Kind: "approved", ApprovalActionID: available.ApprovalActionID, AssetID: available.Assets[0].ID, Presentation: productasset.ImagePresentation{Group: "detail", Order: 1}}}
	preview, err = service.Preview(ctx, input)
	require.NoError(t, err)
	input.SelectionDigest = preview.Digest
	receipt, err := service.Select(ctx, input)
	require.NoError(t, err)
	require.Len(t, receipt.AssetIDs, 1)
	selected, err := reader.ReadImageSetInventory(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, input.ActionID, selected.Head.ActionID)
	require.Equal(t, versionTwo.Assets[0].SourceApproval, selected.Assets[0].SourceApproval, "reselection preserves the approved original's provenance")
	require.Equal(t, versionTwo.Assets[0].URL, selected.Assets[0].URL)
	require.Equal(t, &productasset.ImagePresentation{Group: "detail", Order: 1}, selected.Assets[0].Presentation)
	require.Zero(t, candidates.calls, "reselection does not generate a new candidate")
}

func TestImageSetExplicitGenericAdoptionRequiresTheExactCurrentGenericHead(t *testing.T) {
	sources, input := setSelectionFixture()
	candidates := &setCandidateReader{}
	service, repo := setSelectionService(t, sources, candidates)
	preview, err := service.Preview(context.Background(), input)
	require.NoError(t, err)
	input.SelectionDigest = preview.Digest
	receipt, err := service.Select(context.Background(), input)
	require.NoError(t, err)
	generic, err := repo.(productasset.ImageSetInventoryReader).ReadImageSetInventory(context.Background(), productasset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1})
	require.NoError(t, err)
	sources.selection.EffectiveCatalogVersion, input.Source.EffectiveCatalogVersion = 2, 2
	input.ActionID, input.ExpectedHead, input.SelectionDigest = "approve-other-version", generic.Head, ""
	preview, err = service.Preview(context.Background(), input)
	require.NoError(t, err)
	input.SelectionDigest = preview.Digest
	_, err = service.Select(context.Background(), input)
	require.NoError(t, err)
	sources.selection.EffectiveCatalogVersion, input.Source.EffectiveCatalogVersion = 1, 1
	generic, err = repo.(productasset.ImageSetInventoryReader).ReadImageSetInventory(context.Background(), productasset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1})
	require.NoError(t, err)
	require.Equal(t, receipt.ActionID, generic.ApprovalActionID)
	require.Equal(t, "approve-other-version", generic.Head.ActionID)
	sources.selection.TargetPlatform = "shein"
	service, err = productasset.NewImageSetService(sources, repo, repo.(productasset.ImageSetInventoryReader), repo.(productasset.ApprovalCommitReader), candidates, selectedTargetPositions{t: t})
	require.NoError(t, err)
	input.ActionID = "adopt-1"
	input.ExpectedHead = productasset.ImageInventoryHead{}
	input.Source.TargetPlatform = "shein"
	input.SelectionDigest = ""
	input.Target = &productasset.ImageSetTarget{RecordID: "record", StoreID: "store", Site: "shein-us", ApplicationID: "application", ApplicationMode: "self_operated", CategoryID: 1, ProductTypeID: 2, AttributesDigest: strings.Repeat("a", 64), VariantsDigest: strings.Repeat("b", 64)}
	input.Choices = []productasset.ImageSetChoice{{Kind: "approved", ApprovalActionID: generic.ApprovalActionID, AssetID: receipt.AssetIDs[1], Presentation: productasset.ImagePresentation{Group: "detail", Order: 1}, OfficialPlacement: &productasset.ImageOfficialPlacement{Group: "skc", Type: 5, Sort: 1, Site: "shein-us"}}}
	_, err = service.Preview(context.Background(), input)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict)
	input.Choices[0].GenericHead = &generic.Head
	before := candidates.calls
	preview, err = service.Preview(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, before, candidates.calls, "adoption reads immutable approved materials without generating")
	input.Choices[0].GenericHead = &productasset.ImageInventoryHead{ActionID: "stale", PayloadHash: strings.Repeat("a", 64)}
	_, err = service.Preview(context.Background(), input)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict)
	input.Choices[0].GenericHead = &generic.Head
	input.SelectionDigest = preview.Digest
	_, err = service.Select(context.Background(), input)
	require.NoError(t, err)
}

type selectedTargetPositions struct {
	t    *testing.T
	deny bool
}

func (r selectedTargetPositions) ResolveImageSetTarget(_ context.Context, source productasset.SourceSelection, target *productasset.ImageSetTarget, assets []productasset.ApprovedAsset) (productasset.ImageSetTargetResolution, error) {
	if r.deny {
		return productasset.ImageSetTargetResolution{}, productasset.ErrApprovedAssetsNotReady
	}
	require.NotNil(r.t, assets[0].OfficialPlacement, "the rule owner must see the explicit position independently of the UI group")
	require.Equal(r.t, 5, assets[0].OfficialPlacement.Type)
	positions := make([]*productasset.ImageOfficialPlacement, len(assets))
	for i := range assets {
		positions[i] = assets[i].OfficialPlacement
	}
	return productasset.ImageSetTargetResolution{Target: target, RequirementDigest: strings.Repeat("c", 64), Placements: positions}, nil
}

func TestImageSetSelectionBindsExplicitPlatformPositionsToOriginalRequest(t *testing.T) {
	sources, input := setSelectionFixture()
	sources.selection.TargetPlatform = "shein"
	input.Source.TargetPlatform = "shein"
	input.Choices = input.Choices[:1]
	input.Target = &productasset.ImageSetTarget{RecordID: "record", StoreID: "store", Site: "shein-us", ApplicationID: "application", ApplicationMode: "self_operated", CategoryID: 1, ProductTypeID: 2, AttributesDigest: strings.Repeat("a", 64), VariantsDigest: strings.Repeat("b", 64)}
	input.Choices[0].OfficialPlacement = &productasset.ImageOfficialPlacement{Group: "skc", Type: 5, Sort: 3, Site: "shein-us"}
	_, repo := setSelectionService(t, sources, &setCandidateReader{})
	service, err := productasset.NewImageSetService(sources, repo, repo.(productasset.ImageSetInventoryReader), repo.(productasset.ApprovalCommitReader), &setCandidateReader{}, selectedTargetPositions{t: t})
	require.NoError(t, err)
	preview, err := service.Preview(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, input.Choices[0].OfficialPlacement, preview.Assets[0].OfficialPlacement)
	input.SelectionDigest = preview.Digest
	_, err = service.Select(context.Background(), input)
	require.NoError(t, err)
	input.Choices[0].OfficialPlacement.Type = 1
	_, err = service.Select(context.Background(), input)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict, "original action cannot be replayed with another official position")
}

type imageSetReplayStore struct {
	productasset.Repository
	productasset.ApprovalCommitReader
	afterMiss func()
	writes    int
}

func (r *imageSetReplayStore) ReadApprovalCommit(ctx context.Context, tenant, action string) (productasset.ApprovalCommit, error) {
	commit, err := r.ApprovalCommitReader.ReadApprovalCommit(ctx, tenant, action)
	if errors.Is(err, productasset.ErrApprovedAssetsNotReady) && r.afterMiss != nil {
		run := r.afterMiss
		r.afterMiss = nil
		run()
	}
	return commit, err
}

func (r *imageSetReplayStore) CommitApproval(ctx context.Context, c productasset.ApprovalCommit) (productasset.ApprovalReceipt, error) {
	r.writes++
	return r.Repository.CommitApproval(ctx, c)
}

func TestImageSetReplayDuringInitialReceiptLookup(t *testing.T) {
	for _, name := range []string{
		"preview", "select", "later_head", "method_disabled", "changed_request",
		"changed_digest", "another_action", "revoked", "another_member", "another_product",
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			sources, input := setSelectionFixture()
			writer, repo := setSelectionService(t, sources, &setCandidateReader{})
			preview, err := writer.Preview(ctx, input)
			require.NoError(t, err)
			input.SelectionDigest = preview.Digest
			inventories := repo.(productasset.ImageSetInventoryReader)
			scope := productasset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1}
			readInventory := func() productasset.ImageSetInventory {
				current, err := inventories.ReadImageSetInventory(ctx, scope)
				require.NoError(t, err)
				return current
			}
			var winner productasset.ApprovalReceipt
			var afterWrite productasset.ImageSetInventory
			reader := &imageSetReplayStore{Repository: repo, ApprovalCommitReader: repo.(productasset.ApprovalCommitReader)}
			// The first read has already missed. Commit on the original service
			// before the other request can observe the advanced inventory head.
			reader.afterMiss = func() {
				var err error
				winner, err = writer.Select(ctx, input)
				require.NoError(t, err)
				if name == "later_head" {
					next := input
					next.ActionID, next.ExpectedHead, next.SelectionDigest = "select-2", readInventory().Head, ""
					newPreview, err := writer.Preview(ctx, next)
					require.NoError(t, err)
					next.SelectionDigest = newPreview.Digest
					_, err = writer.Select(ctx, next)
					require.NoError(t, err)
				}
				afterWrite = readInventory()
				switch name {
				case "revoked":
					sources.selection.MemberID = ""
				case "another_member":
					sources.selection.MemberID = "member-2"
				case "another_product":
					sources.selection.ProductKey = "product-2"
				}
			}
			method := &methodSelectionReader{denied: name == "method_disabled"}
			service, err := productasset.NewImageSetService(sources, reader, inventories, reader, method, genericMaterialIdentity{})
			require.NoError(t, err)
			request := input
			switch name {
			case "changed_request":
				request.Choices = append([]productasset.ImageSetChoice(nil), input.Choices...)
				request.Choices[0].Presentation.Group = "detail"
			case "changed_digest":
				request.SelectionDigest = strings.Repeat("b", 64)
			case "another_action":
				request.ActionID = "another-action"
			}
			if name == "preview" {
				request.SelectionDigest = ""
				got, err := service.Preview(ctx, request)
				require.NoError(t, err)
				require.Equal(t, preview, got)
			} else {
				got, err := service.Select(ctx, request)
				switch name {
				case "revoked", "another_member":
					require.ErrorIs(t, err, productasset.ErrSourceApprovalForbidden)
					require.Zero(t, got)
				case "changed_request", "changed_digest", "another_action", "another_product":
					require.ErrorIs(t, err, productasset.ErrApprovalConflict)
					require.Zero(t, got)
				default:
					require.NoError(t, err)
					require.Equal(t, winner, got)
				}
			}
			require.Equal(t, input.ActionID, winner.ActionID)
			require.Equal(t, afterWrite, readInventory())
			require.Zero(t, reader.writes)
			require.Zero(t, method.calls)
			require.False(t, method.held)
			if name == "another_action" {
				require.Equal(t, 1, method.gates, "a new action still requires the use gate")
			} else {
				require.Zero(t, method.gates)
			}
		})
	}
}

type imageSetUseRace struct {
	methodSelectionReader
	duringCandidate, duringGuard func()
}

func (r *imageSetUseRace) ReadImageSetCandidate(ctx context.Context, source productasset.SourceSelection, result productasset.ImageSetResultBinding, choice productasset.ImageSetChoice) (productasset.ImageSetCandidate, error) {
	if r.duringCandidate != nil {
		r.duringCandidate()
		// The approving Run is no longer awaiting approval.
		return productasset.ImageSetCandidate{}, imageagent.ErrRevisionConflict
	}
	return r.setCandidateReader.ReadImageSetCandidate(ctx, source, result, choice)
}

func (r *imageSetUseRace) AcquireImageSetSelection(ctx context.Context, source productasset.SourceSelection, request productasset.ImageSetCommand) (func(), error) {
	if r.duringGuard != nil {
		r.duringGuard()
		return nil, imageagent.ErrCommandBlocked
	}
	return r.methodSelectionReader.AcquireImageSetSelection(ctx, source, request)
}

func TestImageSetReplayAfterInventoryRead(t *testing.T) {
	for _, phase := range []string{"candidate", "guard"} {
		for _, name := range []string{"preview", "select", "absent", "revoked", "changed_request", "changed_digest"} {
			t.Run(phase+"/"+name, func(t *testing.T) {
				ctx := t.Context()
				sources, input := setSelectionFixture()
				writer, repo := setSelectionService(t, sources, &setCandidateReader{})
				preview, err := writer.Preview(ctx, input)
				require.NoError(t, err)
				input.SelectionDigest = preview.Digest
				var winner productasset.ApprovalReceipt
				calls := 0
				// Both callers saw the same head. B may see an advanced Run or
				// disabled method only after A commits the selection.
				advance := func() {
					calls++
					if name != "absent" {
						var err error
						winner, err = writer.Select(ctx, input)
						require.NoError(t, err)
					}
					if name == "revoked" {
						sources.selection.MemberID = ""
					}
				}
				method := &imageSetUseRace{}
				originalErr := imageagent.ErrRevisionConflict
				if phase == "candidate" {
					method.duringCandidate = advance
				} else {
					method.duringGuard = advance
					originalErr = imageagent.ErrCommandBlocked
				}
				reader := &imageSetReplayStore{Repository: repo, ApprovalCommitReader: repo.(productasset.ApprovalCommitReader)}
				service, err := productasset.NewImageSetService(sources, reader, repo.(productasset.ImageSetInventoryReader), reader, method, genericMaterialIdentity{})
				require.NoError(t, err)
				request := input
				switch name {
				case "changed_request":
					request.Choices = append([]productasset.ImageSetChoice(nil), input.Choices...)
					request.Choices[1].AssetID = "different-candidate"
				case "changed_digest":
					request.SelectionDigest = strings.Repeat("b", 64)
				}
				if name == "preview" {
					request.SelectionDigest = ""
					got, err := service.Preview(ctx, request)
					require.NoError(t, err)
					require.Equal(t, preview, got)
				} else {
					got, err := service.Select(ctx, request)
					switch name {
					case "select":
						require.NoError(t, err)
						require.Equal(t, winner, got)
					case "absent":
						require.ErrorIs(t, err, originalErr)
					case "revoked":
						require.ErrorIs(t, err, productasset.ErrSourceApprovalForbidden)
					case "changed_request", "changed_digest":
						require.ErrorIs(t, err, productasset.ErrApprovalConflict)
					}
					if err != nil {
						require.Zero(t, got)
					}
				}
				require.Equal(t, 1, calls)
				require.Zero(t, reader.writes)
				require.False(t, method.held)
			})
		}
	}
}

func TestImageSetSelectionResolvesSourcesAndCandidatesThenReplaysOriginalReceipt(t *testing.T) {
	sources, input := setSelectionFixture()
	candidates := &setCandidateReader{}
	service, repo := setSelectionService(t, sources, candidates)
	ctx := context.Background()
	preview, err := service.Preview(ctx, input)
	require.NoError(t, err)
	require.Len(t, preview.Assets, 2)
	require.NotEqual(t, "candidate-1", preview.Assets[1].ID)
	require.Equal(t, "run", preview.Assets[1].RunID)
	input.SelectionDigest = preview.Digest
	receipt, err := service.Select(ctx, input)
	require.NoError(t, err)
	require.Len(t, receipt.AssetIDs, 2)
	inventory, err := repo.(productasset.ImageSetInventoryReader).ReadImageSetInventory(ctx, productasset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1})
	require.NoError(t, err)
	next := input
	next.ActionID = "select-2"
	next.ExpectedHead = inventory.Head
	next.SelectionDigest = ""
	next.Choices = []productasset.ImageSetChoice{{Kind: "approved", ApprovalActionID: input.ActionID, AssetID: receipt.AssetIDs[1], Presentation: productasset.ImagePresentation{Group: "detail", Order: 1}}}
	preview, err = service.Preview(ctx, next)
	require.NoError(t, err)
	require.NotEqual(t, receipt.AssetIDs[1], preview.Assets[0].ID)
	require.Equal(t, receipt.AssetIDs[1], preview.Assets[0].SelectionReceipt.AssetID)
	require.Equal(t, "run", preview.Assets[0].RunID)
	next.SelectionDigest = preview.Digest
	_, err = service.Select(ctx, next)
	require.NoError(t, err)
	calls := candidates.calls
	candidates.deny = productasset.ErrApprovedAssetsNotReady
	replay, err := service.Select(ctx, input)
	require.NoError(t, err)
	require.Equal(t, receipt, replay)
	require.Equal(t, calls, candidates.calls, "receipt replay must not re-evaluate mutable candidates or current head")
	changed := input
	changed.Choices = append([]productasset.ImageSetChoice(nil), input.Choices...)
	changed.Choices[0].Presentation.Group = "detail"
	_, err = service.Select(ctx, changed)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict)
}

func TestImageSetSelectionRejectsUnknownCandidateAndConflictingResultDigests(t *testing.T) {
	for _, mode := range []string{"unknown", "mixed_digests", "duplicate", "foreign_source"} {
		t.Run(mode, func(t *testing.T) {
			sources, input := setSelectionFixture()
			candidates := &setCandidateReader{}
			switch mode {
			case "unknown":
				candidates.deny = productasset.ErrApprovedAssetsNotReady
			case "mixed_digests":
				second := input.Choices[1]
				second.AssetID = "candidate-2"
				second.SlotID = "second"
				second.ResultDigest = strings.Repeat("b", 64)
				second.Presentation.Order = 2
				input.Choices = append(input.Choices, second)
				candidates.differentResult = true
			case "duplicate":
				second := input.Choices[1]
				second.Presentation.Order = 2
				input.Choices = append(input.Choices, second)
			case "foreign_source":
				input.Source.OriginalPublicationID = "foreign"
			}
			service, repo := setSelectionService(t, sources, candidates)
			_, err := service.Preview(context.Background(), input)
			require.Error(t, err)
			_, err = repo.(productasset.ApprovalCommitReader).ReadApprovalCommit(context.Background(), "org", input.ActionID)
			require.ErrorIs(t, err, productasset.ErrApprovedAssetsNotReady)
		})
	}
}

type genericMaterialIdentity struct{}

func (genericMaterialIdentity) ResolveImageSetTarget(context.Context, productasset.SourceSelection, *productasset.ImageSetTarget, []productasset.ApprovedAsset) (productasset.ImageSetTargetResolution, error) {
	return productasset.ImageSetTargetResolution{}, nil
}

func TestGenericSourceSelectionProbesRealDimensionsThroughTheMaterialResolver(t *testing.T) {
	sources, input := setSelectionFixture()
	sources.selection.Images[0].Width, sources.selection.Images[0].Height = 0, 0
	input.Choices = input.Choices[:1]
	candidates := &setCandidateReader{}
	_, repo := setSelectionService(t, sources, candidates)
	var content bytes.Buffer
	require.NoError(t, png.Encode(&content, image.NewRGBA(image.Rect(0, 0, 900, 1200))))
	reads := 0
	service, err := productasset.NewImageSetService(sources, repo, repo.(productasset.ImageSetInventoryReader), repo.(productasset.ApprovalCommitReader), candidates, imageapp.ImageSetMaterialTargetResolver{ReadBytes: func(context.Context, imageagent.AuthorizedAsset, int64) ([]byte, error) {
		reads++
		return content.Bytes(), nil
	}})
	require.NoError(t, err)
	preview, err := service.Preview(context.Background(), input)
	require.NoError(t, err)
	require.Equal(t, 900, preview.Assets[0].Width)
	require.Equal(t, 1200, preview.Assets[0].Height)
	input.SelectionDigest = preview.Digest
	receipt, err := service.Select(context.Background(), input)
	require.NoError(t, err)
	inventory, err := repo.(productasset.ImageSetInventoryReader).ReadImageSetInventory(context.Background(), productasset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1})
	require.NoError(t, err)
	require.Equal(t, receipt.AssetIDs[0], inventory.Assets[0].ID)
	require.Equal(t, 900, inventory.Assets[0].Width)
	require.Equal(t, 1200, inventory.Assets[0].Height)
	require.Zero(t, candidates.calls)
	require.Equal(t, 2, reads)
}

func TestUploadedOriginalsKeepApprovalVersionAndReplayWithoutRereading(t *testing.T) {
	source, original := setSelectionFixture()
	_, repo := setSelectionService(t, source, &setCandidateReader{})
	checkUploadedOriginalApproval(t, context.Background(), repo, source, original)
}

func checkUploadedOriginalApproval(t *testing.T, ctx context.Context, repo productasset.Repository, source *setSourceReader, original productasset.ImageSetCommand) {
	t.Helper()
	source.selection.OwnProduct = true
	service, err := productasset.NewSourceApprovalService(source, repo, repo.(productasset.ApprovalCommitReader))
	require.NoError(t, err)
	current, reads := uint64(2), 0
	advanceDuringRead := false
	catalogUnavailable := false
	service.WithUploadedOriginals(func(context.Context, string, string) (productasset.UploadedOriginal, error) {
		reads++
		if advanceDuringRead {
			current++
		}
		return productasset.UploadedOriginal{Media: productasset.ManualImageReference{Hash: strings.Repeat("a", 64), Bytes: 50}, Width: 16, Height: 20}, nil
	}, func(_ context.Context, params productasset.SourceSelectionRequest) error {
		if catalogUnavailable {
			return productasset.ErrRepositoryUnavailable
		}
		if params.EffectiveCatalogVersion != current {
			return productasset.ErrUploadedOriginalsChanged
		}
		return nil
	})
	command := func(key string, version uint64) productasset.SourceApprovalCommand {
		source.selection.EffectiveCatalogVersion = version
		selection := original.Source
		selection.EffectiveCatalogVersion = version
		return productasset.SourceApprovalCommand{ActionID: key, Selection: selection, UploadedOriginals: true,
			Images: []productasset.SourceImageChoice{{ID: source.selection.Images[0].ID, Role: productasset.RoleMain}}}
	}
	_, err = service.Approve(ctx, command("stale-uploaded-original", 1))
	require.ErrorIs(t, err, productasset.ErrUploadedOriginalsChanged)
	_, err = repo.(productasset.ApprovalCommitReader).ReadApprovalCommit(ctx, source.selection.TenantID, "stale-uploaded-original")
	require.ErrorIs(t, err, productasset.ErrApprovedAssetsNotReady)
	catalogUnavailable = true
	_, err = service.Approve(ctx, command("unknown-current-version", 2))
	require.ErrorIs(t, err, productasset.ErrRepositoryUnavailable)
	catalogUnavailable = false
	require.Equal(t, 1, reads)
	first := command("first-uploaded-original", 2)
	firstReceipt, err := service.Approve(ctx, first)
	require.NoError(t, err)
	require.Len(t, firstReceipt.AssetIDs, 1)
	require.Equal(t, 2, reads)
	_, err = service.Approve(ctx, command("same-version", 2))
	require.ErrorIs(t, err, productasset.ErrUploadedOriginalsChanged)
	_, err = repo.(productasset.ApprovalCommitReader).ReadApprovalCommit(ctx, source.selection.TenantID, "same-version")
	require.ErrorIs(t, err, productasset.ErrApprovedAssetsNotReady)

	current = 3
	replay, err := service.Approve(ctx, first)
	require.NoError(t, err)
	require.Equal(t, firstReceipt, replay)
	require.Equal(t, 2, reads)
	first.Images[0].Role = productasset.RoleGallery
	_, err = service.Approve(ctx, first)
	require.ErrorIs(t, err, productasset.ErrApprovalConflict)

	second, err := service.Approve(ctx, command("new-version", 3))
	require.NoError(t, err)
	advanceDuringRead = true
	current = 4
	_, err = service.Approve(ctx, command("catalog-changed-during-read", 4))
	require.ErrorIs(t, err, productasset.ErrUploadedOriginalsChanged)
	_, err = repo.(productasset.ApprovalCommitReader).ReadApprovalCommit(ctx, source.selection.TenantID, "catalog-changed-during-read")
	require.ErrorIs(t, err, productasset.ErrApprovedAssetsNotReady)

	reader := repo.(productasset.ImageSetInventoryReader)
	for version, receipt := range map[uint64]productasset.ApprovalReceipt{2: firstReceipt, 3: second} {
		inventory, err := reader.ReadImageSetInventory(ctx, productasset.InventoryScope{TenantID: source.selection.TenantID, ProductKey: source.selection.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: version})
		require.NoError(t, err)
		require.Equal(t, receipt.ActionID, inventory.ApprovalActionID)
		require.Equal(t, second.ActionID, inventory.Head.ActionID)
		require.Len(t, inventory.Assets, 1)
		proof := inventory.Assets[0]
		require.Equal(t, "source-media-"+proof.SourceApproval.ManualMedia.Hash, proof.SourceAssetID)
		require.Equal(t, productasset.ReferenceHash(proof.SourceAssetID, proof.URL), proof.SourceApproval.ReferenceHash)
	}
}
