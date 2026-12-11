package imageagentapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

type planningSourceFixture asset.SourceSelection

func (s planningSourceFixture) ReadSourceSelection(context.Context, asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	return asset.SourceSelection(s), nil
}

type planningPublicationFixture struct {
	fact sourcing.PersistedPublication
}

func (p planningPublicationFixture) Read(context.Context, string, string) (sourcing.PersistedPublication, error) {
	return p.fact, nil
}

func TestPrepareProductImagePlanningBindsStyleAndAllOrderedOriginals(t *testing.T) {
	in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member", BusinessTaskID: "task", InvocationID: "planning",
		Operation: aicapability.OperationProductImagePlanning}
	ref := agentconfig.TemplateRef{TemplateID: "0aa2f89e-1261-4db0-9221-c522a4893dc0", Revision: "7"}
	template := agentconfig.Template{TemplateID: ref.TemplateID, AgentID: agentconfig.ImageAgentID, Lifecycle: "ACTIVE", Version: "7",
		TemplateInput: agentconfig.TemplateInput{TargetPlatform: "product", Image: &agentconfig.SetTemplate{
			Schema: agentconfig.ImageConfigurationSchema, Mode: "standard", Background: "暖色工作室", Language: "zh",
			Carousel: []agentconfig.ContentTask{{ID: "cover", Purpose: "product_identity"}},
		}}}
	warm, err := imageagent.FreezeProductImageStyle(ref, template)
	require.NoError(t, err)
	template.Image.Background = "中性白底"
	template.Version, ref.Revision = "8", "8"
	neutral, err := imageagent.FreezeProductImageStyle(ref, template)
	require.NoError(t, err)
	request := ProductImagePlanningRequest{
		ProductKey: "product", Style: &warm, Brief: "保留商品原色", Source: asset.SourceSelectionRequest{
			ContextKind: "supply", ItemID: "item", OriginalPublicationID: "pub", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product",
		}, Goals: []imageagent.ProductImageGoal{
			{ID: "cover", Group: "carousel", Purpose: "product_identity"},
			{ID: "detail", Group: "detail", Purpose: "detail_closeup"},
		}}
	contents := make(map[string][]byte)
	var originals []asset.SourceImage
	var reads []string
	source := planningSourceFixture{OwnProduct: true, ContextKind: "supply",
		TenantID: "org", ActorID: "actor", MemberID: "member", ItemID: "item", ProductKey: "product", OriginalPublicationID: "pub",
		OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	materials := DeliveryMaterials{
		Sources: source, WriteSources: source,
		Publications: planningPublicationFixture{fact: sourcing.PersistedPublication{Receipt: sourcing.PublicationReceipt{
			OrganizationID: "org", ActorID: "actor", ProductKey: "product", CatalogPublicationID: "pub", CatalogVersion: 1,
			Producer: sourcing.ProducerDescriptor{Kind: "own_product", Version: "v1"},
		}}},
		IdentifyOriginals: func(catalog.PublishedSnapshot) []asset.SourceImage { return originals },
		LocalAdmission:    func(context.Context, asset.SourceSelection) error { return nil },
		OwnedSource: func(_ context.Context, _ string, url string, _ int64) ([]byte, bool, error) {
			id := strings.TrimPrefix(url, "https://private.invalid/")
			reads = append(reads, id)
			data, ok := contents[id]
			return data, ok, nil
		},
	}

	var ids []string
	for i := 1; i <= 7; i++ {
		id := fmt.Sprintf("original-%d", i)
		ids = append(ids, id)
		var content bytes.Buffer
		require.NoError(t, png.Encode(&content, image.NewRGBA(image.Rect(0, 0, i, i))))
		originals = append(originals, asset.SourceImage{ID: id, URL: "https://private.invalid/" + id})
		contents[id] = content.Bytes()
	}
	warmPrepared, err := materials.PrepareProductImagePlanning(t.Context(), request, in)
	require.NoError(t, err)
	require.Equal(t, ids, reads)
	warmInput, basis := warmPrepared.Input, warmPrepared.Basis
	require.Equal(t, "original-7", basis.Originals[6].ID)
	require.Len(t, basis.Goals, 2)
	require.Equal(t, contents["original-7"], warmInput.ImageContents[6])
	require.Equal(t, warmInput.Images[6].ContentSHA256, warmPrepared.SourceContentSHA256[6])
	require.Contains(t, warmInput.Prompt, "暖色工作室")
	require.Contains(t, warmInput.Prompt, "保留商品原色")
	require.NotContains(t, warmInput.Prompt, "private.invalid")

	in.Profile.OutputSchemaVersion = imageagent.ProductImageEvidencePlanVersion
	request.Style = &neutral
	request.Goals = append(request.Goals, imageagent.ProductImageGoal{ID: "usage", Group: "detail", Purpose: "use_scenario"})
	neutralPrepared, err := materials.PrepareProductImagePlanning(t.Context(), request, in)
	require.NoError(t, err)
	neutralInput, basis := neutralPrepared.Input, neutralPrepared.Basis
	require.Equal(t, warmInput.Images, neutralInput.Images)
	require.Contains(t, neutralInput.System, imageagent.ProductImageEvidencePlanVersion)
	require.Contains(t, neutralInput.Prompt, "中性白底")
	require.NotContains(t, neutralInput.Prompt, "暖色工作室")
	require.Len(t, basis.Goals, 3)
	coverage := make([]imageagent.PlanningCoverage, 0, len(ids))
	for _, id := range ids {
		coverage = append(coverage, imageagent.PlanningCoverage{SourceID: id, Fit: "unsuitable"})
	}
	result, err := json.Marshal(imageagent.ProductImagePlan{Version: imageagent.ProductImageEvidencePlanVersion, Slots: []imageagent.PlannedImageSlot{
		{GoalID: "cover", Action: "reuse", SourceID: "original-7", Reason: "The complete product is visible.",
			Coverage: []imageagent.PlanningCoverage{{SourceID: "original-7", Fit: "reuse"}}},
		{GoalID: "detail", Action: "pad", SourceID: "original-2", Reason: "The joint is visible and only the framing needs to change.",
			Coverage: []imageagent.PlanningCoverage{{SourceID: "original-2", Fit: "pad"}}},
		{GoalID: "usage", Action: "generate", References: []string{"original-7", "original-2"}, Coverage: coverage, Composition: "商品放在普通工作台上"},
	}})
	require.NoError(t, err)
	plan, err := imageagent.DecodeProductImagePlanForVersion(result, basis, neutralInput.Profile.OutputSchemaVersion)
	require.NoError(t, err)
	require.Len(t, plan.GenerationSlots(), 1)
	require.Equal(t, []string{"original-7", "original-2"}, plan.GenerationSlots()[0].References)

	t.Run("prepares the complete original set within the visual request limits", func(t *testing.T) {
		for _, size := range []int{aicapability.MaximumSingleImageBytes + 1, aicapability.MaximumSingleImageBytes - 1} {
			t.Run(fmt.Sprintf("source size %d", size), func(t *testing.T) {
				saved := make(map[string][]byte)
				for _, id := range ids {
					saved[id] = contents[id]
					contents[id] = planningPNGWithComment(saved[id], size, "original")
				}
				defer func() {
					for id, data := range saved {
						contents[id] = data
					}
				}()
				reads = nil
				prepared, err := materials.PrepareProductImagePlanning(t.Context(), request, in)
				require.NoError(t, err)
				require.Equal(t, ids, reads)
				require.Len(t, prepared.Input.Images, len(ids))
				require.Len(t, prepared.SourceContentSHA256, len(ids))
				var total int
				for i, id := range ids {
					data := prepared.Input.ImageContents[i]
					total += len(data)
					require.True(t, prepared.Input.Images[i].Valid())
					sourceHash, modelHash := sha256.Sum256(contents[id]), sha256.Sum256(data)
					require.Equal(t, hex.EncodeToString(sourceHash[:]), prepared.SourceContentSHA256[i])
					require.Equal(t, hex.EncodeToString(modelHash[:]), prepared.Input.Images[i].ContentSHA256)
					require.NotEqual(t, prepared.SourceContentSHA256[i], prepared.Input.Images[i].ContentSHA256)
					require.Less(t, len(data), len(contents[id]))
				}
				require.LessOrEqual(t, total, aicapability.MaximumChatImageBytes)
				repeated, err := materials.PrepareProductImagePlanning(t.Context(), request, in)
				require.NoError(t, err)
				require.Equal(t, prepared, repeated)

				// Bind an original-only change even if its model copy is identical.
				contents[ids[0]] = planningPNGWithComment(saved[ids[0]], size, "changed")
				changed, err := materials.PrepareProductImagePlanning(t.Context(), request, in)
				require.NoError(t, err)
				require.Equal(t, prepared.Input.ImageContents[0], changed.Input.ImageContents[0])
				require.NotEqual(t, prepared.Input.Images[0].SelectionDigest, changed.Input.Images[0].SelectionDigest)
				require.NotEqual(t, prepared.SourceContentSHA256[0], changed.SourceContentSHA256[0])
			})
		}
	})

	reads = nil
	foreign := in
	foreign.OrganizationID = "foreign"
	_, err = materials.PrepareProductImagePlanning(t.Context(), request, foreign)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	require.Empty(t, reads)
	delete(contents, "original-7")
	rejected, err := materials.PrepareProductImagePlanning(t.Context(), request, in)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	require.Equal(t, ids, reads)
	require.Empty(t, rejected.Input.Images)

	reads = nil
	for len(originals) <= aicapability.MaximumProductPlanningImages {
		originals = append(originals, asset.SourceImage{ID: fmt.Sprintf("extra-%d", len(originals))})
	}
	_, err = materials.PrepareProductImagePlanning(t.Context(), request, in)
	require.ErrorIs(t, err, imageagent.ErrValidation)
	require.Empty(t, reads)
}

// Add an ancillary chunk without changing any source pixels.
func planningPNGWithComment(origin []byte, size int, comment string) []byte {
	const iendSize, chunkOverhead = 12, 12
	payload := make([]byte, size-len(origin)-chunkOverhead)
	copy(payload, "fixture\x00"+comment)
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(payload)))
	chunk = append(chunk, "tEXt"...)
	chunk = append(chunk, payload...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return bytes.Join([][]byte{origin[:len(origin)-iendSize], chunk, origin[len(origin)-iendSize:]}, nil)
}
