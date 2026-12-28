package httpapi

import (
	"context"
	"fmt"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/agentcustomization"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	sheinmodel "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/model"
	temugoods "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/goods"
	temumodel "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/model"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/gorm"
)

func TestSupplyProductAgentDurableExecutionUsesRealOwners(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if os.Getenv("ISSUE398_TEST_DSN") == "" {
		container, err := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("issue398_owner"), tcpostgres.WithUsername("issue398_owner"), tcpostgres.WithPassword("isolated-supply-agent"), tcpostgres.BasicWaitStrategies())
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })
		port, err := container.MappedPort(ctx, "5432/tcp")
		require.NoError(t, err)
		t.Setenv("ISSUE398_TEST_DSN", fmt.Sprintf("host=127.0.0.1 port=%s user=issue398_owner password=isolated-supply-agent sslmode=disable", port.Port()))
	}
	for _, mode := range []string{"supply canonical", "supply member replaced", "supply reactivated", "supply first reconstruction", "supply private draft quality", "supply content"} {
		t.Run(mode, func(t *testing.T) { testProductAgentOwners(t, mode) })
	}
}

type listingAgentFixtureRules struct {
	merchant storecenter.ProductMerchantBinding
}

type listingNativeDraftRules struct{ listingAgentFixtureRules }

func (r listingNativeDraftRules) ReadTemuTargetRules(_ context.Context, scope collection.Scope, storeID string, selection temumodel.RuleSelection) (storecenter.ProductMerchantBinding, temugoods.RuleSnapshot, error) {
	if scope.OrganizationID != r.merchant.OrganizationID || storeID != r.merchant.StoreID {
		return storecenter.ProductMerchantBinding{}, temugoods.RuleSnapshot{}, record.ErrForbidden
	}
	return r.merchant, temugoods.RuleSnapshot{Mode: string(r.merchant.MerchantMode), Selection: selection, SpecificationRevision: "current-fixture-rules", ObservedAt: time.Now().UTC()}, nil
}
func (listingAgentUnusedProbe) ProbeTemu(context.Context, asset.ApprovedAsset, int64, int64, string) (temugoods.ImageObservation, error) {
	return temugoods.ImageObservation{}, record.ErrNotReady
}

func (r listingAgentFixtureRules) StageMerchantCurrent(ctx context.Context, scope collection.Scope, expected storecenter.ProductMerchantBinding) bool {
	got, err := r.ReadTargetMerchant(ctx, scope, expected.StoreID)
	return err == nil && expected == got
}
func (r listingAgentFixtureRules) ReadTargetMerchant(_ context.Context, scope collection.Scope, storeID string) (storecenter.ProductMerchantBinding, error) {
	if r.merchant.OrganizationID != scope.OrganizationID || r.merchant.StoreID != storeID {
		return storecenter.ProductMerchantBinding{}, record.ErrForbidden
	}
	return r.merchant, nil
}

// This controlled owner fixture supplies fixed Store rules above; production
// OperationExecutionAuthorization checks the actual Store repository.
type supplyFixtureOperationAuthority struct {
	listingapp.OrganizationExecutionAuthorizer
}

func (a supplyFixtureOperationAuthority) AuthorizeOperationExecution(ctx context.Context, op preparation.Operation) error {
	if op.Input.Action == preparation.OperationOptimize {
		_, err := a.ResolveAgentExecution(ctx, op.Owner)
		return err
	}
	return nil
}

type listingStageMerchant struct {
	listingapp.RulesMerchant
	binding storecenter.ProductMerchantBinding
}

func (r listingStageMerchant) Binding() storecenter.ProductMerchantBinding { return r.binding }
func (r listingAgentFixtureRules) RulesMerchant(context.Context, collection.Scope, string, *storecenter.ProductMerchantBinding) (listingapp.RulesMerchant, error) {
	return listingStageMerchant{binding: r.merchant}, nil
}

func (r listingAgentFixtureRules) ReadTargetRules(context.Context, collection.Scope, string, goods.OfficialDraftInput) (storecenter.ProductMerchantBinding, goods.OfficialRuleSnapshot, error) {
	return r.merchant, goods.OfficialRuleSnapshot{ApplicationMode: sheinmodel.ModeSelfOperated}, nil
}

type listingAgentUnusedProbe struct{}

func (listingAgentUnusedProbe) Probe(context.Context, asset.ApprovedAsset, int) (goods.OfficialImageObservation, error) {
	panic("this fixture selects no images")
}

func testSupplyAgentOwners(t *testing.T, mode string, f *acquisitionHTTPFixture, acquisition acquisitionResultDTO, a *productAgentApplication, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, calls *atomic.Int32) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	scope := collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
	actor := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Minute)})
	actor, err := (productReviewCapabilityBinder{}).Bind(actor, "Bearer admin")
	require.NoError(t, err)
	live := &productReviewLiveOrganizationAccess{resolver: deps.organizationResolver, now: time.Now}
	collectionAuth, err := collection.NewContextAuthorizer(live, permissions)
	require.NoError(t, err)
	require.NoError(t, collectionstore.InstallSchema(f.owner))
	for _, install := range []func(*gorm.DB) error{prepstore.InstallSchema, recordstore.InstallSchema, prepstore.InstallOperationSchema, prepstore.InstallUploadPlanSchema, submissionstore.InstallSchema, officialstore.InstallOfficialSchema} {
		require.NoError(t, install(f.owner))
	}
	collectionRepo, err := collectionstore.NewRepository(ctx, f.owner, func(*gorm.DB) (collectionstore.OwnPublisher, error) { return nil, collection.ErrUnavailable })
	require.NoError(t, err)
	receipts, err := productsourcing.NewPublishedAcquisitionReader(ctx, f.owner, live, permissions)
	require.NoError(t, err)
	collections, err := collection.NewService(collectionRepo, collectionAuth, receipts)
	require.NoError(t, err)
	batch, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_batch", Name: "供应链智能体组合验证"})
	require.NoError(t, err)
	_, err = collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "add_acquisition", BatchID: batch.BatchID, SourceOperationID: acquisition.OperationID})
	require.NoError(t, err)
	prepAuth, err := preparation.NewContextAuthorizer(live, permissions)
	require.NoError(t, err)
	prepRepo, err := prepstore.NewRepository(ctx, f.owner)
	require.NoError(t, err)
	preparations, err := preparation.NewService(prepRepo, collections, prepAuth)
	require.NoError(t, err)
	transferred, err := preparations.Transfer(actor, uuid.NewString(), preparation.TransferInput{BatchID: batch.BatchID, ExpectedRevision: 2})
	require.NoError(t, err)
	page, err := preparations.ListSources(actor, transferred.Preparation.ID, collection.Query{Limit: 100})
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	var replaced atomic.Bool
	iam := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		member := scope.MemberID
		if replaced.Load() {
			member = "replacement-member"
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"pagination":{"totalResult":"1"},"authorizations":[{"id":%q,"project":{"id":"project"},"organization":{"id":"B"},"user":{"id":"admin"},"state":"STATE_ACTIVE","roles":[{"key":"listingkit_admin"}]}]}`, member)
	}))
	defer iam.Close()
	authority := listingapp.OrganizationExecutionAuthorizer{Client: zitadel.NewAuthorizationClient(iam.URL, iam.Client()), ServiceToken: func(context.Context) (string, error) { return "isolated-iam", nil }, ProjectID: "project", Permissions: permissions}
	snapshots, err := catalogstore.NewBoundedSnapshotReader(f.owner, record.MaxPayloadBytes)
	require.NoError(t, err)
	selector, err := preparation.NewSourceSelector(preparations, collections, prepRepo, snapshots)
	require.NoError(t, err)
	selector, err = selector.WithExecution(authority, collection.ExecutionOwnerAuthority{Authorization: authority})
	require.NoError(t, err)
	operationsRepo, err := prepstore.NewOperationRepository(ctx, f.owner)
	require.NoError(t, err)
	operations, err := preparation.NewOperationService(preparations, collections, operationsRepo)
	require.NoError(t, err)
	operations, err = operations.WithExecution(supplyFixtureOperationAuthority{authority})
	require.NoError(t, err)
	records, err := recordstore.NewRepository(ctx, f.owner)
	require.NoError(t, err)
	core, err := buildProductReviewCore(f.owner, deps.organizationResolver.(*workbenchcontext.Resolver), permissions)
	require.NoError(t, err)
	effective := listingapp.EffectiveProductReader{Reviews: core.store, Snapshots: snapshots}
	assets, err := assetstore.NewBoundedApprovedInventoryReader(f.owner, record.MaxPayloadBytes)
	require.NoError(t, err)
	storeID := uuid.NewString()
	rules := listingAgentFixtureRules{storecenter.ProductMerchantBinding{OrganizationID: scope.OrganizationID, StoreID: storeID, Site: "shein-us", StoreVersion: 1, ConnectionRevision: 1, ApplicationID: "app-a", ApplicationType: storecenter.ApplicationSelfOperated, ApplicationRevision: "v1:self_operated", SupplierIdentityHash: collection.Digest("fixture-merchant"), ServiceExpiresAt: time.Now().UTC().Add(time.Hour)}}
	var targetRules record.TargetRuleReader = rules
	var imageReader record.TargetImageReader = listingAgentUnusedProbe{}
	if strings.HasPrefix(mode, "supply materials") {
		targetRules = materialsOwnerFixtureRules{rules}
	}
	if strings.Contains(mode, " qualified") {
		targetRules = materialsQualifiedFixtureRules{rules}
		imageReader = materialsQualifiedImageProbe{}
		installMaterialsQualifiedAssets(t, f, acquisition.ProductKey)
	}
	targets, err := record.NewTargetService(record.TargetDependencies{Sources: selector, ExecutionSources: selector, ExecutionAuthorization: authority, Products: effective, Assets: assets, Rules: targetRules, Records: records, Images: imageReader, Authorizer: prepAuth})
	require.NoError(t, err)
	var target record.TargetReceipt
	if mode != "supply first reconstruction" {
		input := record.TargetInput{SourceID: page.Items[0].ID, StoreID: storeID, EffectiveVersion: 1}
		if strings.Contains(mode, " qualified") {
			input.Draft = materialsQualifiedDraft()
		}
		target, err = targets.Create(actor, uuid.NewString(), input)
		require.NoError(t, err)
	}
	app := &listingapp.Application{Preparations: preparations, Authorization: prepAuth, PublicationStores: rules, TargetMerchants: rules, StageProjection: listingapp.ReviewProjection{Facts: stageFacts{prepRepo}, Reviews: core.store}, Sources: selector, Operations: operations, Records: records, Rules: targetRules, Products: effective, Execution: listingapp.OperationApplication{}}
	app.Execution.Repository = operationsRepo
	if strings.HasPrefix(mode, "supply materials") {
		app.Targets, app.Assets = targets, assets
		testMaterialsNativeOwners(t, strings.TrimPrefix(mode, "supply materials "), a, app, target, actor, deps, calls, f.owner)
		return
	}
	var draftBefore d.DraftSnapshot
	if mode == "supply private draft quality" {
		t.Run("TEMU qualified private draft inspection through original owners", func(t *testing.T) {
			for _, merchantMode := range []storecenter.OfficialMerchantMode{storecenter.MerchantLocal, storecenter.MerchantFullyManaged, storecenter.MerchantSemiManaged} {
				binding := rules.merchant
				binding.Platform, binding.MerchantMode, binding.Site, binding.IdentityPartition, binding.RegionID = storecenter.PlatformTemu, merchantMode, "temu-supplier", storecenter.PartitionCN, 0
				binding.StoreID = uuid.NewString()
				binding.ApplicationType = ""
				binding.ApplicationRevision = "v1:temu:CN:manual_token:6:r1"
				binding.CredentialExpiresAt = time.Now().Add(time.Hour)
				binding.VerificationRevision = "official-fixture-v1"
				binding.ScopesHash = collection.Digest("native fixture scopes")
				input := temugoods.DraftInput{Mode: string(merchantMode), Supplier: &temumodel.SupplierGoods{Name: "Native saved title"}}
				if merchantMode == storecenter.MerchantLocal {
					binding.IdentityPartition, binding.Site, binding.RegionID, binding.ApplicationRevision = storecenter.PartitionUS, "temu-local", 211, "v1:temu:US:manual_token:1:r1"
					input.Supplier = nil
					input.Local = &temumodel.LocalGoodsV2{Basic: temumodel.LocalGoodsBasic{Name: "Native saved title"}}
				}
				nativeRules := listingNativeDraftRules{listingAgentFixtureRules{binding}}
				nativeTargets, e := record.NewTargetService(record.TargetDependencies{Sources: selector, ExecutionSources: selector, ExecutionAuthorization: authority, Products: effective, Assets: assets, Rules: rules, TemuRules: nativeRules, TemuImages: listingAgentUnusedProbe{}, Records: records, Images: listingAgentUnusedProbe{}, Authorizer: prepAuth})
				require.NoError(t, e)
				nativeTarget, e := nativeTargets.Create(actor, uuid.NewString(), record.TargetInput{SourceID: page.Items[0].ID, StoreID: binding.StoreID, EffectiveVersion: 1, Temu: &input})
				require.NoError(t, e)
				nativeApp := *app
				nativeApp.Targets = nativeTargets
				nativeApp.TargetMerchants = nativeRules
				nativeApp.PublicationReceipts, e = officialstore.NewOfficialRepository(ctx, f.owner)
				require.NoError(t, e)
				snapshot, e := (listingDraftInspector{&nativeApp}).Inspect(actor, d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, d.DraftSelection{RecordID: nativeTarget.Record.ID, ExpectedRevision: 1}, false)
				require.NoError(t, e)
				require.Equal(t, "temu", snapshot.Platform)
				require.Equal(t, binding.Site, snapshot.Site)
				require.Equal(t, "Native saved title", snapshot.Title)
				require.False(t, snapshot.ReadyForUpload)
				require.False(t, snapshot.OfflineTrial)
				require.Len(t, snapshot.Issues, len(nativeTarget.Record.Temu.Issues))
				require.Equal(t, collection.Digest(nativeTarget.Record), snapshot.RecordHash)
				current, e := (listingDraftInspector{&nativeApp}).Inspect(actor, d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, d.DraftSelection{RecordID: nativeTarget.Record.ID, ExpectedRevision: 1}, true)
				require.NoError(t, e)
				require.Equal(t, snapshot, current)
				_, e = (listingDraftInspector{&nativeApp}).Inspect(ctx, d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, d.DraftSelection{RecordID: nativeTarget.Record.ID, ExpectedRevision: 1}, true)
				require.ErrorIs(t, e, d.ErrForbidden)

			}
		})
		t.Run("native read assembly without title execution", func(t *testing.T) {
			require.NoError(t, f.owner.Exec("ALTER TABLE product_title_operations RENAME TO private_draft_test_title_operations").Error)
			require.NoError(t, acquisitionstore.GrantRuntimePermissions(ctx, f.owner, acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true}))
			readCore, e := buildNativeDraftReadCore(ctx, f.db, deps, permissions, nil, acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true})
			require.NoError(t, f.owner.Exec("ALTER TABLE private_draft_test_title_operations RENAME TO product_title_operations").Error)
			require.NoError(t, e, "read-only draft assembly must not require title execution tables")
			saved, e := readCore.app.ReadTarget(actor, page.Items[0].ID, storeID)
			require.NoError(t, e)
			require.Equal(t, target.Record.ID, saved.ID)
		})
		app.Targets = targets
		app.PublicationReceipts, err = officialstore.NewOfficialRepository(ctx, f.owner)
		require.NoError(t, err)
		inspector := listingDraftInspector{app}
		draftBefore, err = inspector.Inspect(actor, d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, d.DraftSelection{RecordID: target.Record.ID, ExpectedRevision: target.Record.Revision}, true)
		require.NoError(t, err)
		require.Equal(t, collection.Digest(target.Record), draftBefore.RecordHash)
		require.Len(t, draftBefore.Issues, len(target.Record.Result.Issues))
		require.False(t, draftBefore.ReadyForUpload)
		// The existing publication read port excludes a confirmed current record.
		receipts := app.PublicationReceipts
		subject, e := submission.ProductSubjectID(target.Record.Source.Source.ProductKey, "shein-us")
		require.NoError(t, e)
		attempt, e := uuid.NewV7()
		require.NoError(t, e)
		published := submission.OfficialReceipt{ID: attempt.String(), Owner: scope, Kind: "publish", RecordID: target.Record.ID, ProductKey: target.Record.Source.Source.ProductKey, Target: submission.ExecutionTarget{Platform: "shein", StoreID: storeID, SubjectID: subject}, IntentKey: uuid.NewString(), PayloadFingerprint: collection.Digest("payload"), ResponseHash: collection.Digest("response"), Binding: rules.merchant, Product: sheinmodel.PublishResult{SPUName: "fixture-spu", SKCs: []sheinmodel.PublishedSKC{{SKCName: "fixture-skc", SKUs: []sheinmodel.PublishedSKU{{SKUCode: "fixture-sku", SupplierSKU: "supplier-sku"}}}}}, ObservedAt: time.Now().UTC()}
		require.NoError(t, submission.ValidateOfficialReceipt(published))
		app.PublicationReceipts = privateUploadedReceipt{OfficialReceiptRepository: receipts, value: published}
		_, err = inspector.Inspect(actor, d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, d.DraftSelection{RecordID: target.Record.ID, ExpectedRevision: 1}, true)
		require.ErrorIs(t, err, d.ErrRevision)
		history, e := inspector.Inspect(actor, d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, d.DraftSelection{RecordID: target.Record.ID, ExpectedRevision: 1}, false)
		require.NoError(t, e)
		require.Equal(t, draftBefore, history)
		app.PublicationReceipts = receipts
		_, err = inspector.Inspect(ctx, d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, d.DraftSelection{RecordID: target.Record.ID, ExpectedRevision: 1}, true)
		require.ErrorIs(t, err, d.ErrForbidden, "no fabricated identity")
		_, err = inspector.Inspect(actor, d.Scope{OrganizationID: scope.OrganizationID, ActorID: "another-member"}, d.DraftSelection{RecordID: target.Record.ID, ExpectedRevision: 1}, true)
		require.ErrorIs(t, err, d.ErrForbidden)
		_, err = inspector.Inspect(actor, d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, d.DraftSelection{RecordID: target.Record.ID, ExpectedRevision: 2}, true)
		require.ErrorIs(t, err, d.ErrRevision)
	}
	bridge, err := connectListingProductAgent(ctx, f.owner, app, a, authority)
	require.NoError(t, err)
	template, err := a.configuration.Execute(actor, agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, Key: uuid.NewString(), AgentID: a.definition.ID, Operation: "create-template", Input: agentconfig.TemplateInput{Name: "SHEIN 标题", TargetPlatform: "shein"}})
	require.NoError(t, err)
	profile, config, choice, err := bridge.titleSelection(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, agentconfig.TemplateRef{TemplateID: template.TemplateID, Revision: "1"})
	require.NoError(t, err)
	options, err := bridge.options(actor, collection.Query{Limit: 100})
	require.NoError(t, err)
	require.Len(t, options.Titles, 1, options.Reason)
	require.Equal(t, profile.ModelID, options.Titles[0].ModelID)
	require.Equal(t, string(aicapability.ModelPlatformPoints), options.Titles[0].BillingMode)
	require.Equal(t, bridge.titleQuote(agent.Scope{OrganizationID: "B", ActorID: "admin"}, profile, config, choice), options.Titles[0].QuoteHash)
	operation, err := operations.Create(actor, uuid.NewString(), preparation.OperationInput{PreparationID: transferred.Preparation.ID, ExpectedRevision: 1, StoreID: storeID, Action: preparation.OperationOptimize, TitleTemplateID: template.TemplateID, TitleTemplateRevision: "1", TitleModeRevision: "0", TitleQuoteHash: bridge.titleQuote(agent.Scope{OrganizationID: "B", ActorID: "admin"}, profile, config, choice)})
	require.NoError(t, err)
	items, err := operations.ListItems(actor, operation.Operation.ID, collection.Query{Limit: 100})
	require.NoError(t, err)
	if mode == "supply private draft quality" {
		inspector := listingDraftInspector{app}
		subject := d.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}
		selected := d.DraftSelection{RecordID: target.Record.ID, ExpectedRevision: 1}
		_, err = inspector.Inspect(actor, subject, selected, true)
		require.ErrorIs(t, err, d.ErrRevision, "pending optimization is not an eligible draft")
		history, e := inspector.Inspect(actor, subject, selected, false)
		require.NoError(t, e)
		require.Equal(t, draftBefore, history)
		_, err = targets.Create(actor, uuid.NewString(), record.TargetInput{SourceID: page.Items[0].ID, StoreID: storeID, EffectiveVersion: 1, ExpectedRevision: 1})
		require.NoError(t, err)
		_, err = inspector.Inspect(actor, subject, selected, true)
		require.ErrorIs(t, err, d.ErrRevision, "new run cannot silently select a newer head")
		history, e = inspector.Inspect(actor, subject, selected, false)
		require.NoError(t, e)
		require.Equal(t, draftBefore, history)
		require.Zero(t, calls.Load(), "draft inspection never invokes the model")
		return
	}
	if mode == "supply first reconstruction" {
		require.Equal(t, preparation.ItemPending, items.Items[0].Status)
		// Simulate a crash after the immutable Create commit but before pinning.
		adaptKey := preparation.ItemCommandID(operation.Operation.ID, page.Items[0].ID, preparation.OperationAdapt)
		created, err := targets.CreateForExecution(ctx, scope, adaptKey, record.TargetInput{SourceID: page.Items[0].ID, StoreID: storeID, EffectiveVersion: 1})
		require.NoError(t, err)
		proof, err := operations.AuthorizeExecution(ctx, "B", operation.Operation.ID)
		require.NoError(t, err)
		_, err = operationsRepo.BeginOperationItem(ctx, proof, page.Items[0].ID)
		require.NoError(t, err)
		// The composite FK rejects moving the original record to another actor.
		require.Error(t, f.owner.Exec("UPDATE listing_target_records SET actor_id='another-actor' WHERE id=?", created.Record.ID).Error)
		otherRules := rules
		otherRules.merchant.StoreID = uuid.NewString()
		otherTargets, err := record.NewTargetService(record.TargetDependencies{Sources: selector, ExecutionSources: selector, ExecutionAuthorization: authority, Products: effective, Assets: assets, Rules: otherRules, Records: records, Images: listingAgentUnusedProbe{}, Authorizer: prepAuth})
		require.NoError(t, err)
		foreign, err := otherTargets.CreateForExecution(ctx, scope, uuid.NewString(), record.TargetInput{SourceID: page.Items[0].ID, StoreID: otherRules.merchant.StoreID, EffectiveVersion: 1})
		require.NoError(t, err)
		proof, err = operations.AuthorizeExecution(ctx, "B", operation.Operation.ID)
		require.NoError(t, err)
		_, err = operationsRepo.BindOperationTarget(ctx, proof, page.Items[0].ID, foreign.Record.ID, foreign.Record.Revision)
		require.ErrorIs(t, err, preparation.ErrConflict)
		activity := listingapp.OperationActivities{Operations: operations, Repository: operationsRepo, Sources: selector, Products: effective, TargetMerchants: rules, Targets: records, Creator: targets, Optimizer: bridge}
		out, err := activity.Process(ctx, listingapp.OperationExecution{OrganizationID: "B", OperationID: operation.Operation.ID}, page.Items[0].ID)
		require.NoError(t, err)
		require.Equal(t, preparation.ItemReview, out.Status)
		require.Equal(t, created.Record.ID, out.RecordID, "restart must reuse the committed original record")
		require.EqualValues(t, 1, out.RecordRevision)
		_, err = activity.Process(ctx, listingapp.OperationExecution{OrganizationID: "B", OperationID: operation.Operation.ID}, page.Items[0].ID)
		require.NoError(t, err)
		require.EqualValues(t, 4, calls.Load(), "same operation cannot invoke the model twice")
		proof, err = operations.AuthorizeExecution(ctx, "B", operation.Operation.ID)
		require.NoError(t, err)
		_, err = operationsRepo.BindOperationTarget(ctx, proof, out.SourceID, uuid.NewString(), out.RecordRevision)
		require.ErrorIs(t, err, preparation.ErrConflict)
		_, err = operationsRepo.BindOperationTarget(ctx, proof, uuid.NewString(), out.RecordID, out.RecordRevision)
		require.Error(t, err)
		facts, err := app.Stages(actor, transferred.Preparation.ID, storeID, "review", collection.Query{Limit: 20}, "")
		require.NoError(t, err)
		require.EqualValues(t, 1, facts.Counts["review"])
		require.NotNil(t, facts.Items[0].Review)
		saved, err := records.ReadTargetRecord(ctx, scope, out.RecordID)
		require.NoError(t, err)
		require.ErrorIs(t, app.StageProjection.RequireUploadReady(ctx, scope, saved), record.ErrNotReady)
		return
	}
	require.Equal(t, target.Record.ID, items.Items[0].RecordID, "optimization must pin the original immutable target before execution")
	key := preparation.ItemCommandID(operation.Operation.ID, page.Items[0].ID, preparation.OperationOptimize)
	if mode == "supply content" {
		content := a.content
		require.NotNil(t, content)
		require.Equal(t, bridge, content.listingExecution)
		_, err = content.configuration.Execute(actor, agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, Key: uuid.NewString(), AgentID: agentconfig.ContentAgentID, Operation: "enable", Absent: true})
		require.NoError(t, err)
		executionCtx := context.WithValue(ctx, listingAgentExecutionKey{}, listingAgentCommand{owner: scope, record: target.Record, input: operation.Operation.Input})
		current, err := bridge.current(executionCtx)
		require.NoError(t, err)
		selection, err := reviewproposal.NewContentSelection("en-US", []string{"title", "description", "selling_points", "seo_keywords"})
		require.NoError(t, err)
		request, err := content.startTextRequest(executionCtx, current.binding, uuid.NewString(), "", "", nil, aicapability.ModelProfile{}, "", "0", selection)
		require.NoError(t, err)
		run, err := content.runtime.Start(executionCtx, request)
		require.NoError(t, err)
		require.Truef(t, agentRunReviewable(run.State), "phase=%s stop=%s steps=%d calls=%d pending=%t",
			run.State.Phase, run.State.StopReason, run.State.Usage.Steps, calls.Load(), run.State.PendingInvocationID != "")
		input := agentReviewInput(current.binding, request.PolicyVersion, run.State.Candidate)
		input.ContentSelection, input.Execution = selection, agentExecutionProvenance(run.State)
		v, err := content.executionReviews.CreateFromCandidate(executionCtx, "agent:"+run.State.RunID, input)
		require.NoError(t, err)
		require.Equal(t, "pending", v.State)
		require.Len(t, v.Content.After, 4)
		require.EqualValues(t, 3, calls.Load())
		replaced.Store(true)
		_, err = content.executionReviews.CreateFromCandidate(executionCtx, "new-after-replacement", input)
		require.Error(t, err)
		require.EqualValues(t, 3, calls.Load(), "background source/mode checks never fabricate a JWT or resend the model")
		_, authenticated := authidentity.AuthenticatedIdentityFromContext(executionCtx)
		require.False(t, authenticated)
		return
	}
	if mode == "supply reactivated" {
		// Change the grant after reading the configuration used to verify the quote.
		var changed atomic.Bool
		var changeErr error
		queries := f.owner.Callback().Query()
		const hook = "test:reactivate-after-title-quote-read"
		require.NoError(t, queries.After("gorm:query").Register(hook, func(tx *gorm.DB) {
			if _, locked := tx.Statement.Clauses["FOR"]; locked || tx.Statement.Table != "organization_agents" || tx.Error != nil || !changed.CompareAndSwap(false, true) {
				return
			}
			changeErr = reactivateAgent(actor, a, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, config.Revision)
		}))
		defer func() { require.NoError(t, queries.Remove(hook)) }()
		id, err := bridge.Optimize(ctx, operation.Operation, items.Items[0], key)
		require.True(t, changed.Load())
		require.NoError(t, changeErr)
		require.ErrorIs(t, err, record.ErrConflict)
		require.Empty(t, id)
		require.Zero(t, calls.Load())
		return
	}
	if mode == "supply member replaced" {
		replaced.Store(true)
		_, err = bridge.Optimize(ctx, operation.Operation, items.Items[0], key)
		require.Error(t, err)
		require.Zero(t, calls.Load(), "a replacement IAM member cannot execute the original command")
		return
	}
	id, err := bridge.Optimize(ctx, operation.Operation, items.Items[0], key)
	require.NoError(t, err)
	require.True(t, collection.ValidID(id))
	proposal, err := core.store.Read(ctx, review.Scope{Org: "B", Actor: "admin"}, id)
	require.NoError(t, err)
	require.Equal(t, "pending", proposal.State)
	require.Equal(t, "Reviewed bottle title", proposal.Title)
	require.Equal(t, acquisition.PublicationID, proposal.BasePublicationID)
	require.EqualValues(t, 4, calls.Load())
	replayed, err := bridge.Optimize(ctx, operation.Operation, items.Items[0], key)
	require.NoError(t, err)
	require.Equal(t, id, replayed)
	require.EqualValues(t, 4, calls.Load(), "same durable command must reuse Agent and Review receipts")
	human, err := review.NewCandidateService(core.reader, core.sourceReader, core.store, permissions)
	require.NoError(t, err)
	human.WithExecutionPolicy(a.resolveTitlePolicy)
	accepted, err := human.Decide(actor, uuid.NewString(), id, review.DecisionInput{Action: "accept", ExpectedRevision: proposal.Revision})
	require.NoError(t, err)
	applied, err := human.Apply(actor, uuid.NewString(), id, review.ApplyInput{ExpectedRevision: accepted.Revision})
	require.NoError(t, err)
	require.EqualValues(t, 2, applied.Receipt.ProductVersion)
	targetTwo, err := targets.Create(actor, uuid.NewString(), record.TargetInput{SourceID: page.Items[0].ID, StoreID: storeID, ExpectedRevision: target.Record.Revision, EffectiveVersion: 2, ApplyReceiptID: id})
	require.NoError(t, err)
	second, err := operations.Create(actor, uuid.NewString(), operation.Operation.Input)
	require.NoError(t, err)
	secondItems, err := operations.ListItems(actor, second.Operation.ID, collection.Query{Limit: 100})
	require.NoError(t, err)
	require.Equal(t, targetTwo.Record.ID, secondItems.Items[0].RecordID)
	secondID, err := bridge.Optimize(ctx, second.Operation, secondItems.Items[0], preparation.ItemCommandID(second.Operation.ID, page.Items[0].ID, preparation.OperationOptimize))
	require.NoError(t, err)
	require.NotEqual(t, id, secondID)
	secondProposal, err := core.store.Read(ctx, review.Scope{Org: "B", Actor: "admin"}, secondID)
	require.NoError(t, err)
	require.EqualValues(t, 2, secondProposal.Input.BaseVersion)
	require.Equal(t, applied.Receipt.PublicationID, secondProposal.BasePublicationID)
	require.Equal(t, "Reconstructed bottle title", secondProposal.Title)
	require.EqualValues(t, 8, calls.Load())
	acceptedTwo, err := human.Decide(actor, uuid.NewString(), secondID, review.DecisionInput{Action: "accept", ExpectedRevision: secondProposal.Revision})
	require.NoError(t, err)
	appliedTwo, err := human.Apply(actor, uuid.NewString(), secondID, review.ApplyInput{ExpectedRevision: acceptedTwo.Revision})
	require.NoError(t, err)
	require.EqualValues(t, 3, appliedTwo.Receipt.ProductVersion)
	selected, err := selector.SelectForExecution(ctx, scope, page.Items[0].ID)
	require.NoError(t, err)
	final, err := effective.ReadEffectiveTargetProduct(ctx, selected, 3, secondID)
	require.NoError(t, err)
	require.Equal(t, "Reconstructed bottle title", final.Snapshot.Title)
	_, err = core.store.ReadAppliedPublication(ctx, review.Scope{Org: "B", Actor: "other-admin", Admin: true}, acquisition.ProductKey, 3, final.PublicationID)
	require.ErrorIs(t, err, review.ErrNotFound, "even administrators cannot widen the lineage owner")
	_, authenticated := authidentity.AuthenticatedIdentityFromContext(ctx)
	require.False(t, authenticated, "worker execution must never fabricate a JWT identity")
}

type privateUploadedReceipt struct {
	submission.OfficialReceiptRepository
	value submission.OfficialReceipt
}

func (r privateUploadedReceipt) FindOfficialTarget(context.Context, string, submission.ExecutionTarget) (submission.OfficialReceipt, error) {
	return r.value, nil
}
