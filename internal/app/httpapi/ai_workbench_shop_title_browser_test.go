package httpapi

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	wb "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	productsourcing "github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	z "github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	wctx "github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext/httpapi"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestShopTitleReceiptsBrowser(t *testing.T) {
	if os.Getenv("SHUOMI_TITLE_QA_READY") == "" {
		t.Skip("requires the isolated browser runner")
	}
	x := &shopTitleFixture{}
	x.disconnect.Store(true)
	testProductAgentOwnersWithFixtures(t, "unified adk own content chat qwen daily dynamic budget", nil, nil, &productContentHTTPFixture{shopTitleReceipts: x})
}

type isolatedTitleBridgeGrant struct{ actor, org, member string }

func (g isolatedTitleBridgeGrant) Invalidate(string, string) {}
func (g isolatedTitleBridgeGrant) Load(_ context.Context, _ workbenchcontext.GrantSource, r workbenchcontext.GrantRequest) (workbenchcontext.GrantResult, error) {
	if r.Subject != g.actor {
		return workbenchcontext.GrantResult{}, nil
	}
	return workbenchcontext.GrantResult{Source: workbenchcontext.GrantLive, Grants: []authidentity.OrganizationGrant{{OrganizationID: g.org, OrganizationName: "Isolated QA", AuthorizationID: g.member, ProjectID: "isolated-project", Roles: []string{"listingkit_admin"}}}}, nil
}
func bridgeIsolatedTitleAuthority(t *testing.T, app *aiWorkbenchApplication, root *productAgentApplication, deps routeAuthDependencies, f *acquisitionHTTPFixture, configuration *configstore.Store, modelCalls, planCalls *atomic.Int32) {
	g := isolatedTitleBridgeGrant{os.Getenv("SHUOMI_TITLE_QA_ACTOR"), os.Getenv("SHUOMI_TITLE_QA_ORG"), os.Getenv("SHUOMI_TITLE_QA_MEMBER")}
	store := os.Getenv("SHUOMI_TITLE_QA_STORE")
	require.NoError(t, uuid.Validate(g.actor))
	require.NoError(t, uuid.Validate(g.org))
	require.NoError(t, uuid.Validate(g.member))
	require.NoError(t, uuid.Validate(store))
	issuer := os.Getenv("SHUOMI_TITLE_QA_ISSUER")
	parsedIssuer, e := url.Parse(issuer)
	require.NoError(t, e)
	require.Equal(t, "http", parsedIssuer.Scheme)
	require.Equal(t, "127.0.0.1", parsedIssuer.Hostname())
	require.NotEmpty(t, parsedIssuer.Port())
	require.NoError(t, uuid.Validate(os.Getenv("SHUOMI_TITLE_QA_ID")))
	verifier := z.NewVerifier(z.Config{IssuerURL: issuer, ClientID: os.Getenv("SHUOMI_TITLE_QA_ID"), ClientSecret: os.Getenv("SHUOMI_TITLE_QA_SECRET")})
	resolve := workbenchcontext.NewResolver(g, "isolated-project", "v1", nil)
	deps.workbenchVerifier = verifier
	deps.organizationResolver = resolve
	log := logrus.New()
	log.SetOutput(io.Discard)
	deps.auditRecorder = workbenchcontext.NewStructuredAuditRecorder(log)
	app.agent.resolver = resolve
	root.resolver = resolve
	root.config.AllowedOrganizationIDs = []string{g.org}
	app.allowedOrganizationIDs = []string{g.org}
	app.agent.config.AllowedOrganizationIDs = []string{g.org}
	app.scopes.reader.Store = func(ctx context.Context, s wb.Scope, id string) (wb.StoreScopeFacts, error) {
		if s.ActorID != g.actor || s.OrganizationID != g.org || id != store {
			return wb.StoreScopeFacts{}, wb.ErrNotFound
		}
		if _, e := app.scopeIdentity(ctx, s, authz.PermissionWorkbenchStoreRead); e != nil {
			return wb.StoreScopeFacts{}, e
		}
		return wb.StoreScopeFacts{ID: store, Name: "Isolated Shopify", Platform: "shopify", Region: "US", Version: 1}, nil
	}
	app.scopes.reader.Connection = func(ctx context.Context, s wb.Scope, id string) (wb.StoreConnectionFacts, error) {
		if _, e := app.scopes.reader.Store(ctx, s, id); e != nil {
			return wb.StoreConnectionFacts{}, e
		}
		return wb.StoreConnectionFacts{Connected: true, Version: 1, ObservedAt: "2026-11-14T00:00:00Z"}, nil
	}
	h := wctx.NewHandler()
	h.SetSelfProfileReader(z.NewUserInfoClient(issuer, nil))
	h.SetWorkbenchAuthorizer(deps.authorizer)
	h.SetAIWorkbenchAvailable(true)
	h.SetAIWorkbenchAdmission(func(org string) bool { return org == g.org })
	h.SetAIWorkbenchExecution(wb.ContentTaskKind, nil)
	r := modulecontract.NewRegistry()
	require.NoError(t, wctx.NewModule(h).Register(r))
	ctx := context.Background()
	_, err := configuration.Execute(ctx, agentconfig.Command{Scope: agent.Scope{OrganizationID: g.org, ActorID: g.actor}, Key: uuid.NewString(), AgentID: agentconfig.ContentAgentID, Operation: "enable", Absent: true})
	require.NoError(t, err)
	{
		rr, e := resourceadapter.NewGormRepository(f.owner, resourceadapter.TransactionConfig{})
		require.NoError(t, e)
		grant, e := orgresource.NewPurchasedResourceGrantService(rr, resourceadapter.TrustedCommercialGrantAuthorizer{})
		require.NoError(t, e)
		_, e = grant.GrantPurchasedResource(ctx, orgresource.PurchasedResourceGrantInput{OrganizationID: g.org, OperationID: uuid.NewString(), CommercialOrderID: uuid.NewString(), CommercialOrderItemID: uuid.NewString(), ResourceType: orgresource.ResourceAIPoint, Quantity: 30, Principal: orgresource.Principal{ID: "commercial-billing", Kind: orgresource.PrincipalTrustedCommercial}})
		require.NoError(t, e)
		limit, e := resourceadapter.NewGormMemberLimitRepository(f.owner, resourceadapter.TransactionConfig{})
		require.NoError(t, e)
		_, e = limit.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{UnitVersion: orgresource.AIPointQuantityUnitV1, OrganizationID: g.org, MemberID: g.member, ActorID: g.actor, OperationID: uuid.NewString(), Target: 30_000_000})
		require.NoError(t, e)
	}
	live := &productReviewLiveOrganizationAccess{resolver: resolve, now: time.Now}
	auth, e := collection.NewContextAuthorizer(live, deps.authorizer)
	require.NoError(t, e)
	repo, e := collectionstore.NewRepository(ctx, f.owner, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
		return productsourcing.NewOwnProductWriter(tx, auth)
	})
	require.NoError(t, e)
	published, e := productsourcing.NewPublishedAcquisitionReader(ctx, f.owner, live, deps.authorizer)
	require.NoError(t, e)
	collectionService, e := collection.NewService(repo, auth, published)
	require.NoError(t, e)
	app.agent.ownProducts = collectionService.WithSnapshots(app.agent.snapshots)
	routes := append(r.Routes(), aiWorkbenchRoutes(app)...)
	routes = append(routes, collectionhttp.Routes(collectionService, (productReviewCapabilityBinder{now: time.Now}).Bind)...)
	routes = append(routes, ownContentAgentRoutes(app.agent)...)
	gin := buildCurrentApplicationHTTPServer(routes, deps).Handler
	var guard sync.Mutex
	var reads int
	var hashBefore map[string]string
	var pointBefore any
	var modelBefore, planBefore int32
	var seedCalls int32
	var postRead bool
	bridge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		isReceipt := strings.Contains(r.URL.Path, "/title-receipts")
		isConfirm := r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/confirm")
		guard.Lock()
		defer guard.Unlock()
		if hashBefore != nil && r.Method == "POST" {
			postRead = true
		}
		armed := hashBefore != nil
		if isReceipt && armed {
			reads++
		}
		beforeModel := modelCalls.Load()
		gin.ServeHTTP(w, r)
		if isConfirm && !armed {
			seedCalls = modelCalls.Load() - beforeModel
			hashBefore = shopTitleReadEvidence(t, f.owner)
			pointBefore = snapshotOwnedChannelPointLedger(t, f.owner)
			modelBefore, planBefore = modelCalls.Load(), planCalls.Load()
		}
	}))
	defer bridge.Close()
	actualAgent, ae := configuration.ReadAgent(ctx, agent.Scope{OrganizationID: g.org, ActorID: g.actor}, app.agent.definition.ID)
	actualMode, me := configuration.ReadExecutionMode(ctx, agent.ExecutionIdentity{OrganizationID: g.org, ActorID: g.actor, MemberID: g.member}, app.agent.modeSubject())
	_, ve := app.agent.selectedProfile(ctx, g.org, aicapability.ContentTitle)
	_, be := app.agent.selectedProfile(ctx, "B", aicapability.ContentTitle)
	_, _, re := app.agent.directContentRoute(ctx, g.org, aicapability.ContentTitle)
	onlyFacts := fmt.Sprintf("workflow SQL supports Prepare=%t; random principal agent enabled=%t; default mode=%t; shared route selection fixture-baseline=%t isolated org=%t; exact direct title capacity isolated=%t\n", app.store.CanPrepareDirectContent(ctx), ae == nil && actualAgent.Activation == "ENABLED", me == nil && actualMode.Mode == agent.ModeDefault, be == nil, ve == nil, re == nil)
	require.NoError(t, os.WriteFile(os.Getenv("SHUOMI_TITLE_QA_READY")+".route-check", []byte(onlyFacts), 0600))
	require.NoError(t, os.WriteFile(os.Getenv("SHUOMI_TITLE_QA_READY"), []byte(bridge.Listener.Addr().String()), 0600))
	for i := 0; i < 1500; i++ {
		if _, e := os.Stat(os.Getenv("SHUOMI_TITLE_QA_STOP")); e == nil {
			guard.Lock()
			stable := hashBefore != nil && reflect.DeepEqual(hashBefore, shopTitleReadEvidence(t, f.owner)) && reflect.DeepEqual(pointBefore, snapshotOwnedChannelPointLedger(t, f.owner)) && modelBefore == modelCalls.Load() && planBefore == planCalls.Load() && !postRead
			facts := fmt.Sprintf("controlled synthetic confirm model attempts=%d; post-confirm receipt GETs=%d; unchanged PG/ledger/transport=%t", seedCalls, reads, stable)
			require.NoError(t, os.WriteFile(os.Getenv("SHUOMI_TITLE_QA_READY")+".read-check", []byte(facts), 0600))
			require.EqualValues(t, 1, seedCalls)
			require.GreaterOrEqual(t, reads, 3)
			require.True(t, stable)
			guard.Unlock()

			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	require.Fail(t, "isolated probe deadline")
}
