package httpapi

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/listingoperation/testkit"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/stretchr/testify/require"
)

// Lose only the first acknowledgement, after Temporal accepted the workflow.
// Leave the worker offline until Chat has recovered the same run.
type draftWorkflowRecovery struct {
	client *testkit.Server
	runs   []string
}

func startDraftWorkflowRecovery(t *testing.T, fixture *titleToShopifyFixture) *draftWorkflowRecovery {
	t.Helper()
	c := testkit.Start(t)
	r := &draftWorkflowRecovery{client: c}
	fixture.listing.Execution.Starter = r
	return r
}

func startChatDraftWorker(t *testing.T, c *testkit.Server, f *titleToShopifyFixture) {
	t.Helper()
	f.worker.Creator = f.listing.Targets
	c.StartWorker(t, &f.worker)

}

func continuousDraftBrowser(t *testing.T) bool {
	return strings.Contains(t.Name(), "/to-draft/browser/continuous/")
}

func firstConfirmDraftBrowser(t *testing.T) bool {
	return strings.Contains(t.Name(), "/to-draft/browser/first-confirm")
}

func checkChatDraftBrowser(t *testing.T, backend string, f *titleToShopifyFixture, chat *aiWorkbenchApplication, media productsourcing.SourceMedia, conversation string) {
	t.Helper()
	c := testkit.Start(t)
	f.listing.Execution.Starter = c
	startChatDraftWorker(t, c, f)
	model := mountProposalFixture(t, chat, f, media)
	var before, after int64
	require.NoError(t, f.ownerDB.Table("product_collection_items").Count(&before).Error)
	mode, claims := "manual", 1
	if continuousDraftBrowser(t) {
		mode, claims = "continuous", 3
	} else if firstConfirmDraftBrowser(t) {
		mode = "first-confirm"
		if strings.Contains(t.Name(), "/first-confirm-recovery/") {
			mode = "first-confirm-recovery"
		}
	}
	runOwnIntakeBrowser(t, backend, "OWN_INTAKE_CHAT_ID="+conversation, "OWN_INTAKE_CHAT_STORE="+f.shop.binding.StoreID, "OWN_INTAKE_CHAT_MODE="+mode, "OWN_INTAKE_STORE_VERSION="+strconv.FormatInt(f.shop.binding.StoreVersion, 10))
	require.NoError(t, f.ownerDB.Table("product_collection_items").Count(&after).Error)
	require.Equal(t, before+1, after)
	require.Equal(t, claims, model.runner.sends)
	sent := requireOneChatDraft(t, f)
	if continuousDraftBrowser(t) {
		require.True(t, sent.Variants[0].InventoryItem.Tracked)
		require.Len(t, sent.Variants[0].InventoryQuantities, 1)
		require.Equal(t, 100, *sent.Variants[0].InventoryQuantities[0].Quantity)
		provider := f.shop.firstDraft.provider
		provider.mu.Lock()
		defer provider.mu.Unlock()
		require.GreaterOrEqual(t, provider.inventoryReads, 2)
	} else {
		require.Empty(t, sent.Variants[0].InventoryQuantities)
		require.Equal(t, 2, f.shop.firstDraft.provider.readCount())
	}
}

func requireOneChatDraft(t *testing.T, f *titleToShopifyFixture) firstShopifyDraftInput {
	t.Helper()
	writes, lookups, sent := f.shop.firstDraft.provider.outcome()
	require.Equal(t, 1, writes)
	require.Zero(t, lookups)
	require.Equal(t, "DRAFT", sent.Status)
	require.Equal(t, "Cotton tray", sent.Title)
	require.Equal(t, "<p>Tray with raised rim</p>", sent.DescriptionHTML)
	require.Len(t, sent.Files, 3)
	require.Len(t, sent.Variants, 1)
	if continuousDraftBrowser(t) {
		require.True(t, strings.HasPrefix(sent.Variants[0].SKU, "SM-"))
		require.Equal(t, "24.99", sent.Variants[0].Price)
	} else {
		require.Equal(t, "TRAY-01", sent.Variants[0].SKU)
		require.Equal(t, "9.90", sent.Variants[0].Price)
	}
	require.NotNil(t, sent.Variants[0].File)
	require.Equal(t, sent.Files[2].OriginalSource, sent.Variants[0].File.OriginalSource)
	require.Zero(t, f.shop.activates)
	require.Zero(t, f.shop.publishes)
	return sent
}

func (r *draftWorkflowRecovery) Ensure(ctx context.Context, org, id string) error {
	if err := r.client.Ensure(ctx, org, id); err != nil {
		return err
	}
	runID, err := r.client.RunID(ctx, preparation.WorkflowID(org, id))
	if err != nil {
		return err
	}
	r.runs = append(r.runs, runID)
	if len(r.runs) == 1 {
		return preparation.ErrUnknown
	}
	return nil
}

func (r *draftWorkflowRecovery) finish(t *testing.T, f *titleToShopifyFixture, execution listingapp.OperationExecution, source string) preparation.OperationItem {
	t.Helper()
	require.Len(t, r.runs, 2)
	require.NotEmpty(t, r.runs[0])
	require.Equal(t, r.runs[0], r.runs[1])
	writes, _, _ := f.shop.firstDraft.provider.outcome()
	require.Zero(t, writes)
	startChatDraftWorker(t, r.client, f)
	ctx, cancel := context.WithTimeout(f.ctx, 35*time.Second)
	defer cancel()
	id := preparation.WorkflowID(execution.OrganizationID, execution.OperationID)
	require.NoError(t, r.client.Wait(ctx, id, r.runs[0]))
	op, err := f.worker.Repository.ReadExecutionOperation(ctx, execution.OrganizationID, execution.OperationID)
	require.NoError(t, err)
	require.Equal(t, preparation.OperationCompleted, op.Status)
	items, err := f.worker.Repository.ListOperationItems(ctx, op.Owner, op.ID, preparation.Query{Limit: 2})
	require.NoError(t, err)
	require.Len(t, items.Items, 1)
	require.Equal(t, source, items.Items[0].SourceID)
	return items.Items[0]
}
