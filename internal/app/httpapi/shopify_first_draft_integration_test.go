package httpapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const firstDraftApp = "gid://shopify/App/812"

type firstShopifyDraftFixture struct {
	apps               *storeapp.OfficialApplicationRegistry
	iamURL             string
	access             *storeapp.OfficialProductAccess
	execution          listingapp.OfficialShopifyExecutionStore
	binding            storecenter.ProductMerchantBinding
	provider           *firstShopifyDraftTransport
	scope              collection.Scope
	service            firstDraftServiceState
	operationAuthority listingapp.OperationExecutionAuthorization
}

type firstDraftAuthority struct{ scope collection.Scope }

func (a firstDraftAuthority) AuthorizeStoreMember(_ context.Context, org string) (storecenter.StoreMemberAccess, error) {
	if org != a.scope.OrganizationID {
		return storecenter.StoreMemberAccess{}, storecenter.ErrNotFound
	}
	return storecenter.StoreMemberAccess{OrganizationID: org, ActorID: a.scope.ActorID, MemberID: a.scope.MemberID, CanWrite: true, Administrator: true}, nil
}

func (a firstDraftAuthority) AuthorizeProductExecution(ctx context.Context, subject storecenter.ProductExecutionSubject) (storecenter.ProductExecutionAuthorization, error) {
	access, err := a.AuthorizeStoreMember(ctx, subject.OrganizationID)
	return storecenter.ProductExecutionAuthorization{
		Access: access, Allowed: err == nil && subject.ActorID == access.ActorID && subject.MemberID == access.MemberID,
	}, err
}

func installFirstShopifyDraftSchema(t *testing.T, ctx context.Context, db *gorm.DB) {
	t.Helper()
	pool, err := db.DB()
	require.NoError(t, err)
	tx, err := pool.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	require.NoError(t, storecenter.InstallCurrentSchemaTx(ctx, tx))
	require.NoError(t, storecenter.InstallShopifySchemaTx(ctx, tx))
	require.NoError(t, storecenter.InstallShopifyLifecycleSchemaTx(ctx, tx))
	require.NoError(t, tx.Commit())
}

func newFirstShopifyDraftFixture(t *testing.T, ctx context.Context, db *gorm.DB, scope collection.Scope, naturallyExpired bool) *firstShopifyDraftFixture {
	t.Helper()
	authority := firstDraftAuthority{scope}
	repo, err := storecenter.NewMemberScopedStoreRepository(db, authority)
	require.NoError(t, err)
	repo = repo.WithShopifyLifecycle(true)
	provider := &firstShopifyDraftTransport{
		domain: "first-draft-" + strings.ToLower(scope.OrganizationID) + ".myshopify.com",
		shop:   "gid://shopify/Shop/19", installation: "gid://shopify/AppInstallation/27", product: "gid://shopify/Product/55",
	}
	provider.confirmed = naturallyExpired && strings.HasSuffix(t.Name(), "/inventory-confirmed/0")
	provider.inventory = provider.confirmed || naturallyExpired && strings.HasSuffix(t.Name(), "/inventory/0")
	if continuousDraftBrowser(t) {
		provider.inventory = true
		provider.expectedQuantity = 100
	}
	if naturallyExpired {
		provider.shop, provider.installation, provider.product = "gid://shopify/Shop/20", "gid://shopify/AppInstallation/28", "gid://shopify/Product/56"
	}
	client := &http.Client{Transport: provider}
	const secret = "synthetic-shopify-secret"
	oauth, err := wire.NewOAuthClient(client, "fixture-client", secret, "https://workbench.example/api/shopify/callback")
	require.NoError(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	issuer, err := wire.NewAppTokenIssuer(client, "fixture-client", "fixture-signing-key", key)
	require.NoError(t, err)
	protection, err := wire.NewPairingProtection("fixture-pairing-key", []byte(strings.Repeat("k", 32)))
	require.NoError(t, err)
	apps, err := storeapp.WithShopifyApplication(nil, storeapp.ShopifyApplication{
		AppID: firstDraftApp, InstallURL: "https://apps.shopify.com/fixture",
		OAuth: oauth, Issuer: issuer, Admin: wire.NewDevelopmentAdminClient(client), Protection: protection,
		StartedInstallation: true, LifecycleNotifications: true,
	})
	require.NoError(t, err)
	connections, err := apps.ShopifyConnections(repo)
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Microsecond)
	store, err := storecenter.NewStore(storecenter.CreateStoreInput{
		ID: uuid.NewString(), OrganizationID: scope.OrganizationID, ActorSubject: scope.ActorID,
		Name: "Isolated Shopify", Platform: "shopify", Region: "US", CreateIdempotencyKey: uuid.NewString(), OccurredAt: now,
	})
	require.NoError(t, err)
	store, _, err = repo.CreateOrReplay(ctx, scope.OrganizationID, store)
	require.NoError(t, err)
	browser, state := strings.Repeat("b", 43), strings.Repeat("s", 43)
	signed := func(params url.Values) string {
		params.Set("shop", provider.domain)
		params.Set("timestamp", strconv.FormatInt(time.Now().Unix(), 10))
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(params.Encode()))
		params.Set("hmac", hex.EncodeToString(mac.Sum(nil)))
		return params.Encode()
	}
	command := storecenter.OfficialConnectionCommand{
		OrganizationID: scope.OrganizationID, StoreID: store.ID(), AttemptID: uuid.NewString(), ExpectedStoreVersion: store.Version(),
	}
	var paired storecenter.ShopifyBinding
	if provider.inventory {
		c := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID})
		_, err = connections.BeginInventory(c, command, browser, state, "inventory")
		require.NoError(t, err)
		key := storecenter.ShopifyPairingKey{OrganizationID: scope.OrganizationID, StoreID: command.StoreID, AttemptID: command.AttemptID}
		authURL, e := connections.Launch(c, key, browser, state, signed(url.Values{}))
		require.NoError(t, e)
		require.Contains(t, authURL, "read_locations")
		require.NotContains(t, authURL, "write_inventory")
		_, _, err = connections.Stage(c, key, browser, state, signed(url.Values{"state": {state}, "code": {"fixture-code"}}))
		require.NoError(t, err)
		_, err = connections.Confirm(c, key, browser, "")
		require.Error(t, err)
		paired, err = connections.Confirm(c, key, browser, state)
	} else {
		_, err = connections.BeginStartedInstallation(ctx, command.AttemptID, browser, state, signed(url.Values{}))
		require.NoError(t, err)
		_, err = connections.StageStartedInstallation(ctx, command.AttemptID, browser, state, signed(url.Values{"state": {state}, "code": {"fixture-code"}}))
		require.NoError(t, err)
		paired, err = connections.ConfirmStartedInstallation(ctx, command, browser)
	}
	require.NoError(t, err)
	store, err = repo.Get(ctx, scope.OrganizationID, store.ID())
	require.NoError(t, err)
	require.Equal(t, storecenter.ServiceStatusPendingActivation, store.ServiceStatus())
	require.Nil(t, store.ServiceExpiresAt())
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	iam := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"pagination":{"totalResult":"1"},"authorizations":[{"id":%q,"project":{"id":"project"},"organization":{"id":%q},"user":{"id":%q},"state":"STATE_ACTIVE","roles":[{"key":"listingkit_admin"}]}]}`,
			scope.MemberID, scope.OrganizationID, scope.ActorID)
	}))
	t.Cleanup(iam.Close)
	productAuthority := listingapp.OrganizationExecutionAuthorizer{Client: zitadel.NewAuthorizationClient(iam.URL, iam.Client()),
		ServiceToken: func(context.Context) (string, error) { return "isolated-shopify-iam", nil }, ProjectID: "project", Permissions: permissions}
	access, err := storeapp.NewOfficialProductAccess(repo, productAuthority, apps)
	require.NoError(t, err)
	execution := listingapp.OfficialShopifyExecutionStore{Access: access}
	_, err = execution.Binding(ctx, scope, store.ID(), storecenter.ProductPurposePublish)
	require.ErrorIs(t, err, storeapp.ErrProductAccessChanged, "ordinary paid operations still need an active service period")
	writes, _, _ := provider.outcome()
	require.Zero(t, writes)
	binding, err := execution.ShopifyTargetBinding(ctx, scope, store.ID())
	require.NoError(t, err)
	require.True(t, binding.ServiceExpiresAt.IsZero())
	require.Equal(t, paired.ShopKey, binding.Shopify.ShopKey)
	for _, purpose := range []string{storecenter.ProductPurposeRules, storecenter.ProductPurposeStatus, storecenter.ProductPurposeShopifyChannel} {
		_, err = execution.Binding(ctx, scope, store.ID(), purpose)
		require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
	}
	change := db.Exec("UPDATE workbench_stores SET service_status='suspended' WHERE id=? AND organization_id=?", store.ID(), scope.OrganizationID)
	require.NoError(t, change.Error)
	require.EqualValues(t, 1, change.RowsAffected)
	_, err = execution.Binding(ctx, scope, store.ID(), storecenter.ProductPurposeShopifyDraftWrite)
	require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)

	if naturallyExpired {
		// The stored status remains active when an existing service term lapses.
		change = db.Exec("UPDATE workbench_stores SET service_status='active', service_started_at=?, service_expires_at=? WHERE id=? AND organization_id=?",
			now.Add(-48*time.Hour), now.Add(-24*time.Hour), store.ID(), scope.OrganizationID)
	} else {
		change = db.Exec("UPDATE workbench_stores SET service_status='pending_activation' WHERE id=? AND organization_id=?", store.ID(), scope.OrganizationID)
	}
	require.NoError(t, change.Error)
	require.EqualValues(t, 1, change.RowsAffected)
	binding, err = execution.ShopifyTargetBinding(ctx, scope, store.ID())
	require.NoError(t, err)
	if naturallyExpired {
		require.Equal(t, now.Add(-24*time.Hour), binding.ServiceExpiresAt)
		_, err = execution.Binding(ctx, scope, store.ID(), storecenter.ProductPurposePublish)
		require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
	}
	service := readFirstDraftService(t, db, scope.OrganizationID, store.ID())
	_, err = execution.ShopifyTargetBinding(ctx, scope, uuid.NewString())
	require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
	return &firstShopifyDraftFixture{apps: apps, iamURL: iam.URL, access: access, execution: execution, binding: binding, provider: provider, scope: scope, service: service,
		operationAuthority: listingapp.OperationExecutionAuthorization{OrganizationExecutionAuthorizer: productAuthority, Stores: repo}}
}

type firstShopifyDraftTransport struct {
	onDefinitionCheck                   func()
	confirmed                           bool
	drift                               bool
	inventory                           bool
	domain, shop, installation, product string
	mu                                  sync.Mutex
	writes, lookups, statusReads        int
	expectedQuantity, inventoryReads    int
	source                              string
	input                               firstShopifyDraftInput
}

type firstShopifyDraftInput struct {
	Title, DescriptionHTML, Status string
	Metafields                     []struct{ Value string }
	Files                          []struct{ OriginalSource string }
	Variants                       []struct {
		SKU, Price          string
		File                *struct{ OriginalSource string }
		InventoryItem       struct{ Tracked bool }
		InventoryQuantities []struct {
			LocationID, Name string
			Quantity         *int
		}
	}
}

func (f *firstShopifyDraftTransport) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statusReads
}

func (f *firstShopifyDraftTransport) outcome() (int, int, firstShopifyDraftInput) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writes, f.lookups, f.input
}

func (f *firstShopifyDraftTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Scheme != "https" || r.URL.Host != f.domain {
		return nil, errors.New("unexpected synthetic Shopify host")
	}
	reply := func(body string) (*http.Response, error) {
		if f.inventory {
			body = strings.ReplaceAll(body, `"write_products"`, `"write_products,read_locations,read_inventory"`)
			body = strings.ReplaceAll(body, `{"handle":"write_products,read_locations,read_inventory"}`, `{"handle":"write_products"},{"handle":"read_locations"},{"handle":"read_inventory"}`)
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	switch r.URL.Path {
	case "/admin/oauth/access_token":
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		switch {
		case r.Form.Get("code") == "fixture-code":
			return reply(`{"access_token":"owner-token","expires_in":3600,"scope":"write_products","associated_user_scope":"write_products","associated_user":{"account_owner":true}}`)
		case r.Form.Get("grant_type") == "client_credentials" && r.Form.Get("client_assertion") != "":
			return reply(`{"access_token":"app-token","scope":"write_products","expires_in":3600}`)
		}
	case "/admin/api/2026-10/graphql.json":
		var body struct {
			Query     string
			Variables struct {
				Input      json.RawMessage
				ID         string
				Identifier struct{ CustomID struct{ Value string } }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		token := r.Header.Get("X-Shopify-Access-Token")
		if strings.Contains(body.Query, "currentAppInstallation") && (token == "owner-token" || token == "app-token") {
			return reply(`{"data":{"shop":{"id":"` + f.shop + `","myshopifyDomain":"` + f.domain + `","currencyCode":"USD","plan":{"partnerDevelopment":true}},"currentAppInstallation":{"id":"` + f.installation + `","app":{"id":"` + firstDraftApp + `"},"accessScopes":[{"handle":"write_products"}]}}}`)
		}
		if token != "app-token" {
			return nil, errors.New("unexpected synthetic Shopify token")
		}
		switch {
		case f.inventory && strings.Contains(body.Query, "locations("):
			return reply(`{"data":{"locations":{"pageInfo":{"hasNextPage":false},"nodes":[` + inventorySiteJSON + `]}}}`)
		case f.inventory && strings.Contains(body.Query, "location(id:"):
			return reply(`{"data":{"location":` + inventorySiteJSON + `}}`)
		case strings.Contains(body.Query, "metafieldDefinition"):
			if f.onDefinitionCheck != nil {
				f.onDefinitionCheck()
			}
			return reply(`{"data":{"metafieldDefinition":{"type":{"name":"single_line_text_field"},"capabilities":{"uniqueValues":{"enabled":true}},"access":{"storefront":"NONE"}}}}`)
		case strings.Contains(body.Query, "productSet"):
			f.writes++
			if err := json.Unmarshal(body.Variables.Input, &f.input); err != nil {
				return nil, err
			}
			if f.writes != 1 || f.input.Status != "DRAFT" || len(f.input.Metafields) != 1 {
				return nil, errors.New("expected one DRAFT mutation with a source key")
			}
			f.source = f.input.Metafields[0].Value
			if f.inventory {
				if len(f.input.Variants) != 1 || !f.input.Variants[0].InventoryItem.Tracked || len(f.input.Variants[0].InventoryQuantities) != 1 {
					return nil, errors.New("missing initial inventory")
				}
				q := f.input.Variants[0].InventoryQuantities[0]
				if q.LocationID != fixtureLocation.ID || q.Quantity == nil || *q.Quantity != f.expectedQuantity || q.Name != "available" {
					return nil, errors.New("wrong initial location or quantity")
				}
			}
			if f.confirmed && !f.inventory {
				return reply(fmt.Sprintf(`{"data":{"productSet":{"userErrors":[],"product":{"id":%q,"status":"DRAFT","metafield":{"value":%q},"media":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}}`, f.product, f.source))
			}
			if f.confirmed {
				return reply(fmt.Sprintf(`{"data":{"productSet":{"userErrors":[],"product":{"id":%q,"status":"DRAFT","metafield":{"value":%q},"media":{"pageInfo":{"hasNextPage":false},"nodes":[]},"variants":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/ProductVariant/23","sku":%q,"selectedOptions":[{"name":"Title","value":"Default Title"}],"inventoryItem":{"id":"gid://shopify/InventoryItem/21"}}]}}}}}`, f.product, f.source, f.input.Variants[0].SKU))
			}
			return nil, io.ErrUnexpectedEOF // Shopify has accepted the draft, but its reply was lost.
		case strings.Contains(body.Query, "productByIdentifier"):
			f.lookups++
			if f.source == "" || body.Variables.Identifier.CustomID.Value != f.source {
				return nil, errors.New("readback did not use the original Shopify source key")
			}
			return reply(fmt.Sprintf(`{"data":{"productByIdentifier":{"id":%q,"status":"DRAFT","metafield":{"value":%q},"media":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`, f.product, f.source))
		case f.inventory && strings.Contains(body.Query, "query InitialInventory"):
			f.inventoryReads++
			n := f.expectedQuantity
			if f.drift {
				n++
			}
			return reply(fmt.Sprintf(`{"data":{"product":{"id":%q,"status":"DRAFT","metafield":{"value":%q},"variants":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/ProductVariant/23","sku":%q,"selectedOptions":[{"name":"Title","value":"Default Title"}],"inventoryPolicy":"DENY","inventoryItem":{"id":"gid://shopify/InventoryItem/21","tracked":true,"inventoryLevel":{"isActive":true,"location":{"id":"gid://shopify/Location/72"},"quantities":[{"name":"available","quantity":%d}]}}}]}}}}`, f.product, f.source, f.input.Variants[0].SKU, n))
		case strings.Contains(body.Query, "ReadKnownShopifyProduct"):
			f.statusReads++
			if f.source == "" || body.Variables.ID != f.product {
				return nil, errors.New("wrong product for retained draft status")
			}
			return reply(fmt.Sprintf(`{"data":{"product":{"id":%q,"status":"DRAFT","media":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`, f.product))
		}
	}
	return nil, fmt.Errorf("unexpected synthetic Shopify request: %s", r.URL.Path)
}

type firstDraftServiceState struct {
	ServiceStatus                      string
	ServiceStartedAt, ServiceExpiresAt *time.Time
}

func readFirstDraftService(t *testing.T, db *gorm.DB, org, store string) firstDraftServiceState {
	t.Helper()
	var state firstDraftServiceState
	result := db.Raw(`SELECT service_status,service_started_at,service_expires_at FROM workbench_stores WHERE organization_id=? AND id=?`, org, store).Scan(&state)
	require.NoError(t, result.Error)
	require.EqualValues(t, 1, result.RowsAffected)
	return state
}

type firstDraftUsageSnapshot struct {
	Resources                                           string
	Operations, Events, Reservations, ServiceOperations int
}

func firstDraftUsage(t *testing.T, db *gorm.DB, org string) firstDraftUsageSnapshot {
	t.Helper()
	var snapshot firstDraftUsageSnapshot
	require.NoError(t, db.Raw(`SELECT
		(SELECT COALESCE(jsonb_agg(to_jsonb(b) ORDER BY b.resource_type)::text,'[]')
			FROM saas_organization_resource_buckets b WHERE organization_id=?) AS resources,
		(SELECT count(*) FROM saas_organization_resource_operations WHERE organization_id=?) AS operations,
		(SELECT count(*) FROM saas_organization_resource_events WHERE organization_id=?) AS events,
		(SELECT count(*) FROM saas_organization_resource_reservations WHERE organization_id=?) AS reservations,
		(SELECT count(*) FROM workbench_store_service_operations WHERE organization_id=?) AS service_operations`,
		org, org, org, org, org).Scan(&snapshot).Error)
	return snapshot
}

func (f *titleToShopifyFixture) firstDraftUsageBeforeListing(t *testing.T) firstDraftUsageSnapshot {
	t.Helper()
	org := f.shop.firstDraft.scope.OrganizationID
	require.NoError(t, f.ownerDB.Exec(`INSERT INTO saas_organization_resource_buckets
		(organization_id,resource_type,quantity_unit,available,allocated,reserved,consumed,created_at,updated_at)
		VALUES (?,'store_renewal_period','',1,0,0,0,now(),now())`, org).Error)
	before := firstDraftUsage(t, f.ownerDB, org)
	require.Contains(t, before.Resources, "ai_point")
	require.Contains(t, before.Resources, "store_renewal_period")
	require.Zero(t, before.ServiceOperations)
	return before
}

type secondShopifyDraftFixture struct {
	listing *titleToShopifyFixture
	server  *httptest.Server
}

type firstDraftHTTPResult struct {
	planID, commandKey, statusPath string
	view                           listingapp.PublicationView
}

func (f *firstShopifyDraftFixture) request(t *testing.T, server *httptest.Server) func(string, string, string, any, int) []byte {
	t.Helper()
	return func(method, path, key string, input any, wantStatus int) []byte {
		t.Helper()
		var body []byte
		if input != nil {
			var err error
			body, err = json.Marshal(input)
			require.NoError(t, err)
		}
		status, response, err := acquisitionHTTPRequest(server, method, path, f.scope.ActorID, f.scope.OrganizationID, key, string(body))
		require.NoError(t, err)
		require.Equal(t, wantStatus, status, "%s %s: %s", method, path, response)
		return response
	}
}

func (f *titleToShopifyFixture) checkTwoShopifyDrafts(t *testing.T, server *httptest.Server,
	plan preparation.UploadPlanInput, rules record.TargetInput, title string, skus, prices []string, before firstDraftUsageSnapshot) {
	t.Helper()
	second := f.secondDraft.listing
	secondServer := f.secondDraft.server
	secondOrg := second.shop.firstDraft.scope.OrganizationID
	require.NoError(t, f.ownerDB.Exec(`INSERT INTO saas_organization_resource_buckets
		(organization_id,resource_type,quantity_unit,available,allocated,reserved,consumed,created_at,updated_at)
		VALUES (?,'ai_point','ai-micropoint-v1',3,0,0,0,now(),now())`, secondOrg).Error)
	secondBefore := second.firstDraftUsageBeforeListing(t)
	const secondTitle, secondSKU, secondPrice = "Isolated second merchant kettle", "SECOND-KETTLE", "25.00"
	secondPlan, secondRules := second.prepareOriginalShopifyProduct(t, secondServer, secondTitle, secondSKU, secondPrice)
	require.NotEqual(t, plan.StoreID, secondPlan.StoreID)
	require.NotEqual(t, f.shop.firstDraft.binding.Shopify.ShopKey, second.shop.firstDraft.binding.Shopify.ShopKey)

	firstCall, secondCall := f.shop.firstDraft.request(t, server), second.shop.firstDraft.request(t, secondServer)
	plansPath := listinghttp.ListingBasePath + "/upload-plans"
	rulesPath := listinghttp.ListingBasePath + "/target-rules"
	foreignShop := rules
	foreignShop.StoreID = secondPlan.StoreID
	firstCall(http.MethodPost, rulesPath, "", foreignShop, http.StatusForbidden)
	foreignShop = secondRules
	foreignShop.StoreID = plan.StoreID
	foreignShop.Shopify = &shopify.Input{Prices: []string{}}
	secondCall(http.MethodPost, rulesPath, "", foreignShop, http.StatusForbidden)

	first := f.checkFirstShopifyDraft(t, server, plan, rules, title, skus, prices, before)
	other := second.checkFirstShopifyDraft(t, secondServer, secondPlan, secondRules, secondTitle, []string{secondSKU}, []string{secondPrice}, secondBefore)
	require.NotEqual(t, first.view.Shopify.ID, other.view.Shopify.ID)
	require.NotEqual(t, first.view.ReceiptID, other.view.ReceiptID)
	for _, cross := range []struct {
		call    func(string, string, string, any, int) []byte
		foreign firstDraftHTTPResult
	}{{firstCall, other}, {secondCall, first}} {
		cross.call(http.MethodGet, plansPath+"/"+cross.foreign.planID+"/commands/"+cross.foreign.commandKey, "", nil, http.StatusNotFound)
		cross.call(http.MethodGet, cross.foreign.statusPath+"/"+cross.foreign.view.ReceiptID, "", nil, http.StatusNotFound)
	}
	f.checkDraftAfterServiceChangeAndRevocation(t, server, rules, first, before)
	second.checkDraftAfterServiceChangeAndRevocation(t, secondServer, secondRules, other, secondBefore)
}

func (f *titleToShopifyFixture) prepareOriginalShopifyProduct(t *testing.T, server *httptest.Server, title, sku, price string) (preparation.UploadPlanInput, record.TargetInput) {
	t.Helper()
	call := f.shop.firstDraft.request(t, server)
	product := collection.OwnProduct{Title: title, Images: []string{}, Variants: []collection.OwnVariant{
		{SourceID: sku, Title: title, SKU: sku, Currency: "CNY", Price: 18},
	}}
	var saved collection.Receipt
	require.NoError(t, json.Unmarshal(call(http.MethodPost, collectionhttp.BasePath+"/commands", uuid.NewString(),
		collection.Mutation{Action: "create_product", Product: &product}, http.StatusOK), &saved))
	var batch collection.Batch
	require.NoError(t, json.Unmarshal(call(http.MethodGet, collectionhttp.BasePath+"/batches/"+saved.BatchID, "", nil, http.StatusOK), &batch))
	var transfer preparation.TransferReceipt
	require.NoError(t, json.Unmarshal(call(http.MethodPost, listinghttp.ListingBasePath+"/transfer", uuid.NewString(),
		preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{saved.ItemID}}, http.StatusOK), &transfer))
	var sources collection.Page[preparation.SourceItem]
	require.NoError(t, json.Unmarshal(call(http.MethodGet, listinghttp.ListingBasePath+"/"+transfer.Preparation.ID+"/sources",
		"", nil, http.StatusOK), &sources))
	require.Len(t, sources.Items, 1)
	source := sources.Items[0]
	require.Equal(t, saved.ItemID, source.CollectionItemID)
	rules := record.TargetInput{SourceID: source.ID, StoreID: f.shop.binding.StoreID, EffectiveVersion: source.Source.Version,
		Shopify: &shopify.Input{Currency: "USD", Prices: []string{price}}}
	if f.shop.firstDraft.provider.inventory {
		query := rules
		query.Shopify = &shopify.Input{InventoryLocations: true, Prices: []string{}}
		var choices listingapp.TargetRules
		require.NoError(t, json.Unmarshal(call(http.MethodPost, listinghttp.ListingBasePath+"/target-rules", "", query, http.StatusOK), &choices))
		require.NotNil(t, choices.Shopify.Locations)
		require.Len(t, *choices.Shopify.Locations, 1)
		require.Nil(t, choices.Shopify.Stock[0].Declared)
		zero := 0
		rules.Shopify.InitialInventory = &shopify.InitialInventoryInput{Version: 1, LocationID: fixtureLocation.ID, LocationHash: (*choices.Shopify.Locations)[0].Hash, Rows: []shopify.InventoryQuantity{{SourceID: choices.Shopify.Stock[0].SourceID, Quantity: &zero}}}
	}
	var target record.TargetReceipt
	require.NoError(t, json.Unmarshal(call(http.MethodPost, listinghttp.ListingBasePath+"/targets", uuid.NewString(), rules, http.StatusOK), &target))
	require.NotEmpty(t, target.Record.ID)
	plan := preparation.UploadPlanInput{PreparationID: transfer.Preparation.ID, ExpectedRevision: transfer.Preparation.Revision,
		StoreID: rules.StoreID, SourceIDs: []string{source.ID}, Rule: "standard", PublicationMode: "platform_draft"}
	return plan, rules
}

func (f *titleToShopifyFixture) confirmShopifyPlan(t *testing.T, server *httptest.Server, plan preparation.UploadPlanInput) (string, string, listingapp.OperationExecution) {
	t.Helper()
	fixture := f.shop.firstDraft
	call := fixture.request(t, server)
	err := fixture.operationAuthority.AuthorizeOperationExecution(f.ctx, preparation.Operation{
		Owner: fixture.scope, Input: preparation.OperationInput{
			PreparationID: plan.PreparationID, ExpectedRevision: plan.ExpectedRevision, Action: preparation.OperationUpload,
			StoreID: plan.StoreID, SourceIDs: plan.SourceIDs,
		},
	})
	require.ErrorIs(t, err, collection.ErrForbidden, "a bare upload operation is not a confirmed single-item Shopify plan")
	var created preparation.UploadPlanReceipt
	plansPath := listinghttp.ListingBasePath + "/upload-plans"
	require.NoError(t, json.Unmarshal(call(http.MethodPost, plansPath, uuid.NewString(), plan, http.StatusOK), &created))
	planID := created.Plan.ID
	require.NotEmpty(t, planID)
	advance := preparation.UploadPlanContinueInput{ExpectedRevision: 1, SourceIDs: plan.SourceIDs}
	var preview preparation.UploadPlanPreview
	previewPath := plansPath + "/" + planID + "/preview"
	require.NoError(t, json.Unmarshal(call(http.MethodPost, previewPath, "", advance, http.StatusOK), &preview))
	require.NotEmpty(t, preview.Hash)
	writes, _, _ := fixture.provider.outcome()
	require.Zero(t, writes)
	advance.PreviewHash = preview.Hash
	if fixture.provider.inventory {
		advance.InitialInventoryHash = preview.Items[0].Facts.ShopifyConfirmation.InitialInventoryHash
		require.NotEmpty(t, advance.InitialInventoryHash)
	}
	key := uuid.NewString()
	body, err := json.Marshal(advance)
	require.NoError(t, err)
	type confirmation struct {
		status int
		body   []byte
		err    error
	}
	confirmed := make(chan confirmation, 2)
	for range 2 {
		go func() {
			status, response, err := acquisitionHTTPRequest(server, http.MethodPost, plansPath+"/"+planID+"/continue",
				fixture.scope.ActorID, fixture.scope.OrganizationID, key, string(body))
			confirmed <- confirmation{status, response, err}
		}()
	}
	var confirmations [2]preparation.UploadPlanAdvanceReceipt
	for i := range confirmations {
		result := <-confirmed
		require.NoError(t, result.err)
		require.Equal(t, http.StatusOK, result.status, string(result.body))
		require.NoError(t, json.Unmarshal(result.body, &confirmations[i]))
	}
	var original preparation.UploadPlanAdvanceReceipt
	require.NoError(t, json.Unmarshal(call(http.MethodGet, plansPath+"/"+planID+"/commands/"+key, "", nil, http.StatusOK), &original))
	require.Len(t, original.OperationIDs, 1)
	for _, confirmation := range confirmations {
		require.Equal(t, planID, confirmation.PlanID)
		require.Equal(t, original.OperationIDs, confirmation.OperationIDs)
	}
	return planID, key, listingapp.OperationExecution{
		OrganizationID: fixture.scope.OrganizationID, OperationID: original.OperationIDs[0],
	}
}

func (f *titleToShopifyFixture) checkFirstShopifyDraft(t *testing.T, server *httptest.Server, plan preparation.UploadPlanInput, rules record.TargetInput, title string, skus, prices []string, before firstDraftUsageSnapshot) firstDraftHTTPResult {
	t.Helper()
	fixture := f.shop.firstDraft
	call := fixture.request(t, server)
	planID, key, command := f.confirmShopifyPlan(t, server, plan)
	processed, err := f.worker.Process(f.ctx, command, plan.SourceIDs[0])
	require.NoError(t, err)
	if fixture.provider.confirmed {
		require.Equal(t, preparation.ItemSucceeded, processed.Status, processed.Note)
	} else {
		require.Equal(t, preparation.ItemUnknown, processed.Status, processed.Note)
	}

	var after, refreshed listingapp.PublicationView
	statusPath := listinghttp.ListingBasePath + "/sources/" + plan.SourceIDs[0] + "/publications/" + plan.StoreID + "/status"
	require.NoError(t, json.Unmarshal(call(http.MethodGet, statusPath, "", nil, http.StatusOK), &after))
	require.NotNil(t, after.Shopify)
	require.Equal(t, fixture.provider.product, after.Shopify.ID)
	require.Equal(t, "DRAFT", after.Shopify.Status)
	require.Equal(t, "https://"+fixture.provider.domain+"/admin/products/"+strings.TrimPrefix(fixture.provider.product, "gid://shopify/Product/"), after.ShopifyAdminURL)
	require.NotEmpty(t, after.ReceiptID)
	if fixture.provider.confirmed {
		require.Equal(t, processed.ResultReference, after.ReceiptID)
	} else {
		require.Equal(t, processed.ResultReference, after.ShopifyAttemptID)
	}
	require.NoError(t, json.Unmarshal(call(http.MethodGet, statusPath+"/"+after.ReceiptID, "", nil, http.StatusOK), &refreshed))
	if fixture.provider.inventory {
		require.NotNil(t, refreshed.ShopifyInventory)
		require.Equal(t, fixture.provider.confirmed, refreshed.ShopifyInventory.Anchored)
		require.Equal(t, fixture.provider.confirmed, refreshed.ShopifyInventory.Verified)
		row := refreshed.ShopifyInventory.Rows[0]
		require.NotNil(t, row.Available, "current quantities remain visible even without original identities")
		require.Zero(t, *row.Available)
		require.Equal(t, fixture.provider.confirmed, row.Matches)
		if fixture.provider.confirmed {
			fixture.provider.mu.Lock()
			fixture.provider.drift = true
			fixture.provider.mu.Unlock()
			var changed listingapp.PublicationView
			reply := call(http.MethodGet, statusPath+"/"+after.ReceiptID, "", nil, http.StatusOK)
			require.NotContains(t, string(reply), "InventoryItem/")
			require.NoError(t, json.Unmarshal(reply, &changed))
			require.NotNil(t, changed.ShopifyInventory)
			require.False(t, changed.ShopifyInventory.Verified)
			require.Equal(t, 1, *changed.ShopifyInventory.Rows[0].Available)
		}
		require.Equal(t, 0, refreshed.ShopifyInventory.Rows[0].Expected)
	}
	require.Equal(t, after.Shopify, refreshed.Shopify)
	require.NotNil(t, refreshed.ShopifyStatus)
	require.Equal(t, after.Shopify.ID, refreshed.ShopifyStatus.ID)
	require.Equal(t, "DRAFT", refreshed.ShopifyStatus.Status)
	require.Equal(t, after.ReceiptID, refreshed.ReceiptID)
	require.Equal(t, after.RecordID, refreshed.RecordID)
	require.Equal(t, after.StoreID, refreshed.StoreID)
	require.Equal(t, after.ShopifyAdminURL, refreshed.ShopifyAdminURL)
	require.Zero(t, f.shop.activates)
	require.Zero(t, f.shop.publishes)
	writes, lookups, sent := fixture.provider.outcome()
	require.Equal(t, 1, writes)
	if fixture.provider.confirmed {
		require.Zero(t, lookups)
	} else {
		require.Equal(t, 1, lookups)
	}
	require.Equal(t, title, sent.Title)
	require.Len(t, sent.Variants, len(skus))
	for i, variant := range sent.Variants {
		require.Equal(t, skus[i], variant.SKU)
		require.Equal(t, prices[i], variant.Price)
	}
	require.Equal(t, before, firstDraftUsage(t, f.ownerDB, fixture.scope.OrganizationID))

	require.Equal(t, fixture.service, readFirstDraftService(t, f.ownerDB, fixture.scope.OrganizationID, plan.StoreID))

	return firstDraftHTTPResult{planID: planID, commandKey: key, statusPath: statusPath, view: after}
}

func (f *titleToShopifyFixture) checkDraftAfterServiceChangeAndRevocation(t *testing.T, server *httptest.Server,
	rules record.TargetInput, result firstDraftHTTPResult, before firstDraftUsageSnapshot) {
	t.Helper()
	fixture := f.shop.firstDraft
	call := fixture.request(t, server)
	storeID := rules.StoreID
	// A changed Store version cannot turn the original result into a new send.
	changed := f.ownerDB.Exec(`UPDATE workbench_stores SET service_status='active',service_started_at=now(),
		service_expires_at=now()+interval '30 days',version=version+1 WHERE organization_id=? AND id=?`,
		fixture.scope.OrganizationID, storeID)
	require.NoError(t, changed.Error)
	require.EqualValues(t, 1, changed.RowsAffected)
	var afterServiceChange listingapp.PublicationView
	require.NoError(t, json.Unmarshal(call(http.MethodGet, result.statusPath+"/"+result.view.ReceiptID, "", nil, http.StatusOK), &afterServiceChange))
	require.Equal(t, result.view.Shopify, afterServiceChange.Shopify)
	require.Equal(t, result.view.ReceiptID, afterServiceChange.ReceiptID)
	currentBinding, err := fixture.execution.ShopifyTargetBinding(f.ctx, fixture.scope, storeID)
	require.NoError(t, err)
	require.Equal(t, fixture.binding.StoreVersion+1, currentBinding.StoreVersion)

	revoked := f.ownerDB.Exec(`UPDATE workbench_store_shopify_authorizations SET revoked_at=now() WHERE organization_id=? AND shop_key=? AND generation=?`,
		fixture.scope.OrganizationID, fixture.binding.Shopify.ShopKey, fixture.binding.ConnectionRevision)
	require.NoError(t, revoked.Error)
	require.EqualValues(t, 1, revoked.RowsAffected)
	_, err = fixture.execution.VerifyDraftWrite(f.ctx, fixture.scope, currentBinding)
	require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
	rulesBody, err := json.Marshal(rules)
	require.NoError(t, err)
	status, denied, err := acquisitionHTTPRequest(server, http.MethodPost, listinghttp.ListingBasePath+"/target-rules",
		fixture.scope.ActorID, fixture.scope.OrganizationID, "", string(rulesBody))
	require.NoError(t, err)
	require.GreaterOrEqual(t, status, http.StatusBadRequest, string(denied))
	require.Less(t, status, http.StatusInternalServerError, string(denied))
	writes, _, _ := fixture.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, before, firstDraftUsage(t, f.ownerDB, fixture.scope.OrganizationID))
}

const inventorySiteJSON = `{"id":"gid://shopify/Location/72","name":"Second site","address":{"city":"London"},"isActive":true,"isFulfillmentService":false,"fulfillsOnlineOrders":true}`
