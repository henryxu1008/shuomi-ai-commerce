package httpapi

import (
	"context"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/listingoperation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.temporal.io/sdk/client"
)

// Pin the same dev server as deployments/docker/chain1-acceptance. A private
// instance is essential because the listing worker consumes a fixed task queue.
func isolatedDraftTemporal(t *testing.T) client.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	const image = "temporalio/temporal@sha256:cf86707827fac99e4d1c4a47dc11b105382d796199c7bd41fb3213fb0471628e"
	const port = "7233/tcp"
	server, err := testcontainers.Run(ctx, image,
		testcontainers.WithCmd("server", "start-dev", "--headless", "--ip", "0.0.0.0"),
		testcontainers.WithExposedPorts(port),
		testcontainers.WithHostConfigModifier(func(c *container.HostConfig) {
			c.PortBindings = network.PortMap{network.MustParsePort(port): {{HostIP: netip.MustParseAddr("127.0.0.1")}}}
		}),
		testcontainers.WithWaitStrategy(wait.ForExec([]string{"temporal", "operator", "cluster", "health"})))
	testcontainers.CleanupContainer(t, server)
	require.NoError(t, err)
	address, err := server.PortEndpoint(ctx, port, "")
	require.NoError(t, err)
	c, err := client.DialContext(ctx, client.Options{HostPort: address})
	require.NoError(t, err)
	t.Cleanup(c.Close)
	return c
}

// Lose only the first acknowledgement, after Temporal accepted the workflow.
// Leave the worker offline until Chat has recovered the same run.
type draftWorkflowRecovery struct {
	starter listingoperation.TemporalOperationStarter
	client  client.Client
	runs    []string
}

func startDraftWorkflowRecovery(t *testing.T, fixture *titleToShopifyFixture) *draftWorkflowRecovery {
	t.Helper()
	c := isolatedDraftTemporal(t)
	r := &draftWorkflowRecovery{client: c, starter: listingoperation.TemporalOperationStarter{Client: c}}
	fixture.listing.Execution.Starter = r
	return r
}

func startChatDraftWorker(t *testing.T, c client.Client, f *titleToShopifyFixture) {
	t.Helper()
	f.worker.Creator = f.listing.Targets
	worker, err := listingoperation.NewListingWorker(c, &f.worker)
	require.NoError(t, err)
	require.NoError(t, worker.Start())
	t.Cleanup(worker.Stop)
}

func continuousDraftBrowser(t *testing.T) bool {
	return strings.Contains(t.Name(), "/to-draft/browser/continuous/")
}

func checkChatDraftBrowser(t *testing.T, backend string, f *titleToShopifyFixture, chat *aiWorkbenchApplication, media productsourcing.SourceMedia, conversation string) {
	t.Helper()
	c := isolatedDraftTemporal(t)
	f.listing.Execution.Starter = listingoperation.TemporalOperationStarter{Client: c}
	startChatDraftWorker(t, c, f)
	model := mountProposalFixture(t, chat, f, media)
	var before, after int64
	require.NoError(t, f.ownerDB.Table("product_collection_items").Count(&before).Error)
	mode, claims := "manual", 1
	if continuousDraftBrowser(t) {
		mode, claims = "continuous", 3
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
	if err := r.starter.Ensure(ctx, org, id); err != nil {
		return err
	}
	d, err := r.client.DescribeWorkflowExecution(ctx, preparation.WorkflowID(org, id), "")
	if err != nil {
		return err
	}
	r.runs = append(r.runs, d.GetWorkflowExecutionInfo().GetExecution().GetRunId())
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
	require.NoError(t, r.client.GetWorkflow(ctx, id, r.runs[0]).Get(ctx, nil))
	op, err := f.worker.Repository.ReadExecutionOperation(ctx, execution.OrganizationID, execution.OperationID)
	require.NoError(t, err)
	require.Equal(t, preparation.OperationCompleted, op.Status)
	items, err := f.worker.Repository.ListOperationItems(ctx, op.Owner, op.ID, preparation.Query{Limit: 2})
	require.NoError(t, err)
	require.Len(t, items.Items, 1)
	require.Equal(t, source, items.Items[0].SourceID)
	return items.Items[0]
}
