package aiworkbenchpersistence

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

func TestRecordedImageTaskDecodesWithoutChatOrGenerationRun(t *testing.T) {
	const taskID = "11111111-1111-4111-8111-111111111111"
	const sourceID = "22222222-2222-4222-8222-222222222222"
	const key = "33333333-3333-4333-8333-333333333333"
	request := aiworkbench.ImageTaskIntent{
		Version: aiworkbench.ImageTaskIntentVersion, MemberID: "member", Key: key,
		Input: aiworkbench.ImageTaskInput{Source: asset.SourceSelectionRequest{ContextKind: "supply", ItemID: sourceID,
			OriginalPublicationID: "publication", OriginalSnapshotVersion: 2, EffectiveCatalogVersion: 2, TargetPlatform: "product"},
			Basis: asset.DeliveryReuseOriginals, Count: 5},
		ProductKey: "product",
		Plan: asset.DeliveryReusePlan{Requested: 5, Slots: []asset.DeliverySlot{
			{Material: asset.DeliveryMaterial{SourceID: "first"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}},
		}},
	}
	raw, err := json.Marshal(request)
	require.NoError(t, err)
	row := taskRow{ID: taskID, OrganizationID: "org", OwnerUserID: "owner", SourceKind: imageTaskSourceKind,
		Kind: aiworkbench.ImageTaskKind, OperationID: sourceID, ProductKey: "product", TargetPlatform: "product",
		AgentID: "product.image.agent", AgentVersion: "v1.0.0", ConfirmationFingerprint: digest(request.Input),
		ExecutionRequestKey: key, ExecutionRequestDigest: digest(json.RawMessage(raw)), ExecutionRequest: raw,
		ConfigurationSnapshotRef: json.RawMessage("{}"), ContextSnapshotRef: json.RawMessage("{}"),
		CreatedAt: time.Now(),
	}
	task, err := recordedTask(row)
	require.NoError(t, err)
	require.Equal(t, raw, task.ExecutionRequest)
	require.Equal(t, aiworkbench.ImageTaskKind, task.Kind)
	require.Empty(t, task.ConversationID)
	require.Empty(t, task.ScheduledOccurrenceID)

	corrupt := row
	corrupt.ProductKey = "other"
	_, err = recordedTask(corrupt)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	corrupt = row
	corrupt.ProposalID = taskID
	_, err = recordedTask(corrupt)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
}
