package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	channelcred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	reportapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/reportcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	skillstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/skill"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/skillauth"
	n "github.com/henryxu1008/shuomi-ai-commerce/internal/notificationcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	rc "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type revocableOwnProductReader struct {
	delegate        ownProductReader
	denied          atomic.Bool
	deniedID        string
	scheduledReads  atomic.Int32
	scheduledDenyAt atomic.Int32
}

func (r *revocableOwnProductReader) ReadItem(ctx context.Context, id string) (collection.ItemDetail, error) {
	if r.denied.Load() && (r.deniedID == "" || r.deniedID == id) {
		return collection.ItemDetail{}, collection.ErrForbidden
	}
	return r.delegate.ReadItem(ctx, id)
}

func (r *revocableOwnProductReader) ReadItemForExecution(ctx context.Context, proof collection.AuthorizedOwner, id string) (collection.ItemDetail, error) {
	if r.denied.Load() && (r.deniedID == "" || r.deniedID == id) {
		return collection.ItemDetail{}, collection.ErrForbidden
	}
	if r.deniedID == id && r.scheduledDenyAt.Load() > 0 && r.scheduledReads.Add(1) >= r.scheduledDenyAt.Load() {
		return collection.ItemDetail{}, collection.ErrForbidden
	}
	reader, ok := r.delegate.(interface {
		ReadItemForExecution(context.Context, collection.AuthorizedOwner, string) (collection.ItemDetail, error)
	})
	if !ok {
		return collection.ItemDetail{}, collection.ErrUnavailable
	}
	return reader.ReadItemForExecution(ctx, proof, id)
}

func TestUnifiedADKOwnTitleDirect(t *testing.T) {
	t.Run("single generation", func(t *testing.T) { testProductAgentOwners(t, "unified adk own content default") })
	t.Run("over task budget", func(t *testing.T) { testProductAgentOwners(t, "unified adk own content default low task budget") })
}

func TestUnifiedADKConsumersUseOriginalOwners(t *testing.T) {
	for _, scenario := range []struct{ name, mode, model string }{
		{"acquisition_title", "observed canonical", ""},
		{"content_full_access", "own content full_access", ""},
		{"scoped_content", "own content chat qwen daily", ""},
		{"description_pilot", "own content chat qwen pilot", ""},
		{"skill_script", "content flow skill script default qwen-source", ""},
		{"listing_materials", "supply materials default candidate-rules", ""},
		{"market_research", "research", ""},
		{"selection", "selection", ""},
		{"shop_diagnosis", "diagnosis", ""},
		{"own_product_intake", "own intake", ""},
		{"single_image_gemini", "image analysis", "gemini"},
		{"single_image_qwen", "image analysis", "qwen"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if scenario.model != "" {
				testProductAgentOwners(t, "unified adk "+scenario.mode, scenario.model)
			} else {
				testProductAgentOwners(t, "unified adk "+scenario.mode)
			}
		})
	}
}

func TestChatContentTasksUseOriginalOwnersForMultipleSources(t *testing.T) {
	for _, mode := range []string{"content flow chat", "own content chat", "own content chat full_access", "full runtime content flow chat", "full runtime own content chat", "full runtime content flow chat mini", "full runtime content flow chat managed-mini", "content flow chat managed-compatible", "own content chat qwen pilot", "own content chat qwen pilot oversize", "own content chat qwen pilot insufficient", "own content chat qwen daily"} {
		t.Run(mode, func(t *testing.T) { testProductAgentOwners(t, mode) })
	}
}

const miniAllocationFixtureGoal = "Prepare a title from the saved Mini allocation facts"

const miniDescriptionGoal = "Prepare a description from the saved Mini allocation facts"

// Exercise the real shared owner with no stand-alone planner. After the
// initial readiness check, only the exact consumer under test is available.
type workbenchScopedPlanningFixture struct {
	*d.SharedModelService
	expected atomic.Value
}

func (f *workbenchScopedPlanningFixture) ReadModelPurpose(ctx context.Context, org string, op aicapability.Operation, purpose string) (d.ModelQualification, string, error) {
	if op == aicapability.OperationAIWorkbenchChatPlan {
		return d.ModelQualification{}, "", d.ErrNeedsConfiguration
	}
	return f.SharedModelService.ReadModelPurpose(ctx, org, op, purpose)
}

func (f *workbenchScopedPlanningFixture) ReadWorkbenchPlanning(ctx context.Context, org, source string) (d.ModelQualification, string, error) {
	if expected, ok := f.expected.Load().(string); ok && source != expected {
		return d.ModelQualification{}, "", d.ErrNeedsConfiguration
	}
	return f.SharedModelService.ReadWorkbenchPlanning(ctx, org, source)
}

func TestOfficialMiniWorkbenchUsesRemainingTextBudget(t *testing.T) {
	t.Run("enterprise description", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat managed-mini mini budget allocation")
	})
	t.Run("platform", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat platform-mini mini budget allocation")
	})
	t.Run("enterprise", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat managed-mini mini budget allocation")
	})
}

func TestOfficialMiniChatTurnSharesBudgetWithSkillDraft(t *testing.T) {
	t.Run("platform", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat platform-mini turn budget")
	})
	t.Run("enterprise", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat managed-mini turn budget")
	})
}

const (
	storeRouteBudgetQuestion = "我有几个店铺"
	storeRoutePointOutput    = int64(32)
)

func TestOfficialMiniStoreRouteUsesSingleRequestBudget(t *testing.T) {
	t.Run("platform", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat platform-mini store route budget")
	})
	t.Run("enterprise", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat managed-mini store route budget")
	})
}

func TestOfficialMiniStandaloneSkillUsesTaskBudget(t *testing.T) {
	t.Run("platform", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat platform-mini standalone skill budget")
	})
	t.Run("enterprise", func(t *testing.T) {
		testProductAgentOwners(t, "full runtime content flow chat managed-mini standalone skill budget")
	})
}

// Uses the existing domain/HTTP fixture, task-owned PostgreSQL and local model;
// no serving instance, real credentials or provider are involved.
type productContentHTTPFixture struct {
	commerceTaskFunds   int64 // initial synthetic wallet and monthly limit in micropoints
	setupPlatformTitle  func(*testing.T, *ProductAgentDependencies, *gorm.DB)
	managedChatProduct  func(*testing.T, *acquisitionHTTPFixture, *aiWorkbenchApplication, *httptest.Server, agent.Binding, *atomic.Int32, *atomic.Int32)
	nativeStartup       func(*testing.T, *acquisitionHTTPFixture, ProductAgentDependencies, AIWorkbenchDependencies)
	retainedStartup     func(*testing.T, *acquisitionHTTPFixture, *productAgentApplication, AIWorkbenchDependencies, *collection.Service, routeAuthDependencies, *authz.ListingKitAuthorizer)
	shopTitleReceipts   *shopTitleFixture
	descriptionStarted  chan struct{}
	descriptionRelease  chan struct{}
	ownTitleWire        chan []byte
	plainReply          bool
	registeredChat      bool
	registeredDirectory func(*qualified.ModelQuery, channelcred.SecretReader, *directoryChoices)
	titleHistory        *titleHistoryFixture
	transport           func(*testing.T, *atomic.Int32) http.RoundTripper
	exercise            func(*testing.T, context.Context, *acquisitionHTTPFixture, *aiWorkbenchApplication, *httptest.Server, *collection.Service, *atomic.Int32, *atomic.Int32)
}

func testChatContentThroughOwners(t *testing.T, f *acquisitionHTTPFixture, m productAgentModule, deps routeAuthDependencies, auth *authz.ListingKitAuthorizer, configuration *configstore.Store, operationID string, calls, sharedPlannerCalls *atomic.Int32, own, automatic, fullRuntime, scheduled, managedCompatible, ownedRuntime, platformRuntime bool, pilotScenario string, kf *consumerKnowledgeFixture, sharedPlanning bool, selectSharedPlanning func(testing.TB, string), miniAllocation, turnBudgetFixture, testStoreBudget, standaloneSkillBudget, chatImageBudgetFixture bool, contentFixture *productContentHTTPFixture) {
	ctx := context.Background()
	a := m.application.content
	qwenDaily := a.config.PlatformChannels != nil && len(a.config.PlatformChannels.BailianTextEvidence) > 0
	qwenEstimate := qwenDaily && a.config.PlatformChannels.BailianTextEvidence[0].TextCapacity.UsesEstimate()
	officialEstimate := a.config.PlatformChannels != nil && len(a.config.PlatformChannels.OpenAITextEvidence) > 0 &&
		a.config.PlatformChannels.OpenAITextEvidence[0].TextCapacity.UsesEstimate()
	miniRuntime := a.config.ContentTextPolicies["B"].Profile.AdapterPolicyVersion == governed.OpenAIMiniTextAdapterPolicy
	require.NotNil(t, a)
	if fullRuntime {
		require.NotNil(t, m.application.runtime)
		require.NotNil(t, m.application.assets)
	} else {
		require.Nil(t, m.application.runtime)
		require.Nil(t, m.application.assets)
	}
	_, err := configuration.Execute(ctx, agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, Key: uuid.NewString(), AgentID: agentconfig.ContentAgentID, Operation: "enable", Absent: true})
	require.NoError(t, err)
	if automatic {
		_, e := configuration.ExecuteMode(ctx, agentconfig.ModeCommand{Identity: agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}, Subject: a.modeSubject(), Key: uuid.NewString(), Mode: agent.ModeFullAccess})
		require.NoError(t, e)
	}
	actor := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: "B", EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: "member-B-admin", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)})
	actor, err = (productReviewCapabilityBinder{}).Bind(actor, "Bearer admin")
	require.NoError(t, err)
	live := &productReviewLiveOrganizationAccess{resolver: deps.organizationResolver, now: time.Now}
	authority, err := collection.NewContextAuthorizer(live, auth)
	require.NoError(t, err)
	require.NoError(t, collectionstore.InstallSchema(f.owner))
	repo, err := collectionstore.NewRepository(ctx, f.owner, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
		return productsourcing.NewOwnProductWriter(tx, authority)
	})
	require.NoError(t, err)
	published, err := productsourcing.NewPublishedAcquisitionReader(ctx, f.owner, live, auth)
	require.NoError(t, err)
	collections, err := collection.NewService(repo, authority, published)
	require.NoError(t, err)
	collections.WithSnapshots(a.snapshots)
	ownedProducts := &revocableOwnProductReader{delegate: collections}
	a.ownProducts = collections
	if own && os.Getenv("CODEX_PRODUCT_CONTEXT_FIXTURE") == "1" {
		a.ownProducts = ownedProducts
	}
	var binding agent.Binding
	if own {
		product := collection.OwnProduct{Title: "Saved own product", Description: "Saved own product description", Images: []string{"https://images.example.org/own.png"}}
		if qwenDaily || sharedPlanning {
			product.Description += ". Capacity: 600 mL. Material: stainless steel."
		}
		if officialEstimate {
			product.Variants = []collection.OwnVariant{{SourceID: "bottle-metal-600", SKU: "bottle-metal-600", Title: "600 mL stainless steel bottle",
				Currency: "CNY", Attributes: map[string]string{"capacity": "600 mL", "material": "stainless steel", "color": "silver"}}}
		}
		if qwenDaily || a.config.PlatformChannels != nil && a.config.PlatformChannels.DescriptionPilot != nil {
			product.Images[0] = "https://images.example.org/own.png?asset=" + strings.Repeat("a", 950)
			product.Variants = []collection.OwnVariant{
				{SourceID: "black-m", SKU: "black-m", Currency: "CNY", Attributes: map[string]string{"color": "black", "size": "M"}},
				{SourceID: "white-m", SKU: "white-m", Currency: "CNY", Attributes: map[string]string{"color": "white", "size": "M"}},
				{SourceID: "black-l", SKU: "black-l", Currency: "CNY", Attributes: map[string]string{"color": "black", "size": "L"}},
			}
			if pilotScenario == " oversize" {
				product.Description += strings.Repeat(" Additional saved product specification.", 112)
			}
		}
		if isDescriptionToShopifyFixture(t) {
			product.Images = append(product.Images, "https://images.example.org/own-detail.png")
			product.Description = ""
			product.Attributes = map[string]string{"capacity": "600 mL", "material": "stainless steel", "lid": "manual flip lid"}
		}
		if isTitleToShopifyFixture(t) {
			require.Len(t, product.Variants, 3)
			product.Variants = product.Variants[:2]
			if strings.Contains(t.Name(), "/two-variant-draft/") {
				delete(product.Variants[1].Attributes, "size")
			}
			if strings.Contains(t.Name(), "/grinder-draft/") {
				product.Title = "Hand coffee grinder"
				product.Description = "Saved own product description. A hand coffee grinder with a folding crank."
				product.Variants = []collection.OwnVariant{{SourceID: "coffee-grinder", SKU: "coffee-grinder", Currency: "CNY"}}
			}
		}
		if strings.HasPrefix(t.Name(), "TestNativeSellingPointsUsesWorkbenchAndDirectLedger/") ||
			strings.HasPrefix(t.Name(), "TestNativeDescriptionUsesWorkbenchAndDirectLedger/") {
			product.Title = "600 mL stainless-steel travel tumbler"
			product.Description = "Stainless steel tumbler with a manual flip lid."
			product.Attributes = map[string]string{
				"容量": "600 mL", "材质": "不锈钢", "杯盖": "手动翻盖", "杯身高度": "20 cm", "空杯重量": "320 g",
			}
			product.Variants = []collection.OwnVariant{{SourceID: "tumbler", SKU: "SYNTHETIC-TUMBLER", Currency: "CNY"}}
		}
		confirmedV9 := strings.Contains(t.Name(), "/normal-confirmed-v9")
		confirmedEvidence := strings.HasSuffix(t.Name(), "normal-confirmed-evidence") || confirmedV9
		copyFixture := confirmedEvidence || strings.Contains(t.Name(), "BoundedVerification/one-shot-copy-")
		if copyFixture {
			product.Title = "[Synthetic Example] 600 mL Stainless Steel Insulated Tumbler"
			product.Brand = "合成试用"
			product.Description = "合成试用商品，不代表真实库存、资质、供货或合作承诺。600 mL 不锈钢保温杯。"
			product.Attributes = map[string]string{"材质": "不锈钢", "示例批次": "SUPPLY-1292"}
			product.Variants = []collection.OwnVariant{{SourceID: "tumbler", SKU: "SYNTHETIC-1292-tumbler",
				Title: "合成示例款", Currency: "CNY", Price: 29.9, Attributes: map[string]string{"示例": "是"}}}
			if confirmedEvidence {
				product.Attributes["杯盖开合方式"] = "手动翻盖（合成测试规格）"
				product.Attributes["杯身尺寸"] = "杯身高 20 cm × 直径 8 cm（不含杯盖，合成测试规格）"
			}
			if confirmedV9 {
				product.Attributes["空杯重量"] = "320 g（不含包装，合成测试数据）"
			}
			if strings.HasSuffix(t.Name(), "one-shot-copy-reviewed") {
				product.Attributes["Color"] = "Blue"
				product.Attributes["Cup height"] = "19 cm"
			}
		}
		saved, e := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &product})
		require.NoError(t, e)
		if copyFixture {
			var targetVersion uint64 = 7
			if confirmedEvidence {
				targetVersion = 8
			}
			if confirmedV9 {
				targetVersion = 9
			}
			for version := uint64(1); version < targetVersion; version++ {
				item, err := collections.ReadItem(actor, saved.ItemID)
				require.NoError(t, err)
				require.Equal(t, version, item.Item.Source.Version)
				_, err = collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "revise_product", ItemID: item.Item.ID,
					ExpectedRevision: item.Item.Revision, ExpectedSourceVersion: version,
					ExpectedPublicationID: item.Item.Source.PublicationID, Product: &product})
				require.NoError(t, err)
			}
		}
		source, e := a.ownSource(actor, authidentity.AuthenticatedIdentity{TenantID: "B", EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: "member-B-admin", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}, saved.ItemID, nil)
		require.NoError(t, e)
		binding = source.Binding
	} else {
		binding, err = a.currentAcquisitionBinding(actor, authidentity.AuthenticatedIdentity{TenantID: "B", EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: "member-B-admin", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}, operationID, "product")
		require.NoError(t, err)
	}
	selection := reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true, SellingPoints: true}
	if !own {
		selection.Title = true
		selection.SEOKeywords = true
	}
	selected := aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID}, Capability: aiworkbench.ContentTaskKind, Parameters: selection}
	require.NoError(t, workstore.InstallSchema(f.owner))
	require.NoError(t, f.owner.Exec(`DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='ai_workbench_runtime') THEN CREATE ROLE ai_workbench_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$`).Error)
	require.NoError(t, f.owner.Exec("ALTER ROLE ai_workbench_runtime PASSWORD 'chat808-fixture'").Error)
	require.NoError(t, workstore.GrantRuntime(f.owner, "ai_workbench_runtime"))
	var database string
	require.NoError(t, f.owner.Raw("SELECT current_database()").Scan(&database).Error)
	require.NoError(t, f.owner.Exec(`GRANT CONNECT ON DATABASE "`+database+`" TO ai_workbench_runtime`).Error)
	db, err := gorm.Open(postgres.Open(os.Getenv("ISSUE398_TEST_DSN")+" dbname="+database+" user=ai_workbench_runtime password=chat808-fixture"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	planningCalls := &atomic.Int32{}
	if fullRuntime || managedCompatible {
		planningCalls = sharedPlannerCalls
	}
	const projectID = "project-fixture"
	var projectRevoked atomic.Bool
	var failSend atomic.Bool
	var projectReads atomic.Int32
	var goal atomic.Value
	goal.Store("original project goal")
	initialVersion := binding.CatalogVersion
	provider := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		planningCalls.Add(1)
		var wire struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		if !strings.Contains(wire.Messages[len(wire.Messages)-1].Content, "Synthetic product B") {
			require.Contains(t, wire.Messages[len(wire.Messages)-1].Content, binding.ContextID)
		}
		if isAcquisitionTitleRetirementFixture(t) {
			require.Contains(t, wire.Messages[len(wire.Messages)-1].Content, directContentFixtureMessage)
		} else if pilotScenario != "own content chat scheduled recovery" || !strings.Contains(wire.Messages[len(wire.Messages)-1].Content, "整理英文标题") {
			require.Contains(t, wire.Messages[len(wire.Messages)-1].Content, goal.Load())
		}
		if os.Getenv("CODEX_PRODUCT_CONTEXT_FIXTURE") == "1" {
			require.Contains(t, wire.Messages[len(wire.Messages)-1].Content, `"product_context"`)
			if own && !strings.Contains(wire.Messages[len(wire.Messages)-1].Content, "Synthetic product B") {
				var prompt struct {
					Selection aiworkbench.TaskSelection `json:"task_selection"`
					Product   struct {
						Description string `json:"description"`
					} `json:"product_context"`
				}
				require.NoError(t, json.Unmarshal([]byte(wire.Messages[len(wire.Messages)-1].Content), &prompt))
				if prompt.Selection.Subject.CatalogVersion == initialVersion {
					require.Equal(t, "Saved own product description", prompt.Product.Description)
				} else {
					require.True(t, strings.HasPrefix(prompt.Selection.Subject.PublicationID, "review:"))
					require.Equal(t, "Description of the saved product", prompt.Product.Description, "the next turn must use the adopted description")
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"planner-fixture","choices":[{"message":{"content":"{\"mode\":\"READY\",\"assistant_text\":\"请确认内容方案\",\"goal_summary\":\"整理商品内容\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`))
	}))
	defer provider.Close()
	credentials := newHTTPChannelFixture(f.owner)
	require.NoError(t, credentials.seed(ctx, httpModelFixture{TenantID: "B", ClientName: "chat", APIKey: "fixture-only", BaseURL: provider.URL + "/v1", Model: "planner-fixture", APIStyle: "openai", Enabled: true, TimeoutSecond: 3}))
	credential, err := credentials.record(ctx, "B", "", "chat")
	require.NoError(t, err)
	policy := a.config.ContentTextPolicies["B"]
	policy.Profile.ClientName = "chat"
	policy.Profile.ProviderID = "openai-compatible"
	policy.Profile.ModelID = "planner-fixture"
	policy.Profile.OfficialTariff.Model = policy.Profile.ModelID
	policy.Profile.PromptVersion = "ai-workbench-chat-plan-v3"
	policy.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	policy.Profile.MaximumInputBytes = 128 << 10
	policy.Profile.MaximumCompletionTokens = 4096
	policy.Profile.ConnectionID = credential.ClientName
	policy.Profile.CredentialVersion = credential.reference
	policy.AdmittedCredentialVersion = httpCredentialReference(*credential)
	policy.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest(credential.BaseURL)
	if fullRuntime || managedCompatible || qwenDaily || sharedPlanning {
		policy = a.config.ContentTextPolicies["B"]
		policy.Profile.PromptVersion = "ai-workbench-chat-plan-v3"
		policy.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
		policy.Profile.MaximumInputBytes = 128 << 10
		policy.Profile.MaximumCompletionTokens = 4096
		if miniRuntime {
			policy.Profile.MaximumPromptTokens = 4096
			policy.Profile.MaximumInputBytes = 64 << 10
			policy.Profile.MaximumCompletionTokens = 512
		}
	} else {
		reader, ok := a.config.CurrentTextPolicies.(syntheticCurrentTextPolicies)
		require.True(t, ok)
		reader.planning = map[string]governed.RoutePolicy{"B": policy}
		a.config.CurrentTextPolicies = reader
	}
	if os.Getenv("CODEX_PRODUCT_CONTEXT_FIXTURE") == "1" {
		policy.Profile.PromptVersion = "ai-workbench-chat-plan-v4"
		if !fullRuntime && !managedCompatible {
			reader := a.config.CurrentTextPolicies.(syntheticCurrentTextPolicies)
			reader.planning = map[string]governed.RoutePolicy{"B": policy}
			a.config.CurrentTextPolicies = reader
		}
	}
	if fullRuntime && (contentFixture == nil || contentFixture.managedChatProduct == nil) {
		testFullChatApplicationComposition(t, f, m.application.config, deps, db, policy, operationID)
	}
	if fullRuntime && miniRuntime {
		// A deployment descriptor has no frozen tariff; the shared price owner
		// supplies it at use time. Startup must still admit its valid shape.
		unpriced := policy
		unpriced.Profile.OfficialTariff = aicapability.OfficialModelTariff{}
		require.NoError(t, unpriced.ShapeProfile().ValidateShape())
		require.Error(t, unpriced.ShapeProfile().Validate())
		_, err := buildAIWorkbenchModule(ctx, AIWorkbenchDependencies{DB: db, ContentTasks: true, AllowedOrganizationIDs: []string{"B"}, PlanningTextPolicies: map[string]governed.RoutePolicy{"B": unpriced}}, m.application)
		require.NoError(t, err, "a shape-valid planning descriptor must not need a frozen tariff at startup")
		invalid := unpriced
		invalid.Profile.MaximumOutputBytes = 0
		_, err = buildAIWorkbenchModule(ctx, AIWorkbenchDependencies{DB: db, ContentTasks: true, AllowedOrganizationIDs: []string{"B"}, PlanningTextPolicies: map[string]governed.RoutePolicy{"B": invalid}}, m.application)
		require.Error(t, err, "invalid planning shape must still be rejected")
	}
	var routePolicies map[string]governed.RoutePolicy
	var storeRouteCalls atomic.Int32
	routeStarted, routeRelease := make(chan struct{}), make(chan struct{})
	var releaseRoute, startRoute sync.Once
	runStoreRoute := os.Getenv("CODEX_STORE_QUERY_FIXTURE") == "1" && !fullRuntime && !managedCompatible && !own && !scheduled
	if runStoreRoute {
		routeProvider := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, _ *http.Request) {
			storeRouteCalls.Add(1)
			startRoute.Do(func() { close(routeStarted) })
			<-routeRelease
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"route-fixture","choices":[{"message":{"content":"{\"kind\":\"STORE_OVERVIEW\",\"status\":\"ALL_NON_DELETED\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`))
		}))
		t.Cleanup(routeProvider.Close)
		t.Cleanup(func() { releaseRoute.Do(func() { close(routeRelease) }) })
		require.NoError(t, credentials.seed(ctx, httpModelFixture{TenantID: "B", ClientName: "store-router", APIKey: "fixture-only", BaseURL: routeProvider.URL + "/v1", Model: "route-fixture", APIStyle: "openai", Enabled: true, TimeoutSecond: 3}))
		routeCredential, e := credentials.record(ctx, "B", "", "store-router")
		require.NoError(t, e)
		routePolicy := policy
		routePolicy.Profile.ClientName = "store-router"
		routePolicy.Profile.ConnectionID = "store-router"
		routePolicy.Profile.ModelID = "route-fixture"
		routePolicy.Profile.OfficialTariff.Model = "route-fixture"
		routePolicy.Profile.PromptVersion = einorouter.PromptVersion
		routePolicy.Profile.OutputSchemaVersion = einorouter.SchemaVersion
		routePolicy.Profile.CredentialVersion = routeCredential.reference
		routePolicy.AdmittedCredentialVersion = httpCredentialReference(*routeCredential)
		routePolicy.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest(routeCredential.BaseURL)
		routePolicies = map[string]governed.RoutePolicy{"B": routePolicy}
		reader, ok := a.config.CurrentTextPolicies.(syntheticCurrentTextPolicies)
		require.True(t, ok)
		reader.storeRoute = routePolicies
		a.config.CurrentTextPolicies = reader
	}
	if ownedRuntime || platformRuntime {
		storeRoute := policy
		storeRoute.Profile.PromptVersion, storeRoute.Profile.OutputSchemaVersion = einorouter.PromptVersion, einorouter.SchemaVersion
		if testStoreBudget {
			storeRoute.Profile.MaximumPromptTokens = 32_768
			a.config.Limits.Tokens = storeRoute.Profile.MaximumPromptTokens
		}
		routePolicies = map[string]governed.RoutePolicy{"B": storeRoute}
	}
	var intentPolicies map[string]governed.RoutePolicy
	chatTurns := !usesDualTenantPlatformTextFixture(t) && !testStoreBudget && (ownedRuntime || platformRuntime || qwenDaily)
	if chatTurns {
		intentPolicies = map[string]governed.RoutePolicy{"B": fixtureChatIntentPolicy(policy)}
	}
	organizations := []string{"B"}
	var secondTenantBinding *agent.Binding
	if usesDualTenantPlatformTextFixture(t) {
		organizations = append(organizations, "A")
		binding := acquireDualTenantTitleProduct(t, ctx, f, a, configuration)
		secondTenantBinding = &binding
	}
	plainOrg := ""
	if contentFixture != nil && (contentFixture.plainReply || contentFixture.managedChatProduct != nil) {
		plainOrg = "B"
		chatTurns = false
		intentPolicies = nil
		routePolicies = nil
		runStoreRoute = false
	}
	chat := AIWorkbenchDependencies{DB: db, PlainReplyOrganizationID: plainOrg, ContentTasks: true, ChatTurnsEnabled: chatTurns,
		ShopTitleReceipts: contentFixture != nil && contentFixture.shopTitleReceipts != nil, AllowedOrganizationIDs: organizations, PlanningTextPolicies: map[string]governed.RoutePolicy{"B": policy}, StoreRouteTextPolicies: routePolicies, ChatIntentTextPolicies: intentPolicies}
	if contentFixture != nil && contentFixture.retainedStartup != nil {
		contentFixture.retainedStartup(t, f, m.application, chat, collections, deps, auth)
		return
	}
	if contentFixture != nil && contentFixture.nativeStartup != nil {
		contentFixture.nativeStartup(t, f, m.application.config, chat)
		require.Zero(t, calls.Load())
		require.Zero(t, planningCalls.Load())
		return
	}
	var scoped *workbenchScopedPlanningFixture
	if standaloneSkillBudget || miniAllocation && contentFixture == nil {
		shared := a.config.CurrentTextPolicies.(qualified.SharedTextReader)
		scoped = &workbenchScopedPlanningFixture{SharedModelService: shared.Service.(*d.SharedModelService)}
		a.config.CurrentTextPolicies = qualified.SharedTextReader{Service: scoped}
	}
	wm, err := buildAIWorkbenchModule(ctx, chat, m.application)
	require.NoError(t, err)
	app := wm.(aiWorkbenchModule).application
	if qwenDaily && !sharedPlanning && !usesDualTenantPlatformTextFixture(t) {
		t.Run("mounts Qwen intent under a usable smaller task budget", func(t *testing.T) {
			current, err := a.config.CurrentTextPolicies.ReadPolicy(ctx, governed.RouteKey{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchChatIntent})
			require.NoError(t, err)
			require.True(t, current.Profile.RequiresWorkbenchSkillBudget())
			original, originalScopes := a.config.Limits.Tokens, a.workbenchScopes
			a.config.Limits.Tokens = 8000
			t.Cleanup(func() {
				a.config.Limits.Tokens = original
				a.workbenchScopes = originalScopes
			})
			require.Less(t, a.config.Limits.Tokens, current.Profile.MaximumPromptTokens+current.Profile.MaximumCompletionTokens)
			_, err = buildAIWorkbenchModule(ctx, AIWorkbenchDependencies{DB: db, ContentTasks: true, ChatTurnsEnabled: true,
				AllowedOrganizationIDs: []string{"B"}, PlanningTextPolicies: map[string]governed.RoutePolicy{"B": policy},
				ChatIntentTextPolicies: map[string]governed.RoutePolicy{"B": current}}, m.application)
			require.NoError(t, err)
		})
	}
	if chatTurns {
		require.NoError(t, skillstore.InstallSchema(ctx, f.owner))
		repo, err := skillstore.New(f.owner)
		require.NoError(t, err)
		admin := skill.Principal{UserID: "fixture-maintainer", PlatformMaintainer: true}
		_, err = repo.InstallOfficial(ctx, admin, func(context.Context) (skill.Principal, error) { return admin, nil })
		require.NoError(t, err)
		access, err := skillauth.New(deps.organizationResolver, auth)
		require.NoError(t, err)
		skills, err := skill.NewService(repo, access.Resolve)
		require.NoError(t, err)
		require.NoError(t, app.attachSkillAuthoring(ctx, skills, repo, access))
		require.NotNil(t, app.authoring)
	}
	if runStoreRoute || testStoreBudget {
		require.Equal(t, "AVAILABLE", wm.(aiWorkbenchModule).StoreRouteReadiness(ctx, "B"))
		require.Equal(t, "UNAVAILABLE", wm.(aiWorkbenchModule).StoreRouteReadiness(ctx, "A"))
		require.NoError(t, storecenter.AutoMigrateStoreRepository(f.owner))
		require.NoError(t, storecenter.AutoMigrateAuditRepository(f.owner))
		catalog, e := storecenter.NewCatalog(f.owner, currentStoreMemberAuthorizer{authorizer: auth}, nil)
		require.NoError(t, e)
		app.attachStoreOverview(catalog)
	}
	app.scopes.reader.Project = func(_ context.Context, owner aiworkbench.Scope, id string) (aiworkbench.ProjectScopeFacts, error) {
		if owner != (aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}) || id != projectID || projectRevoked.Load() || failSend.Load() && projectReads.Add(1) == 2 {
			return aiworkbench.ProjectScopeFacts{}, aiworkbench.ErrNotFound
		}
		return aiworkbench.ProjectScopeFacts{ID: projectID, Title: "Fixture project", Goal: goal.Load().(string), Revision: 1}, nil
	}
	require.Equal(t, aiworkbench.ContentTaskKind, wm.(aiWorkbenchModule).ExecutionKind())
	wantPlanning := "AVAILABLE"
	if secondTenantBinding != nil {
		wantPlanning = "UNAVAILABLE"
	}
	require.Equal(t, wantPlanning, wm.(aiWorkbenchModule).PlanningReadiness(ctx, "B"))
	require.Equal(t, "UNAVAILABLE", wm.(aiWorkbenchModule).TitleReadiness(ctx, "B"))
	routes := append(m.routes, wm.(aiWorkbenchModule).routes...)
	if contentFixture != nil && contentFixture.registeredChat {
		reader := a.config.CurrentTextPolicies.(qualified.SharedTextReader)
		service := reader.Service.(*d.SharedModelService)
		channels := newHTTPChannelFixture(f.owner).owner
		manager, setupErr := channelcred.NewManagement(channels, channels, nil)
		require.NoError(t, setupErr)
		manager = manager.WithRegistrations(channels, channels)
		service.RegisteredChat = &d.RegisteredChatSettings{OrganizationID: "B", Configurable: true, Reader: service.Repository, Writer: service.Repository, Management: manager, Metadata: channels, Registrations: channels}
		settings := modelRoutePricingModule{authorizer: auth, organizationResolver: deps.organizationResolver, services: ModelRoutePricingDependencies{Shared: service, Credentials: manager}}
		if contentFixture.registeredDirectory != nil {
			query := (&qualified.ManagedDefinitions{Metadata: channels, Registrations: channels}).LocalProviderCheck()
			settings.choices = newDirectoryChoices()
			contentFixture.registeredDirectory(query, channels, settings.choices)
			settings.services.ModelQuery = query
		}
		routes = append(routes, settings.routes()...)
	}
	if qwenDaily {
		routes = append(routes, ownContentAgentRoutes(a)...)
	}
	if ownedRuntime {
		usage := commercialResourcesModule{objects: &commercialUsageLookup{ownedModels: app.ownedModelUsage}}
		routes = append(routes, usage.routes()...)
	}
	server := httptest.NewServer(buildCurrentApplicationHTTPServer(routes, deps).Handler)
	defer server.Close()
	call := func(method, path, key string, body any, status int) []byte {
		var rawBody string
		if body != nil {
			b, e := json.Marshal(body)
			require.NoError(t, e)
			rawBody = string(b)
		}
		code, raw, e := acquisitionHTTPRequest(server, method, path, "admin", "B", key, rawBody)
		require.NoError(t, e)
		require.Equal(t, status, code, string(raw))
		return raw
	}
	if contentFixture != nil && contentFixture.shopTitleReceipts != nil {
		if t.Name() == "TestShopTitleReceiptsBrowser" && os.Getenv("SHUOMI_TITLE_QA_READY") != "" {
			bridgeIsolatedTitleAuthority(t, app, m.application, deps, f, configuration, calls, planningCalls)
			return
		}
		contentFixture.shopTitleReceipts.exercise(t, actor, f, app, server, selected, calls, planningCalls)
		return
	}
	if isAcquisitionTitleRetirementFixture(t) {
		checkPendingLegacyAcquisitionTitleAtNativeCutover(t, actor, f.owner, app, server, operationID, calls, planningCalls)
		return
	}
	if contentFixture != nil && contentFixture.managedChatProduct != nil {
		contentFixture.managedChatProduct(t, f, app, server, binding, calls, planningCalls)
		return
	}
	if contentFixture != nil && (secondTenantBinding != nil || contentFixture.plainReply) {
		contentFixture.exercise(t, ctx, f, app, server, collections, calls, planningCalls)
		return
	}
	if secondTenantBinding != nil {
		if isSharedSellingPointsAcceptance(t) {
			exerciseSharedSellingPointsFixture(t, ctx, f, app, server, collections, binding, calls, planningCalls)
			return
		}
		if isSharedDescriptionAcceptance(t) {
			exerciseSharedDescriptionFixture(t, ctx, f, app, server, collections, *secondTenantBinding, binding, calls, planningCalls)
			return
		}
		testDualTenantTitleDefault(t, ctx, f, app, server, binding, *secondTenantBinding, calls, planningCalls)
		return
	}
	if usesFormalAcquisitionTitleFixture(t) {
		testFormalAcquisitionTitleHTTP(t, actor, f.owner, app, server, binding, calls, planningCalls)
		return
	}
	if a.config.nativeTitle != nil {
		if contentFixture != nil && contentFixture.titleHistory != nil {
			contentFixture.titleHistory.exercise(t, actor, f, app, server, binding, calls, planningCalls)
			return
		}
		testNativeTitleConfirmationThroughOwners(t, actor, f.owner, f.grants, app, a, server, call, binding, calls)
		return
	}
	if strings.HasPrefix(t.Name(), "TestNativeSellingPointsUsesWorkbenchAndDirectLedger/") {
		checkNativeSellingPointsChat(t, actor, f.owner, f.grants, app, server, binding, calls, planningCalls)
		return
	}
	if a.config.nativeDescription != nil {
		checkNativeDescriptionChat(t, actor, f.owner, f.grants, app, server, binding, calls, planningCalls, contentFixture)
		return
	}
	if chatImageBudgetFixture {
		testChatImageQuestionBudget(t, app, f.owner, server, calls)
		return
	}
	if testStoreBudget {
		var created struct{ Conversation aiworkbench.Conversation }
		body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(body), 200), &created))
		path := workbenchChatBase + "/" + created.Conversation.ID
		owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		identity, ok := authidentity.AuthenticatedIdentityFromContext(actor)
		require.True(t, ok)
		const question = storeRouteBudgetQuestion
		const output = int64(64)
		input := map[string]string{"content": question}
		gateway := app.storeRoute.Gateway.(*workbenchStoreRouter)
		route, err := gateway.routes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchStoreRoute})
		require.NoError(t, err)
		require.True(t, route.Profile.SupportsMiniTextAllocation())
		whole, err := einorouter.Prepare(owner, identity.EffectiveMemberID, "preflight", question, aicapability.TextProfileSnapshot{Profile: route.Profile})
		require.NoError(t, err)
		prompt := whole.Quote.MaximumTokens - route.Profile.MaximumCompletionTokens
		a.config.Limits.Tokens, a.config.Limits.ModelCalls = prompt+output, 1
		ledgerBefore := snapshotOwnedChannelPointLedger(t, f.owner)
		baselineCalls := calls.Load()
		key := uuid.NewString()
		result := call("POST", path+"/intent", key, input, 200)
		require.Contains(t, string(result), `"state":"COMPLETE"`)
		command, found, err := app.store.ReplayStoreRoute(actor, owner, created.Conversation.ID, key, identity.EffectiveMemberID, question)
		require.NoError(t, err)
		require.True(t, found)
		snapshot, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
		require.NoError(t, err)
		require.Equal(t, aicapability.MiniTextAllocationV1, snapshot.AllocationVersion)
		fact, err := a.config.Ledger.ReadModelInvocation(ctx, "B", command.InvocationID)
		require.NoError(t, err)
		require.Equal(t, command.InputHash, fact.InputHash)
		if ownedRuntime {
			require.Equal(t, output, fact.MaximumCompletionTokens)
		} else {
			require.Equal(t, storeRoutePointOutput, fact.MaximumCompletionTokens)
			require.Equal(t, route.TextPurposeSpendLimits.MaximumMicropoints, snapshot.Budget.PointsRemaining)
			require.Equal(t, route.TextPurposeSpendLimits.MaximumCostMicros, snapshot.TaskBudget.CostMicros)
			require.Greater(t, whole.Quote.MaximumCostMicros, snapshot.TaskBudget.CostMicros)
		}
		require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
		require.Equal(t, baselineCalls+1, calls.Load())

		// An unsent command frozen by the old worker remains at its original
		// identity for the existing timeout recovery. It cannot be repriced.
		legacyKey := uuid.NewString()
		_, _, err = app.store.BeginStoreRoute(actor, owner, created.Conversation.ID, legacyKey, aiworkbench.StoreRouteRequest{
			Content: question, MemberID: identity.EffectiveMemberID,
			Prepare: func(invocation string) (aiworkbench.StoreRoutePrepared, error) {
				bare := aicapability.TextProfileSnapshot{Profile: route.Profile}
				prepared, err := einorouter.Prepare(owner, identity.EffectiveMemberID, invocation, question, bare)
				if err != nil {
					return aiworkbench.StoreRoutePrepared{}, err
				}
				wire, err := bare.Encode()
				return aiworkbench.StoreRoutePrepared{InputHash: prepared.Quote.InputHash, ModelProfile: wire, ModelTimeout: route.Profile.DeadlineBound}, err
			},
		})
		require.NoError(t, err)
		legacy, found, err := app.store.ReplayStoreRoute(actor, owner, created.Conversation.ID, legacyKey, identity.EffectiveMemberID, question)
		require.NoError(t, err)
		require.True(t, found)
		_, err = gateway.Decide(actor, legacy)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		exists, err := gateway.InvocationExists(ctx, legacy.InvocationID)
		require.NoError(t, err)
		require.False(t, exists)

		staleKey := uuid.NewString()
		admission, err := gateway.Admit(actor, owner, created.Conversation.ID, identity.EffectiveMemberID, question)
		require.NoError(t, err)
		_, _, err = app.store.BeginStoreRoute(actor, owner, created.Conversation.ID, staleKey, admission)
		require.NoError(t, err)
		a.config.Limits.Tokens = prompt
		require.Contains(t, string(call("POST", path+"/intent", staleKey, input, 200)), "FAILED_BEFORE_DISPATCH")
		require.JSONEq(t, string(result), string(call("POST", path+"/intent", key, input, 200)))
		require.Contains(t, string(call("POST", path+"/intent", uuid.NewString(), input, 200)), "FAILED_BEFORE_DISPATCH")
		require.Equal(t, baselineCalls+1, calls.Load())
		overview := call("GET", path, "", nil, 200)
		require.Contains(t, string(overview), `"currentStoreOverview"`)
		require.Contains(t, string(overview), `"total":0`)
		if ownedRuntime {
			require.Equal(t, aicapability.ModelUsageOnly, fact.BillingMode)
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, f.owner))
		} else {
			settlement, err := a.points.InspectModelInvocationReservation(ctx, "B", command.InvocationID)
			require.NoError(t, err)
			require.Equal(t, "committed", settlement.State)
		}
		return
	}
	if standaloneSkillBudget {
		scoped.expected.Store(aicapability.ContentTitle)
		require.NotContains(t, string(call("GET", workbenchChatBase+"/skill-authoring", "", nil, 200)), `"textReady":true`)
		scoped.expected.Store(string(aicapability.OperationCommerceGoalDecision))
		require.Contains(t, string(call("GET", workbenchChatBase+"/skill-authoring", "", nil, 200)), `"textReady":true`)
		var created struct{ Conversation aiworkbench.Conversation }
		body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(body), 200), &created))
		path := workbenchChatBase + "/" + created.Conversation.ID + "/skill-authoring"
		owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		version, _, profile := app.resolveChatTurnCreator(actor, owner, created.Conversation.ID)
		require.NotNil(t, version)
		require.True(t, profile.Profile.SupportsMiniTextAllocation())
		if platformRuntime {
			route, err := app.authoring.routes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: owner.OrganizationID, Operation: authoringOperation})
			require.NoError(t, err)
			maximum, err := route.Profile.MaximumCost()
			require.NoError(t, err)
			require.Greater(t, maximum, route.TextPurposeSpendLimits.MaximumCostMicros)
			points, err := route.Profile.OfficialTariff.ReserveTextMicropoints(route.Profile.MaximumPromptTokens, route.Profile.MaximumCompletionTokens)
			require.NoError(t, err)
			require.Greater(t, points, route.TextPurposeSpendLimits.MaximumMicropoints)
		}
		input := authoringStartInput{Requirement: "起草一项保留规格的标题技能", SkillVersion: version.Version, SkillDigest: version.Digest}
		start := func(key string, request authoringStartInput) []byte {
			return call("POST", path+"/"+key+"/start", key, request, 200)
		}
		ledger := snapshotOwnedChannelPointLedger(t, f.owner)
		baseline := calls.Load()
		originalTokens := a.config.Limits.Tokens
		a.config.Limits.Tokens, a.config.Limits.ModelCalls = 1, 1
		rejectedKey := uuid.NewString()
		rejected := start(rejectedKey, input)
		require.Contains(t, string(rejected), `"state":"FAILED"`)
		require.Equal(t, baseline, calls.Load(), "insufficient task allowance must stop before the first send")
		rejectedRow, err := app.store.AuthoringDraft(actor, owner, created.Conversation.ID, rejectedKey)
		require.NoError(t, err)
		require.Zero(t, rejectedRow.MaximumPoints)
		claimed, err := a.config.Ledger.(interface {
			HasInvocationID(context.Context, string) (bool, error)
		}).HasInvocationID(ctx, rejectedRow.InvocationID)
		require.NoError(t, err)
		require.False(t, claimed)
		require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.owner))

		a.config.Limits.Tokens = originalTokens
		require.JSONEq(t, string(rejected), string(start(rejectedKey, input)))
		require.JSONEq(t, string(rejected), string(call("POST", path+"/"+rejectedKey+"/recover-generation", "", nil, 200)))
		key := uuid.NewString()
		// A hidden conversation and an absent generation must not be
		// interchangeable. Neither check can authorize a new key or dispatch.
		recoverPath := path + "/" + key + "/recover-generation"
		checkHidden := func(url string, status int) {
			t.Helper()
			raw := call("POST", url, "", nil, status)
			require.NotContains(t, string(raw), `"missing"`)
			require.NotContains(t, string(raw), `"generationKey"`)
		}
		checkHidden(workbenchChatBase+"/"+uuid.NewString()+"/skill-authoring/"+key+"/recover-generation", 404)
		f.grants.revoked.Store(true)
		checkHidden(recoverPath, 403)
		f.grants.revoked.Store(false)
		archived := true
		hidden, err := app.store.SetMetadata(actor, owner, created.Conversation.ID, created.Conversation.MetadataRevision, aiworkbench.MetadataChange{Archived: &archived})
		require.NoError(t, err)
		checkHidden(recoverPath, 404)
		checkHidden(path+"/"+rejectedKey+"/recover-generation", 404)
		archived = false
		_, err = app.store.SetMetadata(actor, owner, hidden.ID, hidden.MetadataRevision, aiworkbench.MetadataChange{Archived: &archived})
		require.NoError(t, err)
		for range 2 {
			require.JSONEq(t, `{"missing":true,"generationKey":"`+key+`"}`, string(call("POST", recoverPath, "", nil, 200)))
		}
		_, err = app.store.AuthoringDraft(actor, owner, created.Conversation.ID, key)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		require.Equal(t, baseline, calls.Load())
		require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.owner))
		wire, err := json.Marshal(input)
		require.NoError(t, err)
		type response struct {
			status int
			body   []byte
			err    error
		}
		concurrent := make(chan response, 2)
		for range 2 {
			go func() {
				status, raw, err := acquisitionHTTPRequest(server, "POST", path+"/"+key+"/start", "admin", "B", key, string(wire))
				concurrent <- response{status: status, body: raw, err: err}
			}()
		}
		for range 2 {
			result := <-concurrent
			require.NoError(t, result.err)
			require.Equal(t, 200, result.status, string(result.body))
		}
		complete := start(key, input)
		require.Contains(t, string(complete), `"state":"COMPLETE"`)
		require.JSONEq(t, string(complete), string(call("POST", recoverPath, "", nil, 200)))
		require.EqualValues(t, baseline+1, calls.Load(), "same-key requests share the original dispatch")
		purpose := authoredTarget(input.SkillVersion)
		history := path + "?purpose=" + purpose
		require.Contains(t, string(call("GET", history, "", nil, 200)), key)
		older := call("GET", history+"&after="+key, "", nil, 200)
		require.NotContains(t, string(older), key)
		require.Contains(t, string(older), `"next":`)
		call("GET", history+"&after="+key+"&after="+key, "", nil, 400)
		call("GET", path+"?purpose=private", "", nil, 400)
		require.EqualValues(t, baseline+1, calls.Load(), "reading original drafts cannot generate a new answer")
		stored, err := app.store.AuthoringDraft(actor, owner, created.Conversation.ID, key)
		require.NoError(t, err)
		fact, err := a.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, stored.InvocationID)
		require.NoError(t, err)

		const output = int64(64)
		a.config.Limits.Tokens = fact.MaximumPromptTokens + output
		tightKey := uuid.NewString()
		tight := start(tightKey, input)
		require.Contains(t, string(tight), `"state":"COMPLETE"`)
		require.Contains(t, string(tight), "fixture-title")
		tightRow, err := app.store.AuthoringDraft(actor, owner, created.Conversation.ID, tightKey)
		require.NoError(t, err)
		tightFact, err := a.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, tightRow.InvocationID)
		require.NoError(t, err)
		require.Equal(t, tightRow.InputHash, tightFact.InputHash)
		require.Equal(t, output, tightFact.MaximumCompletionTokens)
		require.Equal(t, aicapability.InvocationSucceeded, tightFact.Outcome)
		require.EqualValues(t, baseline+2, calls.Load())
		a.config.Limits.Tokens = 1
		require.JSONEq(t, string(tight), string(start(tightKey, input)))
		require.EqualValues(t, baseline+2, calls.Load())
		if ownedRuntime {
			require.Equal(t, aicapability.ModelUsageOnly, tightFact.BillingMode)
			require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.owner))
		} else {
			hold, err := a.points.InspectModelInvocationReservation(ctx, owner.OrganizationID, tightRow.InvocationID)
			require.NoError(t, err)
			require.Equal(t, "committed", hold.State)
		}

		// A refused revision must leave the existing editable draft selected.
		revision := input
		revision.Root, revision.BaseRevision = key, key
		revision.Snapshot = &titleSkillDraft{Name: "fixture-title", DisplayName: "原草稿", Description: "保留商品资料", Instructions: "保留核实后的规格。"}
		revisionKey := uuid.NewString()
		refused := start(revisionKey, revision)
		require.Contains(t, string(refused), `"state":"FAILED"`)
		after, err := app.store.AuthoringDraft(actor, owner, created.Conversation.ID, key)
		require.NoError(t, err)
		require.Equal(t, key, after.AuthoringRevision())
		require.EqualValues(t, baseline+2, calls.Load())

		a.config.Limits.Tokens = originalTokens
		editKey := uuid.NewString()
		edited := start(editKey, revision)
		require.Contains(t, string(edited), `"state":"COMPLETE"`)
		require.Contains(t, string(edited), `"revision":"`+editKey+`"`)

		personal, _, err := app.authoringAccess(actor, owner, created.Conversation.ID, true)
		require.NoError(t, err)
		general, err := app.authoring.skills.Authoring(personal, skill.GeneralAuthoringVersion)
		require.NoError(t, err)
		generalKey := uuid.NewString()
		textDraft := start(generalKey, authoringStartInput{Requirement: "起草用于核对商品文字的技能", SkillVersion: skill.GeneralAuthoringVersion, SkillDigest: general.Package.Digest})
		require.Contains(t, string(textDraft), `"purpose":"chat-text"`)
		require.Contains(t, string(textDraft), `"state":"COMPLETE"`)
		var saved struct {
			Draft        titleSkillDraft
			SavedSkillID *string `json:"savedSkillId"`
		}
		require.NoError(t, json.Unmarshal(textDraft, &saved))
		require.Nil(t, saved.SavedSkillID, "generation must not save the draft")
		save := call("POST", path+"/"+generalKey+"/save-package", uuid.NewString(), authoringSaveInput{Revision: generalKey, Draft: saved.Draft}, 200)
		require.NoError(t, json.Unmarshal(save, &saved))
		require.NotNil(t, saved.SavedSkillID, "only explicit confirmation saves the private skill")
		require.EqualValues(t, baseline+4, calls.Load())

		var savedRef struct {
			SavedSkill aiworkbench.TextSkillSelection
		}
		require.NoError(t, json.Unmarshal(save, &savedRef))
		require.NotEmpty(t, savedRef.SavedSkill.ID)
		ownerPool, err := f.owner.DB()
		require.NoError(t, err)
		ownerPool.SetMaxOpenConns(4)
		messagePath := workbenchChatBase + "/" + created.Conversation.ID + "/messages"
		const note = "核对这条商品备注"
		message := map[string]any{"content": note, "textSkill": savedRef.SavedSkill}
		messageInput := aiworkbench.MessageInput{Content: note, TextSkill: &savedRef.SavedSkill}
		textLedger := snapshotOwnedChannelPointLedger(t, f.owner)
		a.config.Limits.Tokens = 1
		rejectedMessage := uuid.NewString()
		raw := call("POST", messagePath, rejectedMessage, message, 409)
		require.JSONEq(t, `{"code":"CONTENT_QUOTE_LIMIT","messageAccepted":false}`, string(raw))
		_, exists, err := app.store.ReplayCommand(actor, owner, created.Conversation.ID, rejectedMessage, messageInput)
		require.NoError(t, err)
		require.False(t, exists, "unaccepted input must leave no model command")
		require.EqualValues(t, baseline+4, calls.Load())
		require.Equal(t, textLedger, snapshotOwnedChannelPointLedger(t, f.owner))

		a.config.Limits.Tokens = originalTokens
		messageKey := uuid.NewString()
		for range 2 {
			require.JSONEq(t, `{"state":null}`, string(call("POST", messagePath+"/receipt", messageKey, message, 200)))
		}
		_, exists, err = app.store.ReplayCommand(actor, owner, created.Conversation.ID, messageKey, messageInput)
		require.NoError(t, err)
		require.False(t, exists, "receipt checks must not accept a new skill turn")
		require.EqualValues(t, baseline+4, calls.Load())
		require.Equal(t, textLedger, snapshotOwnedChannelPointLedger(t, f.owner))
		// Simulate other requests taking all remaining owner connections as
		// the provider returns, for longer than the terminal write deadline.
		transport := app.plan.text.BaseTransport
		require.NotNil(t, transport)
		var saturated atomic.Bool
		releases := make(chan func(), ownerPool.Stats().MaxOpenConnections)
		app.plan.text.BaseTransport = acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
			response, err := transport.RoundTrip(req)
			if err != nil {
				return response, err
			}
			stats := ownerPool.Stats()
			for i := stats.InUse; i < stats.MaxOpenConnections; i++ {
				held, err := ownerPool.Conn(req.Context())
				if err != nil {
					return nil, err
				}
				release := sync.OnceFunc(func() { _ = held.Close() })
				time.AfterFunc(5*time.Second, release)
				releases <- release
			}
			saturated.Store(ownerPool.Stats().InUse == stats.MaxOpenConnections)
			return response, nil
		})
		resultUnderLoad := call("POST", messagePath, messageKey, message, 200)
		app.plan.text.BaseTransport = transport
		require.True(t, saturated.Load())
		close(releases)
		for release := range releases {
			release()
		}
		require.Zero(t, ownerPool.Stats().InUse)
		first, exists, err := app.store.ReplayCommand(actor, owner, created.Conversation.ID, messageKey, messageInput)
		require.NoError(t, err)
		require.True(t, exists)
		originalFact, err := a.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, first.PlannerInvocationID)
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationSucceeded, originalFact.Outcome)
		require.Contains(t, string(resultUnderLoad), `"state":"COMPLETE"`)
		if !ownedRuntime {
			reservation, err := a.points.InspectModelInvocationReservation(ctx, owner.OrganizationID, first.PlannerInvocationID)
			require.NoError(t, err)
			require.Equal(t, "committed", reservation.State)
		}
		require.JSONEq(t, string(resultUnderLoad), string(call("POST", messagePath, messageKey, message, 200)))
		require.JSONEq(t, `{"state":"COMPLETE"}`, string(call("POST", messagePath+"/receipt", messageKey, message, 200)))
		require.EqualValues(t, baseline+5, calls.Load())
		ownerPool.SetMaxOpenConns(2)
		a.config.Limits.Tokens = originalFact.MaximumPromptTokens + 56
		smallerKey := uuid.NewString()
		result := call("POST", messagePath, smallerKey, message, 200)
		require.Contains(t, string(result), `"state":"COMPLETE"`)
		require.Contains(t, string(result), `"proposalId":""`)
		command, exists, err := app.store.ReplayCommand(actor, owner, created.Conversation.ID, smallerKey, messageInput)
		require.NoError(t, err)
		require.True(t, exists)
		snapshot, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
		require.NoError(t, err)
		require.Equal(t, aicapability.MiniTextAllocationV1, snapshot.AllocationVersion)
		require.Equal(t, 1, snapshot.TaskBudget.ModelCalls)
		require.Equal(t, 1, snapshot.Budget.ModelCallsRemaining)
		invocation, err := a.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, command.PlannerInvocationID)
		require.NoError(t, err)
		require.Equal(t, command.InputHash, invocation.InputHash)
		require.EqualValues(t, 56, invocation.MaximumCompletionTokens)
		a.config.Limits.Tokens = 1
		require.JSONEq(t, string(result), string(call("POST", messagePath, smallerKey, message, 200)))
		require.EqualValues(t, baseline+6, calls.Load(), "an exact replay must not seek additional model permission")

		_, err = prepareFrozenTextSkill(command, note, saved.Draft.Instructions, aicapability.TextProfileSnapshot{Profile: snapshot.Profile})
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		a.config.Limits.Tokens = originalTokens
		long := call("POST", messagePath, uuid.NewString(), map[string]any{
			"content": strings.Repeat("甲\"\\", 1250), "textSkill": savedRef.SavedSkill,
		}, http.StatusRequestEntityTooLarge)
		require.JSONEq(t, `{"code":"TEXT_SKILL_INPUT_LIMIT","messageAccepted":false}`, string(long))
		require.EqualValues(t, baseline+6, calls.Load())
		if ownedRuntime {
			require.Equal(t, aicapability.ModelUsageOnly, invocation.BillingMode)
			require.Equal(t, textLedger, snapshotOwnedChannelPointLedger(t, f.owner))
		} else {
			reservation, err := a.points.InspectModelInvocationReservation(ctx, owner.OrganizationID, invocation.InvocationID)
			require.NoError(t, err)
			require.Equal(t, "committed", reservation.State)
		}

		// With no capacity beyond the permit, fail before the network and
		// release the original reservation using the returned connection.
		ownerPool.SetMaxOpenConns(1)
		noCapacity, err := app.service.Message(actor, owner, created.Conversation.ID, uuid.NewString(), messageInput)
		require.NoError(t, err)
		require.Equal(t, aiworkbench.PlanningFailedBeforeDispatch, noCapacity.State)
		noSend, err := a.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, noCapacity.PlannerInvocationID)
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationFailed, noSend.Outcome)
		if !ownedRuntime {
			reservation, err := a.points.InspectModelInvocationReservation(ctx, owner.OrganizationID, noCapacity.PlannerInvocationID)
			require.NoError(t, err)
			require.Equal(t, "released", reservation.State)
		}
		require.EqualValues(t, baseline+6, calls.Load())
		ownerPool.SetMaxOpenConns(2)
		pendingKey := uuid.NewString()
		prepare, err := app.plan.Admission(actor, owner, created.Conversation.ID, messageInput)
		require.NoError(t, err)
		pending, _, err := app.store.AppendUser(actor, owner, created.Conversation.ID, pendingKey, messageInput, prepare)
		require.NoError(t, err)
		selected, _, err := app.authoring.skills.Read(personal, "personal", savedRef.SavedSkill.ID, savedRef.SavedSkill.Version)
		require.NoError(t, err)
		_, err = app.authoring.skills.Execute(personal, "personal", skill.Command{
			Operation: "disable", ID: savedRef.SavedSkill.ID, Version: savedRef.SavedSkill.Version,
			Expected: selected.Metadata.Revision, Key: uuid.NewString(),
		})
		require.NoError(t, err)
		stopped, err := app.service.Message(actor, owner, created.Conversation.ID, pendingKey, messageInput)
		require.NoError(t, err)
		require.Equal(t, pending.PlannerInvocationID, stopped.PlannerInvocationID)
		require.Equal(t, aiworkbench.PlanningFailedBeforeDispatch, stopped.State)
		require.EqualValues(t, baseline+6, calls.Load(), "disabling the selected skill fences a previously frozen request")
		return
	}
	if turnBudgetFixture {
		var created struct{ Conversation aiworkbench.Conversation }
		body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(body), 200), &created))
		path := workbenchChatBase + "/" + created.Conversation.ID + "/turns"
		owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		identity, ok := authidentity.AuthenticatedIdentityFromContext(actor)
		require.True(t, ok)
		ledgerBefore := snapshotOwnedChannelPointLedger(t, f.owner)
		baselineCalls := calls.Load()
		submit := func(key string, input aiworkbench.ChatTurnInput) (aiworkbench.ChatTurnResult, aiworkbench.ChatTurnCommand) {
			t.Helper()
			raw := call("POST", path, key, input, 200)
			var result aiworkbench.ChatTurnResult
			require.NoError(t, json.Unmarshal(raw, &result))
			command, err := app.store.ReadChatTurn(actor, owner, created.Conversation.ID, key, identity.EffectiveMemberID)
			require.NoError(t, err)
			require.Equal(t, aiworkbench.ChatTurnSharedBudgetVersion, command.Envelope.Version)
			return result, command
		}

		a.config.Limits.ModelCalls = 1
		limited, command := submit(uuid.NewString(), aiworkbench.ChatTurnInput{Content: "创建标题技能，保留已核对的规格"})
		require.Nil(t, command.Envelope.Creator)
		require.Equal(t, "CLARIFY", limited.Kind, "one call cannot authorize both inference and a draft")
		require.Empty(t, limited.Authoring)
		require.Equal(t, baselineCalls+1, calls.Load())

		a.config.Limits.ModelCalls = 2
		key := uuid.NewString()
		request := aiworkbench.ChatTurnInput{Content: "创建标题技能，保留已核对的材料"}
		automatic, command := submit(key, request)
		require.Equal(t, "COMPLETE", automatic.State, string(automatic.Authoring))
		require.Equal(t, "CREATE_TITLE_SKILL", automatic.Kind)
		require.NotNil(t, automatic.Skill)
		require.Equal(t, "BOUND", command.ToolState)
		require.Equal(t, 2, command.Envelope.TaskBudget.ModelCalls)
		require.Equal(t, baselineCalls+3, calls.Load())
		child, err := app.store.AuthoringDraft(actor, owner, created.Conversation.ID, command.ToolKey)
		require.NoError(t, err)
		intentFact, err := a.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, command.Route.InvocationID)
		require.NoError(t, err)
		childFact, err := a.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, child.InvocationID)
		require.NoError(t, err)
		require.Equal(t, aicapability.OperationAIWorkbenchChatIntent, intentFact.Operation)
		require.Equal(t, aicapability.OperationAIWorkbenchSkillAuthoring, childFact.Operation)
		require.Equal(t, child.InputHash, childFact.InputHash)
		require.Equal(t, aicapability.InvocationSucceeded, childFact.Outcome)
		require.LessOrEqual(t, int64(intentFact.TotalTokens+childFact.TotalTokens), command.Envelope.TaskBudget.Tokens)

		totalTokens := a.config.Limits.Tokens
		a.config.Limits.Tokens = int64(intentFact.TotalTokens) + childFact.MaximumPromptTokens
		tightKey := uuid.NewString()
		tight := call("POST", path, tightKey, request, http.StatusConflict)
		require.Contains(t, string(tight), "CONTENT_QUOTE_LIMIT")
		require.Equal(t, baselineCalls+4, calls.Load(), "only the intent fits the original task authorization")
		partial, err := app.store.ReadChatTurn(actor, owner, created.Conversation.ID, tightKey, identity.EffectiveMemberID)
		require.NoError(t, err)
		require.Equal(t, "PENDING", partial.ToolState)
		require.Empty(t, partial.ToolKey)
		a.config.Limits.Tokens = totalTokens
		call("POST", path, tightKey, request, http.StatusConflict)
		require.Equal(t, baselineCalls+4, calls.Load(), "increasing current limits does not enlarge the frozen authorization")

		a.config.Limits.ModelCalls = 1
		replay, same := submit(key, request)
		require.Equal(t, automatic, replay)
		require.Equal(t, child.Key, same.ToolKey)
		require.Equal(t, baselineCalls+4, calls.Load(), "same key reads the original child after limits shrink")
		explicit, manual := submit(uuid.NewString(), aiworkbench.ChatTurnInput{Content: "保留核对后的型号", Skill: automatic.Skill})
		require.Equal(t, "COMPLETE", explicit.State)
		require.Contains(t, string(explicit.Authoring), "fixture-title")
		require.Empty(t, manual.Route.InvocationID)
		require.Equal(t, baselineCalls+5, calls.Load(), "explicit selection uses the sole authorized call")
		// Interrupt once before binding and again before the first dispatch.
		// Reading either state must leave the original authorization untouched.
		interrupted := aiworkbench.ChatTurnInput{Content: "标题只使用核实过的颜色", Skill: automatic.Skill}
		pendingKey := uuid.NewString()
		pendingTurn, err := (workbenchChatTurnRoutes{app: app}).Submit(actor, owner, created.Conversation.ID, pendingKey, identity.EffectiveMemberID, interrupted)
		require.NoError(t, err)
		require.Equal(t, "PENDING", pendingTurn.ToolState)
		originalPath := path + "/" + pendingKey
		var unbound map[string]any
		require.NoError(t, json.Unmarshal(call("GET", originalPath, "", nil, 200), &unbound))
		require.Equal(t, interrupted.Content, unbound["requirement"])
		require.NotContains(t, unbound, "authoring")
		boundTurn, err := (workbenchChatTurnSkills{app: app}).Bind(actor, pendingTurn)
		require.NoError(t, err)
		require.Equal(t, "BOUND", boundTurn.ToolState)
		var bound aiworkbench.ChatTurnResult
		require.NoError(t, json.Unmarshal(call("GET", originalPath, "", nil, 200), &bound))
		require.Equal(t, "PROCESSING", bound.State)
		require.Contains(t, string(bound.Authoring), boundTurn.ToolKey)
		require.Equal(t, baselineCalls+5, calls.Load(), "GET cannot start the model")
		for range 2 {
			var recovered aiworkbench.ChatTurnResult
			require.NoError(t, json.Unmarshal(call("POST", originalPath+"/recover", "", nil, 200), &recovered))
			require.Equal(t, "COMPLETE", recovered.State)
			require.Contains(t, string(recovered.Authoring), boundTurn.ToolKey)
			require.Contains(t, string(recovered.Authoring), interrupted.Content)
			require.Equal(t, baselineCalls+6, calls.Load(), "only the unclaimed original child can run")
		}
		if ownedRuntime {
			require.Zero(t, child.MaximumPoints)
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, f.owner))
		} else {
			require.Positive(t, child.MaximumPoints)
			require.LessOrEqual(t, intentFact.EstimatedCostMicros+childFact.EstimatedCostMicros, command.Envelope.TaskBudget.CostMicros)
			for _, invocation := range []string{intentFact.InvocationID, childFact.InvocationID} {
				settlement, err := a.points.InspectModelInvocationReservation(ctx, owner.OrganizationID, invocation)
				require.NoError(t, err)
				require.Equal(t, "committed", settlement.State)
				require.NotNil(t, settlement.SettlementOperationID)
			}
		}
		return
	}
	if miniAllocation {
		a.config.Limits.ModelCalls = 3
		owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		identity, ok := authidentity.AuthenticatedIdentityFromContext(actor)
		require.True(t, ok)
		ledgerBefore := snapshotOwnedChannelPointLedger(t, f.owner)
		product := collection.OwnProduct{Title: "Saved insulated bottle", Description: "An insulated 600 mL bottle."}
		saved, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &product})
		require.NoError(t, err)
		source, err := a.ownSource(actor, identity, saved.ItemID, nil)
		require.NoError(t, err)
		title := aiworkbench.TaskSelection{
			Subject: aiworkbench.Subject{Kind: source.Binding.ContextKind, ID: source.Binding.ContextID,
				CatalogVersion: source.Binding.CatalogVersion, PublicationID: source.Binding.PublicationID},
			Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
		}
		if contentFixture != nil && contentFixture.ownTitleWire != nil {
			exerciseOwnTitleRevisions(t, f, server, title, contentFixture.ownTitleWire, calls, sharedPlannerCalls)
			// Title review may have published a newer revision. Pick the same
			// product through Chat again before starting the description task.
			var current struct{ Subject aiworkbench.Subject }
			require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", workbenchSubjectBase+"/own_product/"+title.Subject.ID, "", "", 200), &current))
			require.Equal(t, title.Subject.Kind, current.Subject.Kind)
			require.Equal(t, title.Subject.ID, current.Subject.ID)
			title.Subject = current.Subject
			exerciseOwnDescriptionRevisions(t, server, title, contentFixture.ownTitleWire, calls, sharedPlannerCalls)
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, f.owner))
			return
		}
		goal := miniAllocationFixtureGoal
		if strings.HasSuffix(t.Name(), "/enterprise_description") {
			goal = miniDescriptionGoal
			title.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}
		}
		if scoped != nil {
			scoped.expected.Store(agentconfig.ContentPurpose(title.Parameters))
		}
		plan := func() (string, string, aicapability.InvocationRecord) {
			t.Helper()
			var created struct{ Conversation aiworkbench.Conversation }
			createBody := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(createBody), 200), &created))
			path, key := workbenchChatBase+"/"+created.Conversation.ID, uuid.NewString()
			message := workbenchMessageBody{Content: goal, TaskSelection: &title, BudgetVersion: aicapability.AuthorizedTextBudgetVersion}
			var result struct{ ProposalID string }
			raw := call("POST", path+"/messages", key, message, 200)
			require.NoError(t, json.Unmarshal(raw, &result))
			require.NotEmpty(t, result.ProposalID, string(raw))
			command, err := app.store.GetCommand(actor, owner, key)
			require.NoError(t, err)
			model, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
			require.NoError(t, err)
			require.Equal(t, aicapability.MiniTextAllocationV1, model.AllocationVersion)
			fact, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, command.PlannerInvocationID)
			require.NoError(t, err)
			require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
			require.JSONEq(t, string(raw), string(call("POST", path+"/messages", key, message, 200)))
			return path, result.ProposalID, fact
		}
		path, proposal, full := plan()
		require.EqualValues(t, 512, full.MaximumCompletionTokens)
		confirm, key := path+"/proposals/"+proposal+"/confirm", uuid.NewString()
		var receipt struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", confirm, key, nil, 200), &receipt))
		require.True(t, receipt.Task.CanReview, receipt.Task.Reason)
		stored, err := app.store.GetTask(actor, owner, receipt.Task.ID)
		require.NoError(t, err)
		run, err := app.taskProjectionReader().Read(actor, owner, stored)
		require.NoError(t, err)
		require.NotNil(t, run.Run)
		require.Equal(t, a.config.Limits.Tokens-int64(full.TotalTokens), run.Run.State.Request.Limits.Tokens)
		snapshot, err := configuration.LoadSnapshot(actor, agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}, run.Run.State.Request.ConfigurationSnapshotRef)
		require.NoError(t, err)
		require.Equal(t, aicapability.MiniTextAllocationV1, snapshot.TextAllocationVersion)
		require.EqualValues(t, 2, calls.Load())
		call("POST", confirm, key, nil, 200)
		require.EqualValues(t, 2, calls.Load())

		if goal == miniDescriptionGoal {
			require.True(t, ownedRuntime)
			require.False(t, run.Run.State.Request.RuntimeVersion.UsesNativeContentADK())
			var reviewed struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+stored.ID+"/review", uuid.NewString(), nil, 200), &reviewed))
			p, err := app.store.GetProposal(actor, owner, proposal)
			require.NoError(t, err)
			require.True(t, p.ContentSelection.DescriptionOnly())
			check := func() {
				t.Helper()
				var page struct{ ContentReviewLinks []chatContentReviewLink }
				require.NoError(t, json.Unmarshal(call("GET", path, "", nil, 200), &page))
				require.Equal(t, []chatContentReviewLink{{AssistantMessageID: p.AssistantMessageID, ProposalID: proposal, TaskID: stored.ID, ReviewID: reviewed.Task.ReviewID}}, page.ContentReviewLinks)
			}
			check()
			candidate := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
			accepted := titleDecision(t, server, candidate, "accept", "admin", "", 200)
			applied := titleApply(t, server, accepted, uuid.NewString(), 200)
			require.NotNil(t, applied.Receipt)
			check()
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, f.owner))
			require.EqualValues(t, 1, sharedPlannerCalls.Load())
			require.EqualValues(t, 2, calls.Load())
			return
		}
		baseline := a.config.Limits
		a.config.Limits.Tokens = full.MaximumPromptTokens + 80
		_, _, smaller := plan()
		a.config.Limits = baseline
		require.Positive(t, smaller.MaximumCompletionTokens)
		require.Less(t, smaller.MaximumCompletionTokens, full.MaximumCompletionTokens)
		require.Equal(t, full.MaximumPromptTokens+80, smaller.MaximumPromptTokens+smaller.MaximumCompletionTokens)
		require.EqualValues(t, 2, sharedPlannerCalls.Load())
		if ownedRuntime {
			require.Equal(t, aicapability.ModelUsageOnly, smaller.BillingMode)
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, f.owner))
		} else {
			reservation, err := a.points.InspectModelInvocationReservation(actor, owner.OrganizationID, smaller.InvocationID)
			require.NoError(t, err)
			require.Equal(t, "committed", reservation.State)
		}
		// Simulate a qualified channel changing after planning was sent but before a proposal is stored.
		var changedConversation struct{ Conversation aiworkbench.Conversation }
		createBody := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(createBody), 200), &changedConversation))
		originalSelect := a.selectTitleProfile
		beforeSwitch := sharedPlannerCalls.Load()
		a.selectTitleProfile = func(ctx context.Context, org string) (aicapability.ModelProfile, error) {
			profile, err := originalSelect(ctx, org)
			if sharedPlannerCalls.Load() > beforeSwitch {
				profile.ConnectionID = aicapability.ScopedCommandID("uc-", "fixture", org, "admin", "different-official-mini")
			}
			return profile, err
		}
		defer func() { a.selectTitleProfile = originalSelect }()
		message, err := json.Marshal(workbenchMessageBody{Content: miniAllocationFixtureGoal, TaskSelection: &title,
			BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
		require.NoError(t, err)
		switchPath, switchKey := workbenchChatBase+"/"+changedConversation.Conversation.ID+"/messages", uuid.NewString()
		status, raw, err := acquisitionHTTPRequest(server, "POST", switchPath, "admin", "B", switchKey, string(message))
		require.NoError(t, err)
		require.True(t, status == http.StatusOK || status == http.StatusAccepted || status == http.StatusConflict, string(raw))
		var switched struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(raw, &switched))
		require.Empty(t, switched.ProposalID, string(raw))
		switchCommand, err := app.store.GetCommand(actor, owner, switchKey)
		require.NoError(t, err)
		switchFact, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, switchCommand.PlannerInvocationID)
		require.NoError(t, err)
		require.True(t, switchFact.UsageKnown)
		require.Equal(t, aicapability.InvocationSucceeded, switchFact.Outcome)
		require.Equal(t, switchCommand.InputHash, switchFact.InputHash)
		replayStatus, replay, err := acquisitionHTTPRequest(server, "POST", switchPath, "admin", "B", switchKey, string(message))
		require.NoError(t, err)
		require.Equal(t, status, replayStatus)
		require.JSONEq(t, string(raw), string(replay))
		require.Equal(t, beforeSwitch+1, sharedPlannerCalls.Load())
		require.EqualValues(t, 2, calls.Load())
		if ownedRuntime {
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, f.owner))
		} else {
			settlement, err := a.points.InspectModelInvocationReservation(actor, owner.OrganizationID, switchFact.InvocationID)
			require.NoError(t, err)
			require.Equal(t, "committed", settlement.State)
		}
		return
	}
	if officialEstimate && strings.Contains(t.Name(), "Issue1783GenerationAdmissionHTTP") {
		identity, ok := authidentity.AuthenticatedIdentityFromContext(actor)
		require.True(t, ok)
		variants := make([]collection.OwnVariant, 30)
		for i := range variants {
			sku := fmt.Sprintf("rivet-%02d", i+1)
			variants[i] = collection.OwnVariant{
				SourceID: sku, SKU: sku, Currency: "CNY", Title: "Stainless steel drink bottle",
				Attributes: map[string]string{
					"容量": fmt.Sprintf("%d mL", 450+25*i),
					"外观": fmt.Sprintf("色号%02d，哑光，按仓库已核对规格名称", i+1),
					"尺寸": fmt.Sprintf("%d cm 高，65 mm 直径，旋纹瓶口", 17+i),
				},
			}
		}
		product := collection.OwnProduct{Title: "Adopted Title: Rivet Stainless Steel Bottle",
			Description: "已核实均为304不锈钢，所列容量对应各自规格。手洗瓶身及瓶盖。型号 RIVET-C1。", Variants: variants}
		saved, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &product})
		require.NoError(t, err)
		source, err := a.ownSource(actor, identity, saved.ItemID, nil)
		require.NoError(t, err)
		target := aiworkbench.TaskSelection{Subject: aiworkbench.Subject{
			Kind: source.Binding.ContextKind, ID: source.Binding.ContextID,
			CatalogVersion: source.Binding.CatalogVersion, PublicationID: source.Binding.PublicationID,
		}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}
		if strings.HasSuffix(t.Name(), "/project") {
			runProjectExecutionFixture(t, actor, f.owner, routes, deps, auth, app, target, calls, planningCalls, false, nil)
			return
		}
		var created struct{ Conversation aiworkbench.Conversation }
		create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), create)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, code, string(raw))
		require.NoError(t, json.Unmarshal(raw, &created))
		path := workbenchChatBase + "/" + created.Conversation.ID
		message := workbenchMessageBody{Content: "Write an English product description using all saved bottle sizes and sources.",
			TaskSelection: &target, BudgetVersion: aicapability.AuthorizedTextBudgetVersion}
		body, err := json.Marshal(message)
		require.NoError(t, err)
		key := uuid.NewString()
		before := calls.Load()
		code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/messages", "admin", "B", key, string(body))
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, code, "provider sends=%d response=%s", calls.Load()-before, raw)
		require.EqualValues(t, before+1, calls.Load())
		var proposal struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(raw, &proposal))
		require.NotEmpty(t, proposal.ProposalID, string(raw))
		var confirmed struct{ Task workbenchTaskView }
		raw = call("POST", path+"/proposals/"+proposal.ProposalID+"/confirm", uuid.NewString(), nil, http.StatusOK)
		require.NoError(t, json.Unmarshal(raw, &confirmed))
		require.Equal(t, aiworkbench.TaskWaitingConfirmation, confirmed.Task.State, confirmed.Task.Reason)
		var reviewed struct{ Task workbenchTaskView }
		raw = call("POST", workbenchTaskBase+"/"+confirmed.Task.ID+"/review", uuid.NewString(), nil, http.StatusOK)
		require.NoError(t, json.Unmarshal(raw, &reviewed))
		require.NotEmpty(t, reviewed.Task.ReviewID)
		require.EqualValues(t, before+2, calls.Load())
		return
	}
	if strings.HasPrefix(t.Name(), "TestBailianStrictSharedPlanningOutgrowsRetiredProfile") {
		variants := make([]collection.OwnVariant, 0, 3)
		for _, sku := range []string{"fixture-black-m", "fixture-black-l", "fixture-white-m"} {
			variants = append(variants, collection.OwnVariant{SourceID: sku, SKU: sku, Currency: "CNY",
				Attributes: map[string]string{"material": "cotton jersey", "fit": "standard"}})
		}
		identity, ok := authidentity.AuthenticatedIdentityFromContext(actor)
		require.True(t, ok)
		product := collection.OwnProduct{Title: "Saved crew neck garment", Description: "Cotton jersey. Machine wash cold.", Variants: variants}
		saved, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &product})
		require.NoError(t, err)
		source, err := a.ownSource(actor, identity, saved.ItemID, nil)
		require.NoError(t, err)
		target := aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: source.Binding.ContextKind, ID: source.Binding.ContextID,
			CatalogVersion: source.Binding.CatalogVersion, PublicationID: source.Binding.PublicationID}, Capability: aiworkbench.ContentTaskKind,
			Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}
		var created struct{ Conversation aiworkbench.Conversation }
		create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(create), 200), &created))
		path := workbenchChatBase + "/" + created.Conversation.ID
		message := workbenchMessageBody{Content: "Draft the saved garment description. " + strings.Repeat("Keep all verified SKU and fabric details. ", 57),
			TaskSelection: &target, BudgetVersion: aicapability.AuthorizedTextBudgetVersion}
		owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		var queued struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(create), 200), &queued))
		oldKey := uuid.NewString()
		old := workbenchMessageBody{Content: "Describe the saved garment.", TaskSelection: &target, BudgetVersion: aicapability.AuthorizedTextBudgetVersion}
		input := old.input()
		limits := a.config.PlatformChannels.BailianTextEvidence[0].PurposeLimits
		staged := func() aiworkbench.PlanningCommand {
			savedLimit := limits[0]
			defer func() { limits[0] = savedLimit }()
			limits[0].MaximumPromptTokens, limits[0].MaximumCompletionTokens = 2400, 400
			prepare, err := app.plan.Admission(actor, owner, queued.Conversation.ID, input)
			require.NoError(t, err)
			command, _, err := app.store.AppendUser(actor, owner, queued.Conversation.ID, oldKey, input, prepare)
			require.NoError(t, err)
			require.Equal(t, aiworkbench.PlanningReadyToDispatch, command.State)
			frozen, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
			require.NoError(t, err)
			require.False(t, frozen.Budget.StrictProductPlanning)
			return command
		}()
		ledger := snapshotOwnedChannelPointLedger(t, f.owner)
		originalCalls := calls.Load()
		var oldReplay struct{ State aiworkbench.PlanningState }
		oldRaw := call("POST", workbenchChatBase+"/"+queued.Conversation.ID+"/messages", oldKey, old, 200)
		require.NoError(t, json.Unmarshal(oldRaw, &oldReplay))
		require.Equal(t, aiworkbench.PlanningFailedBeforeDispatch, oldReplay.State)
		original, err := app.store.GetCommand(actor, owner, oldKey)
		require.NoError(t, err)
		require.Equal(t, staged.InputHash, original.InputHash)
		require.Equal(t, staged.PlannerInvocationID, original.PlannerInvocationID)
		require.EqualValues(t, originalCalls, calls.Load())
		require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.owner))

		key, before := uuid.NewString(), calls.Load()
		var result struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(call("POST", path+"/messages", key, message, 200), &result))
		require.NotEmpty(t, result.ProposalID)
		require.EqualValues(t, before+1, calls.Load())
		command, err := app.store.GetCommand(actor, owner, key)
		require.NoError(t, err)
		fact, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, command.PlannerInvocationID)
		require.NoError(t, err)
		require.Greater(t, fact.MaximumPromptTokens, int64(2400))
		require.EqualValues(t, 720, fact.MaximumCompletionTokens)
		require.Contains(t, string(call("POST", path+"/messages", key, message, 200)), result.ProposalID)
		require.EqualValues(t, before+1, calls.Load())
		var confirmed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", path+"/proposals/"+result.ProposalID+"/confirm", uuid.NewString(), nil, 200), &confirmed))
		require.True(t, confirmed.Task.CanReview, confirmed.Task.Reason)
		var reviewed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+confirmed.Task.ID+"/review", uuid.NewString(), nil, 200), &reviewed))
		require.NotEmpty(t, reviewed.Task.ReviewID)
		require.EqualValues(t, before+2, calls.Load())
		var narrowed struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(create), 200), &narrowed))
		narrowedKey := uuid.NewString()
		func() {
			previousTokens := a.config.Limits.Tokens
			defer func() { a.config.Limits.Tokens = previousTokens }()
			a.config.Limits.Tokens = fact.MaximumPromptTokens + 70
			var narrowedPlan struct{ ProposalID string }
			raw := call("POST", workbenchChatBase+"/"+narrowed.Conversation.ID+"/messages", narrowedKey, message, 200)
			require.NoError(t, json.Unmarshal(raw, &narrowedPlan))
			require.NotEmpty(t, narrowedPlan.ProposalID)
		}()
		narrowedCommand, err := app.store.GetCommand(actor, owner, narrowedKey)
		require.NoError(t, err)
		narrowedFact, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, narrowedCommand.PlannerInvocationID)
		require.NoError(t, err)
		require.Equal(t, fact.MaximumPromptTokens, narrowedFact.MaximumPromptTokens)
		require.EqualValues(t, 70, narrowedFact.MaximumCompletionTokens)
		require.EqualValues(t, before+3, calls.Load())
		// Ordinary titles stay on the pre-existing narrow profile, even with a dynamic request.
		title := target
		title.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
		outOfScope := message
		outOfScope.TaskSelection = &title
		call("POST", path+"/messages", uuid.NewString(), outOfScope, 413)
		require.EqualValues(t, before+3, calls.Load())
		runProjectExecutionFixture(t, actor, f.owner, routes, deps, auth, app, title, calls, planningCalls, false, nil)
		return
	}
	if strings.HasPrefix(t.Name(), "TestUnifiedSavedProductContentHTTP") {
		runProjectExecutionFixture(t, actor, f.owner, routes, deps, auth, app, selected, calls, planningCalls, false, nil)
		return
	}

	if sharedPlanning {
		if officialEstimate {
			runProjectExecutionFixture(t, actor, f.owner, routes, deps, auth, app, selected, calls, planningCalls, false, nil)
			return
		}
		if selectSharedPlanning != nil {
			t.Run("ordinary description evidence too large for generation", func(t *testing.T) {
				identity, ok := authidentity.AuthenticatedIdentityFromContext(actor)
				require.True(t, ok)
				product := collection.OwnProduct{Title: "Saved bottle with extensive instructions",
					Description: strings.Repeat("Only use the recorded bottle specifications. ", 168)}
				saved, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &product})
				require.NoError(t, err)
				source, err := a.ownSource(actor, identity, saved.ItemID, nil)
				require.NoError(t, err)
				selection := aiworkbench.TaskSelection{
					Subject: aiworkbench.Subject{Kind: source.Binding.ContextKind, ID: source.Binding.ContextID,
						CatalogVersion: source.Binding.CatalogVersion, PublicationID: source.Binding.PublicationID},
					Capability: aiworkbench.ContentTaskKind,
					Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true},
				}
				create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
				status, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), create)
				require.NoError(t, err)
				require.Equal(t, http.StatusOK, status, string(raw))
				var created struct{ Conversation aiworkbench.Conversation }
				require.NoError(t, json.Unmarshal(raw, &created))
				beforeCalls := calls.Load()
				beforeLedger := snapshotOwnedChannelPointLedger(t, f.owner)
				result := call("POST", workbenchChatBase+"/"+created.Conversation.ID+"/messages", uuid.NewString(),
					workbenchMessageBody{Content: "Write an English product description using the saved facts.", TaskSelection: &selection, BudgetVersion: aicapability.AuthorizedTextBudgetVersion}, http.StatusRequestEntityTooLarge)
				require.JSONEq(t, `{"code":"CONTENT_INPUT_TOO_LARGE","messageAccepted":false}`, string(result))
				require.Equal(t, beforeCalls, calls.Load())
				require.Equal(t, beforeLedger, snapshotOwnedChannelPointLedger(t, f.owner))
			})
		}
		checkSharedProductPlanning(t, actor, server, app, selected, f.grants, calls, selectSharedPlanning)
		if selectSharedPlanning != nil {
			selectSharedPlanning(t, "first")
		}
		runProjectExecutionFixture(t, actor, f.owner, routes, deps, auth, app, selected, calls, planningCalls, false, selectSharedPlanning)
		return
	}
	if a.config.PlatformChannels != nil && a.config.PlatformChannels.DescriptionPilot != nil {
		testDescriptionPilotViaWorkbench(t, server, app, selected, calls, pilotScenario)
		return
	}
	if qwenDaily {
		identity, ok := authidentity.AuthenticatedIdentityFromContext(actor)
		require.True(t, ok)
		captured, err := a.currentAcquisitionBinding(actor, identity, operationID, "product")
		require.NoError(t, err)
		acquired := selected
		acquired.Subject = aiworkbench.Subject{Kind: captured.ContextKind, ID: captured.ContextID, CatalogVersion: captured.CatalogVersion, PublicationID: captured.PublicationID}
		require.NotNil(t, kf)
		template, e := configuration.Execute(ctx, agentconfig.Command{
			Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, Key: uuid.NewString(),
			AgentID: agentconfig.ContentAgentID, Operation: "create-template",
			Input: agentconfig.TemplateInput{Name: "English content", TargetPlatform: "product",
				Content: &agentconfig.ContentTemplate{Schema: agentconfig.ContentParameterSchema, Selection: selected.Parameters}},
		})
		require.NoError(t, e)
		if !qwenEstimate {
			if validateSkillEstimate := testBailianDailyWorkbench(t, actor, server, app, selected, acquired, template, kf, calls); validateSkillEstimate != nil {
				// Complete the existing Workbench fixture before charging its separate
				// estimate cases or leaving an unresolved risk hold.
				defer validateSkillEstimate()
			}
			t.Run("structured project planning", func(t *testing.T) {
				variants := make([]collection.OwnVariant, 72)
				for i := range variants {
					sku := "fixture-bottle-" + strconv.Itoa(i+1)
					variants[i] = collection.OwnVariant{SourceID: sku, SKU: sku, Title: "600 mL insulated bottle", Currency: "CNY",
						Attributes: map[string]string{"finish": "brushed stainless steel", "capacity": "600 mL"}}
				}
				selectedFor := func(product collection.OwnProduct) aiworkbench.TaskSelection {
					saved, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &product})
					require.NoError(t, err)
					source, err := a.ownSource(actor, identity, saved.ItemID, nil)
					require.NoError(t, err)
					return aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: source.Binding.ContextKind, ID: source.Binding.ContextID,
						CatalogVersion: source.Binding.CatalogVersion, PublicationID: source.Binding.PublicationID},
						Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}}
				}
				manySKUs := selectedFor(collection.OwnProduct{Title: "Many saved bottle variants", Variants: variants})
				longDescription := selectedFor(collection.OwnProduct{Title: "Product with a long description",
					Description: strings.Repeat("Saved stainless steel product description. ", 135)})
				testProjectExecutionThroughOwners(t, actor, f.owner, routes, deps, auth, app, selected, calls, planningCalls, true, manySKUs, longDescription)
			})
		}
		t.Run("ordinary product facts planning", func(t *testing.T) {
			variants := []collection.OwnVariant{
				{SourceID: "black-m", SKU: "black-m", Currency: "CNY", Attributes: map[string]string{"color": "black", "size": "M"}},
				{SourceID: "black-l", SKU: "black-l", Currency: "CNY", Attributes: map[string]string{"color": "black", "size": "L"}},
				{SourceID: "white-m", SKU: "white-m", Currency: "CNY", Attributes: map[string]string{"color": "white", "size": "M"}},
			}
			product := collection.OwnProduct{Title: "Saved crew neck shirt", Description: `Cotton jersey with a "ribbed" crew neck. Saved care: machine wash cold.`, Variants: variants}
			saved, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &product})
			require.NoError(t, err)
			source, err := a.ownSource(actor, identity, saved.ItemID, nil)
			require.NoError(t, err)
			factsSelection := aiworkbench.TaskSelection{
				Subject: aiworkbench.Subject{Kind: source.Binding.ContextKind, ID: source.Binding.ContextID,
					CatalogVersion: source.Binding.CatalogVersion, PublicationID: source.Binding.PublicationID},
				Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true},
			}
			createBody := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), createBody)
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var created struct{ Conversation aiworkbench.Conversation }
			require.NoError(t, json.Unmarshal(raw, &created))
			path := workbenchChatBase + "/" + created.Conversation.ID + "/messages"
			key := uuid.NewString()
			baselineCalls := calls.Load()
			baselineLedger := snapshotOwnedChannelPointLedger(t, f.owner)
			rejected := workbenchMessageBody{Content: strings.Repeat("Keep saved garment facts. ", 60), TaskSelection: &factsSelection, BudgetVersion: aicapability.AuthorizedTextBudgetVersion}
			if !qwenEstimate {
				require.JSONEq(t, `{"code":"INPUT_TOO_LARGE","messageAccepted":false}`, string(call("POST", path, key, rejected, 413)))
			}
			require.Equal(t, baselineCalls, calls.Load())
			require.Equal(t, baselineLedger, snapshotOwnedChannelPointLedger(t, f.owner))

			message := workbenchMessageBody{Content: "Plan an English description for the saved crew neck shirt.", TaskSelection: &factsSelection}
			if qwenEstimate {
				message.Content += strings.Repeat(" 保留所有已保存规格，准确描述面料和洗涤说明。", 38)
			}
			// An abandoned estimate-only request is rejected even when this
			// fixture serves the same business purpose under a fixed contract.
			call("POST", path, key, message, 409)
			require.Equal(t, baselineCalls, calls.Load())
			require.Equal(t, baselineLedger, snapshotOwnedChannelPointLedger(t, f.owner))
			message.BudgetVersion = aicapability.AuthorizedTextBudgetVersion
			var result struct {
				ProposalID string
				Proposal   workbenchProposalCard
			}
			require.NoError(t, json.Unmarshal(call("POST", path, key, message, 200), &result))
			require.NotEmpty(t, result.ProposalID)
			owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
			command, err := app.store.GetCommand(ctx, owner, key)
			require.NoError(t, err)
			require.EqualValues(t, 1, command.SourceSequence, "the rejected draft did not enter history")
			model, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
			require.NoError(t, err)
			profile := model.Profile
			if qwenEstimate {
				fact, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, command.PlannerInvocationID)
				require.NoError(t, err)
				require.EqualValues(t, aicapability.BailianPlanningInputCap, profile.MaximumPromptTokens)
				require.Greater(t, fact.TextEstimate.EstimatedInput, profile.MaximumPromptTokens)
			}
			require.Equal(t, aicapability.BailianGeneralProductFactsPolicy, profile.AdapterPolicyVersion)
			if a.config.PlatformChannels.BailianTextEvidence[0].TextCapacity.Valid() {
				require.True(t, model.Budget.Capacity.Valid(), "the normal description command must freeze the dynamic quote")
			}
			proposal, err := app.store.GetProposal(ctx, owner, result.ProposalID)
			require.NoError(t, err)
			require.Equal(t, &factsSelection, proposal.Selection())
			if qwenEstimate {
				fact, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, command.PlannerInvocationID)
				require.NoError(t, err)
				require.Equal(t, model.Budget.TokensRemaining-int64(fact.TotalTokens), proposal.ExecutionLimits.Tokens)
				require.Equal(t, model.Budget.CostMicrosRemaining-fact.EstimatedCostMicros, proposal.ExecutionLimits.CostMicros)
				require.True(t, result.Proposal.ExecutionAuthorized, result.Proposal.ModeUnavailableReason)
				require.Equal(t, proposal.ExecutionLimits.Tokens, result.Proposal.MaximumTokens)
				require.Equal(t, proposal.ExecutionLimits.CostMicros, result.Proposal.MaximumCostMicros)
			}
			replay := call("POST", path, key, message, 200)
			require.Contains(t, string(replay), result.ProposalID)
			require.Equal(t, baselineCalls+1, calls.Load(), "replaying the same request must only read the saved proposal")
			if model.Budget.Capacity.Valid() {
				executionModel, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
				require.NoError(t, err)
				require.Equal(t, model.Budget.Capacity, executionModel.Capacity)
				require.EqualValues(t, 280, executionModel.Capacity.OutputTokens)
				confirm := workbenchChatBase + "/" + created.Conversation.ID + "/proposals/" + result.ProposalID + "/confirm"
				confirmKey := uuid.NewString()
				if qwenEstimate {
					legacyPlan := model
					legacyPlan.Version = ""
					legacy, err := legacyPlan.Encode()
					require.NoError(t, err)
					setPlanningProfile := func(profile []byte) {
						update := f.owner.Exec(`UPDATE ai_workbench.commands SET planner_model_profile = ?::jsonb
							WHERE organization_id = 'B' AND actor_id = 'admin' AND idempotency_key = ?`, string(profile), key)
						require.NoError(t, update.Error)
						require.EqualValues(t, 1, update.RowsAffected)
					}
					before := snapshotOwnedChannelPointLedger(t, f.owner)
					setPlanningProfile(legacy)
					require.Contains(t, string(call("POST", confirm, confirmKey, nil, 409)), "PROPOSAL_STALE")
					spent, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, command.PlannerInvocationID)
					require.NoError(t, err)
					exhausted := model
					exhausted.Budget.TokensRemaining = int64(spent.TotalTokens)
					exhaustedProfile, err := exhausted.Encode()
					require.NoError(t, err)
					setPlanningProfile(exhaustedProfile)
					require.Contains(t, string(call("POST", confirm, confirmKey, nil, 409)), "CONTENT_QUOTE_LIMIT")
					setPlanningProfile(command.ModelProfile)
					reservation, err := a.points.InspectModelInvocationReservation(actor, owner.OrganizationID, command.PlannerInvocationID)
					require.NoError(t, err)
					setReservationState := func(state string) {
						update := f.owner.Exec(`UPDATE saas_organization_resource_reservations SET state = ?
							WHERE organization_id = ? AND reservation_id = ?`, state, owner.OrganizationID, reservation.ReservationID)
						require.NoError(t, update.Error)
						require.EqualValues(t, 1, update.RowsAffected)
					}
					setReservationState("reconciliation_required")
					require.Contains(t, string(call("POST", confirm, confirmKey, nil, 503)), "DEPENDENCY_UNAVAILABLE")
					pending, err := a.points.InspectModelInvocationReservation(actor, owner.OrganizationID, command.PlannerInvocationID)
					require.NoError(t, err)
					require.Equal(t, "reconciliation_required", pending.State)
					setReservationState(reservation.State)
					require.Equal(t, baselineCalls+1, calls.Load())
					require.Equal(t, before, snapshotOwnedChannelPointLedger(t, f.owner))
				}

				var confirmed struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(call("POST", confirm, confirmKey, nil, 200), &confirmed))
				require.True(t, confirmed.Task.CanReview, confirmed.Task.Reason)
				task, err := app.store.GetTask(ctx, owner, confirmed.Task.ID)
				require.NoError(t, err)
				snapshot, err := a.configuration.LoadSnapshot(actor, agent.Scope{OrganizationID: "B", ActorID: "admin"}, task.ConfigurationSnapshotRef)
				require.NoError(t, err)
				require.Equal(t, executionModel.Capacity, snapshot.DynamicTextCapacity)
				if qwenEstimate {
					require.Equal(t, proposal.ExecutionLimits, snapshot.Request.Limits, "the Run must enforce the same remainder shown before confirmation")
				} else {
					usage, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, command.PlannerInvocationID)
					require.NoError(t, err)
					require.True(t, usage.UsageKnown)
					require.Positive(t, usage.TotalTokens)
					require.Equal(t, aicapability.WorkbenchTaskBudgetVersion, snapshot.Request.BudgetVersion)
					require.Equal(t, a.config.Limits.Tokens-int64(usage.TotalTokens), snapshot.Request.Limits.Tokens)
					require.Equal(t, a.config.Limits.CostMicros-usage.EstimatedCostMicros, snapshot.Request.Limits.CostMicros)
					require.Equal(t, a.config.Limits.ModelCalls-1, snapshot.Request.Limits.ModelCalls)
				}
				var reviewed struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+task.ID+"/review", uuid.NewString(), nil, 200), &reviewed))
				result := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
				require.Equal(t, "pending", result.State)
				require.NotNil(t, result.Content)
				require.Len(t, result.Content.After, 1)
				require.Equal(t, "description", result.Content.After[0].Field)
				require.Equal(t, baselineCalls+2, calls.Load())
				titleSelection := factsSelection
				titleSelection.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
				titleRequest := workbenchMessageBody{
					Content:       "Plan an English title for the saved crew neck shirt.",
					TaskSelection: &titleSelection, BudgetVersion: aicapability.AuthorizedTextBudgetVersion,
				}
				var titleConversation struct{ Conversation aiworkbench.Conversation }
				titleCreateBody := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
				titleCode, titleRaw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), titleCreateBody)
				require.NoError(t, err)
				require.Equal(t, 200, titleCode, string(titleRaw))
				require.NoError(t, json.Unmarshal(titleRaw, &titleConversation))
				titlePath := workbenchChatBase + "/" + titleConversation.Conversation.ID
				var titlePlan struct{ ProposalID string }
				require.NoError(t, json.Unmarshal(call("POST", titlePath+"/messages", uuid.NewString(), titleRequest, 200), &titlePlan))
				require.NotEmpty(t, titlePlan.ProposalID)
				saveTitle := titlePath + "/proposals/" + titlePlan.ProposalID + "/confirm"
				var titleTask struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(call("POST", saveTitle, uuid.NewString(), nil, 200), &titleTask))
				require.True(t, titleTask.Task.CanReview, titleTask.Task.Reason)
				frozenTitle, err := app.store.GetTask(actor, owner, titleTask.Task.ID)
				require.NoError(t, err)
				titleConfig, err := a.configuration.LoadSnapshot(actor, agent.Scope{OrganizationID: "B", ActorID: "admin"}, frozenTitle.ConfigurationSnapshotRef)
				require.NoError(t, err)
				require.True(t, titleConfig.Request.ContentSelection.TitleOnly())
				require.Equal(t, model.Budget.Capacity, titleConfig.DynamicTextCapacity)
				require.Equal(t, qwenEstimate, titleConfig.DynamicTextCapacity.UsesEstimate())
				require.Equal(t, baselineCalls+4, calls.Load())
				var titleReview struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+titleTask.Task.ID+"/review", uuid.NewString(), nil, 200), &titleReview))
				titleResult := titleCall(t, server, "GET", titleBasePath+"/"+titleReview.Task.ReviewID, "admin", "B", "", "", 200)
				require.Equal(t, "pending", titleResult.State)
				require.NotNil(t, titleResult.Content)
				require.Len(t, titleResult.Content.After, 1)
				require.Equal(t, "title", titleResult.Content.After[0].Field)
				if qwenEstimate {
					// Simulate an acknowledged business confirmation followed by a
					// restart before the original Agent Run has been claimed.
					startKey := uuid.NewString()
					var newPlan struct{ ProposalID string }
					require.NoError(t, json.Unmarshal(call("POST", path, startKey, message, 200), &newPlan))
					stagedPlan, err := app.store.GetProposal(actor, owner, newPlan.ProposalID)
					require.NoError(t, err)
					confirmKey := uuid.NewString()
					prepared, err := app.service.Execute.Prepare(actor, stagedPlan, confirmKey)
					require.NoError(t, err)
					stagedTask, _, err := app.store.Confirm(actor, owner, stagedPlan.ConversationID, stagedPlan.ID, confirmKey, prepared)
					require.NoError(t, err)
					var request agent.Request
					require.NoError(t, json.Unmarshal(stagedTask.ExecutionRequest, &request))
					_, found, err := a.store.Lookup(actor, agent.Scope{OrganizationID: "B", ActorID: "admin"}, request.Binding, request.Key)
					require.NoError(t, err)
					require.False(t, found)
					parent, err := app.store.GetCommand(actor, owner, startKey)
					require.NoError(t, err)
					parentUsage, err := a.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, parent.PlannerInvocationID)
					require.NoError(t, err)
					originalLimit := a.config.Limits.Tokens
					t.Cleanup(func() { a.config.Limits.Tokens = originalLimit })
					a.config.Limits.Tokens = int64(parentUsage.TotalTokens) + 1
					blockedLedger := snapshotOwnedChannelPointLedger(t, f.owner)
					taskStartPath := workbenchTaskBase + "/" + stagedTask.ID + "/start"
					require.Contains(t, string(call("POST", taskStartPath, uuid.NewString(), nil, 409)), "REVISION_MISMATCH")
					require.Equal(t, baselineCalls+5, calls.Load())
					require.Equal(t, blockedLedger, snapshotOwnedChannelPointLedger(t, f.owner))
					a.config.Limits.Tokens = originalLimit
					call("POST", taskStartPath, uuid.NewString(), nil, 200)
					require.Equal(t, baselineCalls+6, calls.Load())

					var memberLimit int64
					require.NoError(t, f.owner.Raw(`SELECT monthly_limit FROM saas_member_ai_point_limits WHERE organization_id = 'B' AND member_id = ?`, identity.EffectiveMemberID).Scan(&memberLimit).Error)
					t.Cleanup(func() {
						require.NoError(t, f.owner.Exec(`UPDATE saas_member_ai_point_limits SET monthly_limit = ? WHERE organization_id = 'B' AND member_id = ?`, memberLimit, identity.EffectiveMemberID).Error)
					})
					require.NoError(t, f.owner.Exec(`UPDATE saas_member_ai_point_limits l SET monthly_limit = m.consumed + m.reserved
						FROM saas_member_ai_point_months m WHERE l.organization_id = 'B' AND l.member_id = ?
						AND l.organization_id = m.organization_id AND l.member_id = m.member_id
						AND m.month_start = date_trunc('month', now() AT TIME ZONE 'UTC')::date`, identity.EffectiveMemberID).Error)
					before := snapshotOwnedChannelPointLedger(t, f.owner)
					require.JSONEq(t, `{"code":"CONTENT_POINTS_INSUFFICIENT","messageAccepted":false}`, string(call("POST", path, uuid.NewString(), message, 409)))
					require.Equal(t, baselineCalls+6, calls.Load())
					require.Equal(t, before, snapshotOwnedChannelPointLedger(t, f.owner))
				}
				if !qwenEstimate {
					var queued struct{ Conversation aiworkbench.Conversation }
					queuedBody := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
					code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), queuedBody)
					require.NoError(t, err)
					require.Equal(t, 200, code, string(raw))
					require.NoError(t, json.Unmarshal(raw, &queued))
					queuedKey := uuid.NewString()
					queuedInput := message.input()
					prepare, err := app.plan.Admission(actor, owner, queued.Conversation.ID, queuedInput)
					require.NoError(t, err)
					staged, _, err := app.store.AppendUser(actor, owner, queued.Conversation.ID, queuedKey, queuedInput, prepare)
					require.NoError(t, err)
					require.Equal(t, aiworkbench.PlanningReadyToDispatch, staged.State)

					original := a.config.Limits.Tokens
					t.Cleanup(func() { a.config.Limits.Tokens = original })
					a.config.Limits.Tokens = 1
					before := snapshotOwnedChannelPointLedger(t, f.owner)
					beforeReplay := calls.Load()
					var result struct{ State aiworkbench.PlanningState }
					raw = call("POST", workbenchChatBase+"/"+queued.Conversation.ID+"/messages", queuedKey, message, 200)
					a.config.Limits.Tokens = original
					require.NoError(t, json.Unmarshal(raw, &result))
					require.Equal(t, aiworkbench.PlanningFailedBeforeDispatch, result.State)
					row, err := app.store.GetCommand(actor, owner, queuedKey)
					require.NoError(t, err)
					require.Equal(t, staged.InputHash, row.InputHash)
					require.Equal(t, staged.PlannerInvocationID, row.PlannerInvocationID)
					require.Equal(t, beforeReplay, calls.Load())
					require.Equal(t, before, snapshotOwnedChannelPointLedger(t, f.owner))
				}
				return
			}

			var member struct{ Limit, Used int64 }
			require.NoError(t, f.owner.Raw(`
				SELECT l.monthly_limit AS "limit", m.consumed + m.reserved AS used
				FROM saas_member_ai_point_limits l JOIN saas_member_ai_point_months m USING (organization_id, member_id)
				WHERE l.organization_id = 'B' AND l.member_id = ? AND m.month_start = date_trunc('month', now() AT TIME ZONE 'UTC')::date
			`, identity.EffectiveMemberID).Scan(&member).Error)
			require.Greater(t, member.Limit, member.Used)
			setLimit := func(amount int64) {
				require.NoError(t, f.owner.Exec("UPDATE saas_member_ai_point_limits SET monthly_limit=? WHERE organization_id='B' AND member_id=?", amount, identity.EffectiveMemberID).Error)
			}
			t.Cleanup(func() { setLimit(member.Limit) })
			setLimit(member.Used)
			confirm := workbenchChatBase + "/" + created.Conversation.ID + "/proposals/" + result.ProposalID + "/confirm"
			confirmKey := uuid.NewString()
			beforeConfirm := snapshotOwnedChannelPointLedger(t, f.owner)
			var denied struct {
				Code                string
				RequiredMicropoints string
			}
			require.NoError(t, json.Unmarshal(call("POST", confirm, confirmKey, nil, 409), &denied))
			require.Equal(t, "CONTENT_POINTS_INSUFFICIENT", denied.Code)
			required, err := strconv.ParseInt(denied.RequiredMicropoints, 10, 64)
			require.NoError(t, err)
			require.Positive(t, required)
			_, found, err := app.store.LookupTask(ctx, owner, created.Conversation.ID, result.ProposalID, confirmKey)
			require.NoError(t, err)
			require.False(t, found)
			require.Equal(t, beforeConfirm, snapshotOwnedChannelPointLedger(t, f.owner))
			require.Equal(t, baselineCalls+1, calls.Load())

			absentMember := uuid.NewString()
			restoreMember := func() {
				require.NoError(t, f.owner.Exec("UPDATE saas_member_ai_point_limits SET member_id=? WHERE organization_id='B' AND member_id=?",
					identity.EffectiveMemberID, absentMember).Error)
			}
			t.Cleanup(restoreMember)
			require.NoError(t, f.owner.Exec("UPDATE saas_member_ai_point_limits SET member_id=? WHERE organization_id='B' AND member_id=?",
				absentMember, identity.EffectiveMemberID).Error)
			require.JSONEq(t, fmt.Sprintf(`{"code":"CONTENT_POINTS_INSUFFICIENT","requiredMicropoints":"%d"}`, required),
				string(call("POST", confirm, confirmKey, nil, 409)))
			restoreMember()

			setLimit(member.Used + required - 1)
			require.JSONEq(t, fmt.Sprintf(`{"code":"CONTENT_POINTS_INSUFFICIENT","requiredMicropoints":"%d"}`, required),
				string(call("POST", confirm, confirmKey, nil, 409)))
			require.Equal(t, baselineCalls+1, calls.Load())

			setLimit(member.Used + required)
			var available int64
			require.NoError(t, f.owner.Raw("SELECT available FROM saas_organization_resource_buckets WHERE organization_id='B' AND resource_type='ai_point'").Scan(&available).Error)
			require.Greater(t, available, required)
			setAvailable := func(value int64) {
				require.NoError(t, f.owner.Exec("UPDATE saas_organization_resource_buckets SET available=? WHERE organization_id='B' AND resource_type='ai_point'", value).Error)
			}
			setAvailable(required - 1)
			require.JSONEq(t, fmt.Sprintf(`{"code":"CONTENT_POINTS_INSUFFICIENT","requiredMicropoints":"%d"}`, required),
				string(call("POST", confirm, confirmKey, nil, 409)))
			setAvailable(available)
			require.Equal(t, baselineCalls+1, calls.Load())

			var confirmed struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(call("POST", confirm, confirmKey, nil, 200), &confirmed))
			require.True(t, confirmed.Task.CanReview, "the exact displayed reservation must allow the first decision")
			require.Equal(t, baselineCalls+2, calls.Load())
			var reserved int64
			require.NoError(t, f.owner.Raw(`
				SELECT quantity FROM saas_organization_resource_reservations
				WHERE organization_id='B' AND reservation_purpose='model_invocation_v1'
				ORDER BY created_at DESC LIMIT 1
			`).Scan(&reserved).Error)
			require.Equal(t, required, reserved, "the preview must match the actual reservation")
			var used int64
			require.NoError(t, f.owner.Raw("SELECT consumed + reserved FROM saas_member_ai_point_months WHERE organization_id='B' AND member_id=? AND month_start = date_trunc('month', now() AT TIME ZONE 'UTC')::date", identity.EffectiveMemberID).Scan(&used).Error)
			setLimit(used)
			require.Contains(t, string(call("POST", confirm, confirmKey, nil, 200)), confirmed.Task.ID)
			require.Equal(t, baselineCalls+2, calls.Load())
			_, _, err = app.store.ReplayOrFail(ctx, owner, created.Conversation.ID, result.ProposalID, uuid.NewString(),
				&aiworkbench.ContentPointsInsufficientError{RequiredMicropoints: required})
			require.ErrorIs(t, err, aiworkbench.ErrProposalStale, "a different key cannot tell the user to confirm a consumed proposal")
		})
		return
	}
	var ledgerBefore map[string]string
	if ownedRuntime {
		ledgerBefore = snapshotOwnedChannelPointLedger(t, f.owner)
	}
	if chatTurns {
		var general struct{ Conversation aiworkbench.Conversation }
		body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), body)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.NoError(t, json.Unmarshal(raw, &general))
		if ownedRuntime {
			intentKey := uuid.NewString()
			path := workbenchChatBase + "/" + general.Conversation.ID + "/intent"
			for range 2 {
				code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", intentKey, `{"content":"我有几个店铺"}`)
				require.NoError(t, err)
				require.Equal(t, 200, code, string(raw))
				require.Contains(t, string(raw), `"COMPLETE"`)
			}
		}
		turns := workbenchChatBase + "/" + general.Conversation.ID + "/turns"
		submit := func(input aiworkbench.ChatTurnInput) aiworkbench.ChatTurnResult {
			t.Helper()
			key := uuid.NewString()
			var result, replay aiworkbench.ChatTurnResult
			require.NoError(t, json.Unmarshal(call("POST", turns, key, input, 200), &result))
			require.Equal(t, "COMPLETE", result.State)
			require.NoError(t, json.Unmarshal(call("POST", turns, key, input, 200), &replay))
			require.Equal(t, result, replay)
			return result
		}
		ordinary := submit(aiworkbench.ChatTurnInput{Content: "我有几个店铺"})
		require.Equal(t, "STORE_OVERVIEW", ordinary.Kind)
		automatic := submit(aiworkbench.ChatTurnInput{Content: "创建标题技能，保留核实后的型号"})
		require.Equal(t, "CREATE_TITLE_SKILL", automatic.Kind)
		require.NotNil(t, automatic.Skill)
		billing := `"billing":"committed"`
		if ownedRuntime {
			billing = `"billing":"usage_only"`
		}
		require.Contains(t, string(automatic.Authoring), billing)
		fromDrawer := submit(aiworkbench.ChatTurnInput{Content: "创建标题技能，保留核实后的颜色", CreatorOnly: true})
		require.Equal(t, "CREATE_TITLE_SKILL", fromDrawer.Kind)
		require.Equal(t, automatic.Skill, fromDrawer.Skill)
		require.Contains(t, string(fromDrawer.Authoring), billing)
		manual := submit(aiworkbench.ChatTurnInput{Content: "保留已经核实的款式", Skill: automatic.Skill})
		var original struct {
			Key, Revision string
			Draft         json.RawMessage
		}
		require.NoError(t, json.Unmarshal(manual.Authoring, &original))
		require.NotEmpty(t, original.Key)
		require.NotEmpty(t, original.Revision)
		// Modify the visible draft through the original root and base revision.
		revised := submit(aiworkbench.ChatTurnInput{Content: "保留核实后的规格", Skill: manual.Skill,
			Revision: &aiworkbench.ChatTurnRevision{Root: original.Key, BaseRevision: original.Revision, Snapshot: original.Draft}})
		require.Contains(t, string(revised.Authoring), billing)
	}
	if runStoreRoute {
		var general struct{ Conversation aiworkbench.Conversation }
		body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		code, raw, e := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), body)
		require.NoError(t, e)
		require.Equal(t, 200, code, string(raw))
		require.NoError(t, json.Unmarshal(raw, &general))
		intentKey := uuid.NewString()
		path := workbenchChatBase + "/" + general.Conversation.ID + "/intent"
		question := `{"content":"我有几个店铺"}`
		type routeResult struct {
			code int
			raw  []byte
			err  error
		}
		first := make(chan routeResult, 1)
		go func() {
			code, raw, e := acquisitionHTTPRequest(server, "POST", path, "admin", "B", intentKey, question)
			first <- routeResult{code, raw, e}
		}()
		select {
		case <-routeStarted:
		case <-time.After(5 * time.Second):
			t.Fatal("controlled route was not dispatched")
		}
		code, raw, e = acquisitionHTTPRequest(server, "POST", path, "admin", "B", intentKey, question)
		require.NoError(t, e)
		require.Equal(t, 503, code, string(raw), "a concurrent original request must remain pending")
		releaseRoute.Do(func() { close(routeRelease) })
		initial := <-first
		require.NoError(t, initial.err)
		require.Equal(t, 200, initial.code, string(initial.raw))
		require.Contains(t, string(initial.raw), `"COMPLETE"`)
		code, raw, e = acquisitionHTTPRequest(server, "POST", path, "admin", "B", intentKey, question)
		require.NoError(t, e)
		require.Equal(t, 200, code, string(raw))
		require.EqualValues(t, 1, storeRouteCalls.Load())
		stored, found, e := app.store.ReplayStoreRoute(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, general.Conversation.ID, intentKey, "member-B-admin", "我有几个店铺")
		require.NoError(t, e)
		require.True(t, found)
		fact, e := a.config.Ledger.ReadModelInvocation(ctx, "B", stored.InvocationID)
		require.NoError(t, e)
		require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
		settlement, e := a.points.InspectModelInvocationReservation(ctx, "B", stored.InvocationID)
		require.NoError(t, e)
		require.Equal(t, "committed", settlement.State)
		t.Log("store route fixture: one local model response, same-key concurrent retry, original invocation settled")
		code, raw, e = acquisitionHTTPRequest(server, "GET", workbenchChatBase+"/"+general.Conversation.ID, "admin", "B", "", "")
		require.NoError(t, e)
		require.Equal(t, 200, code, string(raw))
		require.Contains(t, string(raw), `"currentStoreOverview"`)
		require.Contains(t, string(raw), `"total":0`)
		// Reproduce a settled model output lost before Chat T1; the durable AI
		// owner stores only the output digest and must not dispatch it again.
		var lostConversation struct{ Conversation aiworkbench.Conversation }
		code, raw, e = acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), body)
		require.NoError(t, e)
		require.Equal(t, 200, code, string(raw))
		require.NoError(t, json.Unmarshal(raw, &lostConversation))
		owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		lostKey := uuid.NewString()
		gateway := app.storeRoute.Gateway
		admitted, e := gateway.Admit(actor, owner, lostConversation.Conversation.ID, "member-B-admin", "店铺情况")
		require.NoError(t, e)
		_, _, e = app.store.BeginStoreRoute(actor, owner, lostConversation.Conversation.ID, lostKey, admitted)
		require.NoError(t, e)
		frozen, found, e := app.store.ReplayStoreRoute(actor, owner, lostConversation.Conversation.ID, lostKey, "member-B-admin", "店铺情况")
		require.NoError(t, e)
		require.True(t, found)
		decision, e := gateway.Decide(actor, frozen)
		require.NoError(t, e)
		require.NoError(t, gateway.VerifyDecision(actor, frozen, decision))
		require.NoError(t, f.owner.Exec("UPDATE ai_workbench.commands SET planner_deadline=clock_timestamp()-INTERVAL '2 seconds',route_commit_deadline=clock_timestamp()-INTERVAL '1 second' WHERE idempotency_key=?", lostKey).Error)
		lost, e := app.storeRoute.Route(actor, owner, lostConversation.Conversation.ID, lostKey, "member-B-admin", "店铺情况")
		require.NoError(t, e)
		require.Equal(t, "ROUTING_RESULT_LOST", lost.State)
		lost, e = app.storeRoute.Route(actor, owner, lostConversation.Conversation.ID, lostKey, "member-B-admin", "店铺情况")
		require.NoError(t, e)
		require.Equal(t, "ROUTING_RESULT_LOST", lost.State)
		require.EqualValues(t, 2, storeRouteCalls.Load())
		lostMessages, _, e := app.store.ListMessagesPage(actor, owner, lostConversation.Conversation.ID, 0, 50)
		require.NoError(t, e)
		require.Len(t, lostMessages, 2)
		require.Contains(t, lostMessages[1].Content, "未在期限内保存")
		settlement, e = a.points.InspectModelInvocationReservation(ctx, "B", frozen.InvocationID)
		require.NoError(t, e)
		require.Equal(t, "committed", settlement.State)
		t.Log("store route fixture: lost output recovered once after deadline without redispatch")
		explicitKey := uuid.NewString()
		explicitPath := workbenchChatBase + "/" + general.Conversation.ID + "/store-overview"
		code, raw, e = acquisitionHTTPRequest(server, "POST", explicitPath, "admin", "B", explicitKey, `{"status":"ALL_NON_DELETED"}`)
		require.NoError(t, e)
		require.Equal(t, 200, code, string(raw))
		code, raw, e = acquisitionHTTPRequest(server, "POST", explicitPath, "admin", "B", explicitKey, `{"status":"ALL_NON_DELETED"}`)
		require.NoError(t, e)
		require.Equal(t, 200, code, string(raw))
		require.Contains(t, string(raw), `"replay":true`)
		require.EqualValues(t, 2, storeRouteCalls.Load())
		t.Log("store route fixture: explicit overview replayed without model call")
	}
	// Chat's explicit allowlist may be narrower than the shared content owner.
	a.config.AllowedOrganizationIDs = []string{"A", "B"}
	deniedStatus, _, deniedErr := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "A", uuid.NewString(), `{}`)
	require.NoError(t, deniedErr)
	require.NotEqual(t, 200, deniedStatus, "Chat must enforce its own admitted organizations")
	a.config.AllowedOrganizationIDs = []string{"B"}
	var sourcePreview struct {
		Subject      aiworkbench.Subject
		ProductKey   string
		ContentFacts json.RawMessage
	}
	require.NoError(t, json.Unmarshal(call("GET", "/api/v1/workbench/chat/subjects/"+binding.ContextKind+"/"+binding.ContextID, "", nil, 200), &sourcePreview))
	require.Equal(t, selected.Subject, sourcePreview.Subject)
	if binding.ContextKind == "acquisition" {
		require.Nil(t, sourcePreview.ContentFacts, "own-product facts are not an acquisition source contract")
		raw := call("GET", workbenchSubjectBase+"/acquisition/"+binding.ContextID+"?conversationId="+uuid.NewString(), "", nil, 400)
		require.NotContains(t, string(raw), "gapWorkState")
	}
	var created struct{ Conversation aiworkbench.Conversation }
	createBody := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "project", ProjectID: projectID}, false)
	var createPayload map[string]any
	require.NoError(t, json.Unmarshal([]byte(createBody), &createPayload))
	createKey := uuid.NewString()
	require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, createKey, createPayload, 200), &created))
	require.NotNil(t, created.Conversation.BusinessScope)
	require.Equal(t, projectID, created.Conversation.BusinessScope.ProjectID)
	call("POST", workbenchChatBase, createKey, createPayload, 200)
	messagePath := workbenchChatBase + "/" + created.Conversation.ID + "/messages"
	body := map[string]any{"content": "整理为英文内容", "taskSelection": selected}
	failSend.Store(true)
	var deniedTurn struct{ State aiworkbench.PlanningState }
	require.NoError(t, json.Unmarshal(call("POST", messagePath, uuid.NewString(), body, 200), &deniedTurn))
	require.Equal(t, aiworkbench.PlanningFailedBeforeDispatch, deniedTurn.State)
	require.Zero(t, planningCalls.Load(), "last scope gate must stop the first dispatch")
	failSend.Store(false)
	require.Error(t, db.Exec("UPDATE ai_workbench.conversations SET business_scope = NULL WHERE id = ?", created.Conversation.ID).Error)
	messageKey := uuid.NewString()
	var planned struct {
		ProposalID string
		Proposal   workbenchProposalCard
	}
	require.NoError(t, json.Unmarshal(call("POST", messagePath, messageKey, body, 200), &planned))
	require.NotEmpty(t, planned.ProposalID)
	require.Equal(t, &selected, planned.Proposal.TaskSelection)
	require.Equal(t, a.config.Limits.Tokens, planned.Proposal.MaximumTokens)
	require.Equal(t, a.config.Limits.ModelCalls, planned.Proposal.MaximumModelCalls)
	call("POST", messagePath, messageKey, body, 200)
	require.EqualValues(t, 1, planningCalls.Load(), "same turn replay must not call planner again")
	var pendingConversation, pendingKey string
	var pendingInput aiworkbench.MessageInput
	if own && os.Getenv("CODEX_PRODUCT_CONTEXT_FIXTURE") == "1" {
		owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		metadataOnly := aiWorkbenchApplication{store: app.store, scopes: app.scopes}
		require.True(t, metadataOnly.productHistoryUnavailable(actor, owner, created.Conversation.ID, math.MaxInt64))
		ownedProducts.denied.Store(true)
		page := call("GET", workbenchChatBase+"/"+created.Conversation.ID, "", nil, 200)
		require.NotContains(t, string(page), "请确认内容方案")
		require.Contains(t, string(page), "相关商品当前不可访问")
		replay := call("POST", messagePath, messageKey, body, 202)
		require.NotContains(t, string(replay), "proposalId")
		require.EqualValues(t, 1, planningCalls.Load(), "revocation cannot redispatch")
		ownedProducts.denied.Store(false)
		page = call("GET", workbenchChatBase+"/"+created.Conversation.ID, "", nil, 200)
		require.Contains(t, string(page), "请确认内容方案")
		var pending struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), createPayload, 200), &pending))
		pendingConversation, pendingKey = pending.Conversation.ID, uuid.NewString()
		pendingInput = aiworkbench.MessageInput{Content: "整理为英文内容", TaskSelection: &selected}
		prepare, e := app.plan.Admission(actor, owner, pendingConversation, pendingInput)
		require.NoError(t, e)
		_, _, e = app.store.AppendUser(actor, owner, pendingConversation, pendingKey, pendingInput, prepare)
		require.NoError(t, e)
	}
	before := calls.Load()
	require.Zero(t, before, "planning never starts a content run")
	if scheduled {
		resume := pilotScenario == "own content chat scheduled recovery"
		if resume {
			var general struct{ Conversation aiworkbench.Conversation }
			create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(create), 200), &general))
			title := selected
			title.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
			key := uuid.NewString()
			require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase+"/"+general.Conversation.ID+"/messages", key,
				map[string]any{"content": "整理英文标题", "taskSelection": title}, 200), &planned))
			owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
			command, err := app.store.GetCommand(actor, owner, key)
			require.NoError(t, err)
			profile, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
			require.NoError(t, err)
			legacy, err := (aicapability.TextProfileSnapshot{Profile: profile.Profile}).Encode()
			require.NoError(t, err)
			require.NoError(t, f.owner.Exec(`UPDATE ai_workbench.commands SET planner_model_profile = CAST(? AS jsonb)
				WHERE organization_id=? AND actor_id=? AND idempotency_key=?`, string(legacy), owner.OrganizationID, owner.ActorID, key).Error)
			parent, snapshot, err := app.readPlanningBudget(actor, owner, command.ScopeRef())
			require.NoError(t, err)
			require.ErrorIs(t, app.checkPlanningTaskContract(actor, parent, snapshot), aiworkbench.ErrProposalStale)
		}
		testScheduleExistingChatProposal(t, actor, f, app, planned.ProposalID, calls, &projectRevoked, deps, resume)
		return
	}
	confirmPath := workbenchChatBase + "/" + created.Conversation.ID + "/proposals/" + planned.ProposalID + "/confirm"
	key := uuid.NewString()
	goal.Store("changed while awaiting confirmation")
	call("POST", confirmPath, uuid.NewString(), nil, 409)
	require.Zero(t, calls.Load())
	goal.Store("original project goal")
	var confirmed struct {
		Task   workbenchTaskView
		Replay bool
	}
	var competing [2]struct {
		key  string
		code int
		body []byte
		err  error
	}
	var confirmations sync.WaitGroup
	for index := range competing {
		competing[index].key = uuid.NewString()
		confirmations.Add(1)
		go func(index int) {
			defer confirmations.Done()
			result := &competing[index]
			result.code, result.body, result.err = acquisitionHTTPRequest(server, "POST", confirmPath, "admin", "B", result.key, "")
		}(index)
	}
	confirmations.Wait()
	createdCount := 0
	for _, result := range competing {
		require.NoError(t, result.err)
		if result.code == http.StatusOK {
			createdCount++
			key = result.key
			require.NoError(t, json.Unmarshal(result.body, &confirmed))
		} else {
			require.Equal(t, http.StatusConflict, result.code, string(result.body))
		}
	}
	require.Equal(t, 1, createdCount, "different confirmation keys for one proposal must share the original T1 fence")
	require.NotEmpty(t, confirmed.Task.ID)
	if own && os.Getenv("CODEX_PRODUCT_CONTEXT_FIXTURE") == "1" {
		ownedProducts.denied.Store(true)
		detail := call("GET", workbenchTaskBase+"/"+confirmed.Task.ID, "", nil, 200)
		require.NotContains(t, string(detail), "整理商品内容", "revoked product facts cannot leak through task detail")
		list := call("GET", workbenchTaskBase, "", nil, 200)
		require.NotContains(t, string(list), "整理商品内容", "revoked product facts cannot leak through task list")
		ownedProducts.denied.Store(false)
	}
	expectedContentCalls := int32(3)
	if miniRuntime {
		expectedContentCalls = 2
	}
	require.EqualValues(t, expectedContentCalls, calls.Load())
	call("POST", confirmPath, key, nil, 200)
	require.EqualValues(t, expectedContentCalls, calls.Load())
	call("POST", confirmPath, uuid.NewString(), nil, 409)
	require.EqualValues(t, expectedContentCalls, calls.Load(), "a new browser key cannot execute the same confirmed proposal twice")
	// A different browser has no sessionStorage confirmation key. The owner
	// must still return its durable receipt, even if execution readiness changes.
	var reopened struct {
		Proposals []struct {
			ConfirmedTaskID string `json:"confirmedTaskId"`
		}
	}
	require.NoError(t, json.Unmarshal(call("GET", workbenchChatBase+"/"+created.Conversation.ID, "", nil, 200), &reopened))
	require.Len(t, reopened.Proposals, 1)
	require.Equal(t, confirmed.Task.ID, reopened.Proposals[0].ConfirmedTaskID)
	require.NoError(t, json.Unmarshal(call("POST", messagePath, messageKey, body, 200), &planned))
	require.Equal(t, confirmed.Task.ID, planned.Proposal.ConfirmedTaskID)
	require.EqualValues(t, 1, planningCalls.Load())
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	storedTask, err := app.store.GetTask(ctx, owner, confirmed.Task.ID)
	require.NoError(t, err)
	runScope := agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}
	native, nextNative, err := a.configuration.Recent(ctx, runScope, "member-B-admin", agentconfig.ContentAgentID, "", 20, a.store, func(agent.Binding) error { return nil })
	require.NoError(t, err)
	require.Empty(t, native, "scoped content is reachable through its exact Task, not a standalone run")
	require.Empty(t, nextNative)
	_, _, err = a.configuration.Recent(ctx, runScope, "member-B-admin", agentconfig.ContentAgentID, storedTask.ConfigurationSnapshotRef.ID, 20, a.store, func(agent.Binding) error { return nil })
	require.ErrorIs(t, err, agentconfig.ErrInvalid)
	var scopedPage struct {
		Tasks      []workbenchTaskView
		Incomplete bool
	}
	require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"?scopeKind=project&projectId="+projectID, "", nil, 200), &scopedPage))
	require.Len(t, scopedPage.Tasks, 1)
	require.Equal(t, confirmed.Task.ID, scopedPage.Tasks[0].ID)
	require.NotNil(t, scopedPage.Tasks[0].BusinessScope)
	require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"?scopeKind=general", "", nil, 200), &scopedPage))
	require.Empty(t, scopedPage.Tasks)
	projectRevoked.Store(true)
	originalCreate := call("POST", workbenchChatBase, createKey, createPayload, 200)
	require.NotContains(t, string(originalCreate), "conversationAccepted")
	require.NotContains(t, string(originalCreate), "Fixture project")
	rejectedCreate := call("POST", workbenchChatBase, uuid.NewString(), createPayload, 404)
	require.JSONEq(t, `{"code":"NOT_FOUND","conversationAccepted":false}`, string(rejectedCreate))
	call("GET", workbenchTaskBase+"/"+confirmed.Task.ID, "", nil, 404)
	reviewKey := uuid.NewString()
	receiptPath := workbenchTaskBase + "/" + confirmed.Task.ID + "/review-receipt"
	call("POST", receiptPath, reviewKey, nil, 404)
	rawHidden := call("GET", workbenchChatBase+"/"+created.Conversation.ID, "", nil, 200)
	require.NotContains(t, string(rawHidden), "Fixture project")
	require.NotContains(t, string(rawHidden), "请确认内容方案")
	call("GET", workbenchTaskBase+"?scopeKind=project&projectId="+projectID, "", nil, 404)
	projectRevoked.Store(false)
	if automatic {
		require.Equal(t, aiworkbench.TaskCompleted, confirmed.Task.State)
		require.NotNil(t, confirmed.Task.PolicyAdoption)
		require.Equal(t, "product.content.policy-adopt-v1", confirmed.Task.PolicyAdoption.ActionVersion)
		var read struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"/"+confirmed.Task.ID, "", nil, 200), &read))
		require.Equal(t, confirmed.Task.PolicyAdoption, read.Task.PolicyAdoption)
		var listed struct{ Tasks []workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase, "", nil, 200), &listed))
		require.Len(t, listed.Tasks, 1)
		require.Equal(t, read.Task.PolicyAdoption, listed.Tasks[0].PolicyAdoption)
		require.Equal(t, selection, read.Task.PolicyAdoption.Execution.ContentSelection)
		return
	}
	missing := call("POST", receiptPath, reviewKey, nil, 200)
	require.JSONEq(t, `{"taskId":"`+confirmed.Task.ID+`","missing":true}`, string(missing))
	raw := call("POST", workbenchTaskBase+"/"+confirmed.Task.ID+"/review", reviewKey, nil, 200)
	var reviewed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(raw, &reviewed))
	require.NotEmpty(t, reviewed.Task.ReviewID, string(raw))
	var receipt struct {
		Task   workbenchTaskView
		Replay bool
	}
	require.NoError(t, json.Unmarshal(call("POST", receiptPath, reviewKey, nil, 200), &receipt))
	require.True(t, receipt.Replay)
	require.Equal(t, reviewed.Task.ReviewID, receipt.Task.ReviewID)
	call("POST", receiptPath, uuid.NewString(), nil, 503)
	require.EqualValues(t, expectedContentCalls, calls.Load())
	view := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
	sources := reportapp.Sources{Reviews: a.reviews, Policy: auth}
	_, denied := sources.Read(actor, rc.Scope{OrganizationID: "B", ActorID: "admin"}, "TITLE_REVIEW", reviewed.Task.ReviewID)
	require.ErrorIs(t, denied, rc.ErrNotFound)
	projectRevoked.Store(true)
	call("GET", titleBasePath+"/"+reviewed.Task.ReviewID, "", nil, 404)
	call("POST", receiptPath, reviewKey, nil, 404)
	projectRevoked.Store(false)
	require.Len(t, view.Content.After, len(selection.Fields()))
	accepted := titleDecision(t, server, view, "accept", "admin", "", 200)
	applied := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	if pendingConversation != "" {
		pending, e := app.service.Message(actor, owner, pendingConversation, pendingKey, pendingInput)
		require.NoError(t, e)
		require.Equal(t, aiworkbench.PlanningFailedBeforeDispatch, pending.State)
		require.EqualValues(t, 1, planningCalls.Load(), "a newer product head must stop the original pending call")
	}
	var completed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"/"+confirmed.Task.ID, "", nil, 200), &completed))
	require.Equal(t, aiworkbench.TaskCompleted, completed.Task.State)
	require.NoError(t, json.Unmarshal(call("GET", workbenchChatBase+"/"+created.Conversation.ID, "", nil, 200), &reopened))
	require.Equal(t, confirmed.Task.ID, reopened.Proposals[0].ConfirmedTaskID, "a newer adopted product version does not erase the prior task receipt")
	call("POST", confirmPath, key, nil, 200)
	require.EqualValues(t, expectedContentCalls, calls.Load(), "receipt-first replay after Apply cannot dispatch again")
	stale := call("POST", messagePath, uuid.NewString(), body, 409)
	require.Contains(t, string(stale), "PROPOSAL_STALE")
	require.EqualValues(t, 1, planningCalls.Load())
	if ownedRuntime {
		require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, f.owner), "owned planning, store routing and content cannot write any point rows")
		var usage ownedModelUsagePage
		require.NoError(t, json.Unmarshal(call("GET", commercialOwnedModelUsagePath, "", nil, 200), &usage))
		require.Equal(t, "B", usage.OrganizationID)
		var observed []aicapability.Operation
		var noSend int
		for _, item := range usage.Items {
			if item.Purpose == aicapability.OperationAIWorkbenchChatPlan && item.Status == "observed" {
				require.Equal(t, "chat_planning", item.UsagePurpose)
			} else if item.Purpose != aicapability.OperationAIWorkbenchChatPlan {
				require.Empty(t, item.UsagePurpose)
			}
			switch item.Status {
			case "observed":
				observed = append(observed, item.Purpose)
				require.NotNil(t, item.InputTokens)
				require.NotNil(t, item.OutputTokens)
			case "not_sent":
				noSend++
				require.Equal(t, aicapability.OperationAIWorkbenchChatPlan, item.Purpose)
				require.Nil(t, item.InputTokens)
				require.Nil(t, item.OutputTokens)
			default:
				t.Fatalf("unexpected fake provider usage status %s", item.Status)
			}
		}
		require.ElementsMatch(t, []aicapability.Operation{aicapability.OperationProductContentDecision, aicapability.OperationProductContentDecision,
			aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationAIWorkbenchStoreRoute,
			aicapability.OperationAIWorkbenchChatIntent, aicapability.OperationAIWorkbenchChatIntent, aicapability.OperationAIWorkbenchChatIntent,
			aicapability.OperationAIWorkbenchSkillAuthoring, aicapability.OperationAIWorkbenchSkillAuthoring,
			aicapability.OperationAIWorkbenchSkillAuthoring, aicapability.OperationAIWorkbenchSkillAuthoring}, observed)
		require.Equal(t, 1, noSend)
		// A request cannot select a member or organization through the cursor API.
		call("GET", commercialOwnedModelUsagePath+"?member_id=member-B-admin", "", nil, 400)
		code, raw, err := acquisitionHTTPRequest(server, "GET", commercialOwnedModelUsagePath, "reviewer", "B", "", "")
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		var other ownedModelUsagePage
		require.NoError(t, json.Unmarshal(raw, &other))
		require.Empty(t, other.Items)
		f.grants.revoked.Store(true)
		code, raw, err = acquisitionHTTPRequest(server, "GET", commercialOwnedModelUsagePath, "admin", "B", "", "")
		f.grants.revoked.Store(false)
		require.NoError(t, err)
		require.Equal(t, 403, code, string(raw))
		t.Log("isolated point ledger: eight tables unchanged, eleven observed invocations and one explicit no-send")
		t.Cleanup(func() {
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, f.owner), "subsequent requests and replays cannot write point rows")
		})
	} else if miniRuntime {
		var balance struct {
			Reserved int64
			Consumed int64
		}
		require.NoError(t, f.owner.Raw("SELECT reserved, consumed FROM saas_organization_resource_buckets WHERE organization_id = ? AND resource_type = ?", "B", "ai_point").Scan(&balance).Error)
		require.Zero(t, balance.Reserved, "synthetic requests settle their own holds")
		require.Greater(t, balance.Consumed, int64(0), "actual synthetic usage is charged by the original resource owner")
		var settlements int64
		require.NoError(t, f.owner.Raw("SELECT count(*) FROM saas_organization_resource_reservations WHERE organization_id = ? AND state = 'committed' AND settlement_operation_id IS NOT NULL", "B").Scan(&settlements).Error)
		expectedSettlements := 3 // Original planning plus two content calls.
		if platformRuntime {
			expectedSettlements += 7 // Three intents plus four authoring calls.
		}
		require.EqualValues(t, expectedSettlements, settlements)
		t.Logf("synthetic resource owner: settled=%d consumed=%d micropoints reserved=%d", settlements, balance.Consumed, balance.Reserved)
	}
	require.NoError(t, json.Unmarshal(call("GET", "/api/v1/workbench/chat/subjects/"+binding.ContextKind+"/"+binding.ContextID, "", nil, 200), &sourcePreview))
	require.Equal(t, strconv.FormatUint(applied.Receipt.ProductVersion, 10), sourcePreview.Subject.CatalogVersion)
	require.Equal(t, applied.Receipt.PublicationID, sourcePreview.Subject.PublicationID)
	selected.Subject.CatalogVersion = strconv.FormatUint(applied.Receipt.ProductVersion, 10)
	selected.Subject.PublicationID = applied.Receipt.PublicationID
	body["taskSelection"] = selected
	require.NoError(t, json.Unmarshal(call("POST", messagePath, uuid.NewString(), body, 200), &planned))
	require.Equal(t, selected.Subject, planned.Proposal.TaskSelection.Subject)
	frozen := a.config.Limits
	a.config.Limits.Tokens++
	changedPath := workbenchChatBase + "/" + created.Conversation.ID + "/proposals/" + planned.ProposalID + "/confirm"
	call("POST", changedPath, uuid.NewString(), nil, 409)
	a.config.Limits = frozen
	require.EqualValues(t, expectedContentCalls, calls.Load())
	stored, err := app.store.GetTask(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, confirmed.Task.ID)
	require.NoError(t, err)
	var request agent.Request
	require.NoError(t, json.Unmarshal(stored.ExecutionRequest, &request))
	require.Equal(t, selection, request.ContentSelection)
	require.Equal(t, binding, request.Binding)
	if own && os.Getenv("CODEX_PRODUCT_CONTEXT_FIXTURE") == "1" {
		var oldConversation struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), createPayload, 200), &oldConversation))
		oldInput := aiworkbench.MessageInput{Content: "旧会话输入", TaskSelection: &selected}
		oldPrepare, e := app.plan.Admission(actor, owner, oldConversation.Conversation.ID, oldInput)
		require.NoError(t, e)
		legacyPrepare := func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
			prepared, err := oldPrepare(history, invocation)
			if err != nil {
				return prepared, err
			}
			snapshot, err := aicapability.DecodeTextProfileSnapshot(prepared.ModelProfile)
			if err != nil {
				return prepared, err
			}
			profile := snapshot.Profile
			profile.PromptVersion = "ai-workbench-chat-plan-v3"
			prepared.ModelProfile, err = json.Marshal(profile)
			return prepared, err
		}
		oldKey := uuid.NewString()
		_, _, e = app.store.AppendUser(actor, owner, oldConversation.Conversation.ID, oldKey, oldInput, legacyPrepare)
		require.NoError(t, e)
		_, _, e = app.store.CompletePlan(actor, owner, oldKey, aiworkbench.PlanTerminal{AssistantText: "原有历史回复", Mode: aiworkbench.PlanClarify})
		require.NoError(t, e)
		viewer, _ := authidentity.AuthenticatedIdentityFromContext(actor)
		viewer.Roles = []string{"listingkit_viewer"}
		require.True(t, auth.Authorize("", viewer.Roles, authz.PermissionWorkbenchChatRead))
		require.False(t, auth.Authorize("", viewer.Roles, authz.PermissionWorkbenchChatUse))
		recorder := httptest.NewRecorder()
		ginCtx, _ := gin.CreateTestContext(recorder)
		ginCtx.Request = httptest.NewRequest(http.MethodGet, workbenchChatBase+"/"+oldConversation.Conversation.ID, nil)
		ginCtx.Params = gin.Params{{Key: "conversation_id", Value: oldConversation.Conversation.ID}}
		app.getConversation(ginCtx, authidentity.WithAuthenticatedIdentity(actor, viewer), owner)
		require.Equal(t, 200, recorder.Code)
		require.Contains(t, recorder.Body.String(), "原有历史回复", "chat.read without chat.use must preserve unrelated v3 history")
		other, e := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Synthetic product B", Description: "Synthetic B facts"}})
		require.NoError(t, e)
		i, _ := authidentity.AuthenticatedIdentityFromContext(actor)
		otherSource, e := a.ownSource(actor, i, other.ItemID, nil)
		require.NoError(t, e)
		otherSelection := selected
		otherSelection.Subject = aiworkbench.Subject{Kind: otherSource.Binding.ContextKind, ID: otherSource.Binding.ContextID, CatalogVersion: otherSource.Binding.CatalogVersion, PublicationID: otherSource.Binding.PublicationID}
		var two struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), createPayload, 200), &two))
		twoPath := workbenchChatBase + "/" + two.Conversation.ID + "/messages"
		firstKey := uuid.NewString()
		firstBody := map[string]any{"content": "整理商品 A", "taskSelection": selected}
		call("POST", twoPath, firstKey, firstBody, 200)
		secondBody := map[string]any{"content": "整理商品 B", "taskSelection": otherSelection}
		secondKey := uuid.NewString()
		var second struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(call("POST", twoPath, secondKey, secondBody, 200), &second))
		require.NotEmpty(t, second.ProposalID)
		var secondTask struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase+"/"+two.Conversation.ID+"/proposals/"+second.ProposalID+"/confirm", uuid.NewString(), nil, 200), &secondTask))
		secondProposal, e := app.store.GetProposal(ctx, owner, second.ProposalID)
		require.NoError(t, e)
		spec, e := json.Marshal(secondProposal)
		require.NoError(t, e)
		plan := aiworkbench.ScheduledPlan{ScheduledPlanDraft: aiworkbench.ScheduledPlanDraft{ID: uuid.NewString(), Scope: owner, MemberID: "member-B-admin", Selection: otherSelection, GoalSummary: secondProposal.GoalSummary, ExecutionSpec: spec, CreatedAt: time.Now()}}
		var scheduledProfile aicapability.ModelProfile
		require.NoError(t, json.Unmarshal(secondProposal.ExecutionModelProfile, &scheduledProfile))
		plan.Budget, e = aiworkbench.BudgetForScheduledExecution(scheduledProfile, secondProposal.ExecutionLimits, 1)
		require.NoError(t, e)
		plan.CreatedAt = time.Now().UTC().Truncate(time.Second)
		plan.Rule = aiworkbench.ScheduleRule{Frequency: aiworkbench.ScheduleOnce, TimeZone: "UTC", AtUTC: plan.CreatedAt.Add(time.Second)}
		a.originRoles = func(_ context.Context, id agent.ExecutionIdentity) ([]string, error) {
			if id != (agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}) {
				return nil, collection.ErrForbidden
			}
			return []string{"listingkit_admin"}, nil
		}
		require.NoError(t, app.connectScheduledExecution(ctx, a.config.ReviewDB, f.db))
		require.NoError(t, app.store.CreateScheduledPlan(ctx, plan.ScheduledPlanDraft))
		require.NoError(t, app.store.MarkScheduleRegistered(ctx, owner, plan.ID, 1))
		require.Equal(t, "整理商品内容", app.scheduledView(actor, plan).GoalSummary)
		secondStored, e := app.store.GetTask(ctx, owner, secondTask.Task.ID)
		require.NoError(t, e)
		var secondRequest agent.Request
		require.NoError(t, json.Unmarshal(secondStored.ExecutionRequest, &secondRequest))
		executionIdentity := agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
		_, e = a.readContentWorkbenchContext(actor, executionIdentity, secondRequest.WorkbenchContextRef, secondRequest.Key, secondRequest.Binding, true)
		require.NoError(t, e)
		beforeReplays := planningCalls.Load()
		ownedProducts.deniedID = other.ItemID
		ownedProducts.denied.Store(true)
		page := call("GET", workbenchChatBase+"/"+two.Conversation.ID, "", nil, 200)
		require.Equal(t, 1, strings.Count(string(page), "请确认内容方案"), "the earlier A reply remains readable when only B is revoked")
		require.Equal(t, 1, strings.Count(string(page), "相关商品当前不可访问"))
		call("POST", twoPath, firstKey, firstBody, 200)
		call("POST", twoPath, secondKey, secondBody, 202)
		require.Equal(t, beforeReplays, planningCalls.Load(), "original-key receipts never redispatch")
		ownedProducts.denied.Store(false)
		ownedProducts.deniedID = selected.Subject.ID
		ownedProducts.denied.Store(true)
		view := call("GET", workbenchTaskBase+"/"+secondTask.Task.ID, "", nil, 200)
		require.NotContains(t, string(view), "整理商品内容", "a B task inherits A's history permission")
		var protected struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(view, &protected))
		require.True(t, protected.Task.HistoryUnavailable)
		require.Empty(t, protected.Task.ConversationID)
		require.Empty(t, protected.Task.ProposalID)
		require.Nil(t, protected.Task.ChatOrigin)
		require.False(t, protected.Task.CanStart || protected.Task.CanResume || protected.Task.CanReview)
		notices, e := app.notificationSources()[0].ListVisible(actor, n.Scope{OrganizationID: "B", Subject: "admin"}, "", 50)
		require.NoError(t, e)
		var foundNotice bool
		for _, notice := range notices.Items {
			if notice.Ref.EntityID == secondTask.Task.ID {
				foundNotice = true
				require.NotContains(t, notice.Summary, "整理商品内容")
			}
		}
		require.True(t, foundNotice, "the task notification stays available with a protected title")
		projectRefs := &projectSources{resolver: deps.organizationResolver, policy: auth, chat: app}
		projectView, e := projectRefs.Resolve(actor, pc.Scope{OrganizationID: "B", ActorID: "admin"}, pc.Reference{Kind: "BUSINESS_TASK", TargetID: secondTask.Task.ID})
		require.NoError(t, e)
		require.NotContains(t, projectView.Title, "整理商品内容")
		projectRevoked.Store(true)
		call("GET", workbenchTaskBase+"/"+secondTask.Task.ID, "", nil, 404)
		_, e = app.notificationSources()[0].ListVisible(actor, n.Scope{OrganizationID: "B", Subject: "admin"}, "", 50)
		require.Error(t, e, "a revoked work scope cannot leak a task placeholder through notifications")
		_, e = projectRefs.Resolve(actor, pc.Scope{OrganizationID: "B", ActorID: "admin"}, pc.Reference{Kind: "BUSINESS_TASK", TargetID: secondTask.Task.ID})
		require.Error(t, e, "a revoked work scope cannot leak a task placeholder through project references")
		projectRevoked.Store(false)
		require.Empty(t, app.scheduledView(actor, plan).GoalSummary, "scheduled view must hide inherited product facts")
		_, e = app.validateScheduledProposal(actor, secondProposal)
		require.Error(t, e, "a schedule quote cannot expose a revoked earlier product")
		_, e = a.readContentWorkbenchContext(actor, executionIdentity, secondRequest.WorkbenchContextRef, secondRequest.Key, secondRequest.Binding, true)
		require.Error(t, e, "the final execution gate must recheck inherited product authorization")
		worker, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		beforeScheduled := calls.Load()
		require.NoError(t, app.DispatchScheduled(worker, plan.ID, plan.Rule.AtUTC))
		blocked, e := app.store.ReadScheduledOccurrence(worker, owner, plan.ID, plan.Rule.AtUTC)
		require.NoError(t, e)
		require.Equal(t, "BLOCKED", blocked.State)
		require.Equal(t, beforeScheduled, calls.Load(), "a revoked earlier product blocks the scheduled provider")
		require.Equal(t, beforeReplays, planningCalls.Load(), "authorization checks never call the planning model")
		ownedProducts.denied.Store(false)
		plan.ID = uuid.NewString()
		require.NoError(t, app.store.CreateScheduledPlan(ctx, plan.ScheduledPlanDraft))
		require.NoError(t, app.store.MarkScheduleRegistered(ctx, owner, plan.ID, 1))
		ownedProducts.scheduledReads.Store(0)
		ownedProducts.scheduledDenyAt.Store(4)
		require.NoError(t, app.DispatchScheduled(worker, plan.ID, plan.Rule.AtUTC))
		late, e := app.store.ReadScheduledOccurrence(worker, owner, plan.ID, plan.Rule.AtUTC)
		require.NoError(t, e)
		require.NotEmpty(t, late.BusinessTaskID, "state=%s reason=%s reads=%d", late.State, late.Reason, ownedProducts.scheduledReads.Load())
		require.GreaterOrEqual(t, ownedProducts.scheduledReads.Load(), int32(4))
		require.Equal(t, beforeScheduled, calls.Load(), "late revocation after claim prevents the scheduled provider call")
		ownedProducts.scheduledDenyAt.Store(0)
		ownedProducts.deniedID = ""
		view = call("GET", workbenchTaskBase+"/"+secondTask.Task.ID, "", nil, 200)
		require.Contains(t, string(view), "整理商品内容", "restoring A restores the same task")
	}
	if !own && !fullRuntime && !managedCompatible && !scheduled {
		t.Run("ordered project execution", func(t *testing.T) {
			originalScope := app.scopes.reader.Project
			defer func() { app.scopes.reader.Project, app.projectExecution = originalScope, nil }()
			testProjectExecutionThroughOwners(t, actor, f.owner, routes, deps, auth, app, selected, calls, planningCalls, false)
		})
	}
	require.NoError(t, f.owner.Exec(`ALTER TABLE ai_workbench.execution_proposals DROP CONSTRAINT ai_workbench_proposal_capability`).Error)
	require.Error(t, workstore.VerifySchema(ctx, db), "missing capability check must stop serving")
	require.NoError(t, f.owner.Exec(`ALTER TABLE ai_workbench.execution_proposals ADD CONSTRAINT ai_workbench_proposal_capability CHECK (true)`).Error)
	require.Error(t, workstore.VerifySchema(ctx, db), "a same-named weakened check must stop serving")
	for _, who := range [][2]string{{"admin", "A"}, {"reviewer", "B"}} {
		code, _, e := acquisitionHTTPRequest(server, "GET", workbenchTaskBase+"/"+stored.ID, who[0], who[1], "", "")
		require.NoError(t, e)
		require.NotEqual(t, 200, code)
		code, _, e = acquisitionHTTPRequest(server, "GET", workbenchChatBase+"/"+created.Conversation.ID, who[0], who[1], "", "")
		require.NoError(t, e)
		require.NotEqual(t, 200, code)
	}
}

func snapshotOwnedChannelPointLedger(t *testing.T, db *gorm.DB) map[string]string {
	t.Helper()
	return snapshotOrganizationResourceLedger(t, db, "B")
}

func snapshotOrganizationResourceLedger(t *testing.T, db *gorm.DB, organization string) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	for _, table := range []string{
		"saas_organization_resource_buckets", "saas_organization_resource_reservations",
		"saas_organization_resource_operations", "saas_organization_resource_events",
		"saas_organization_resource_debts", "saas_organization_resource_audit_logs",
		"saas_member_ai_point_limits", "saas_member_ai_point_months",
	} {
		var rows string
		require.NoError(t, db.Raw("SELECT COALESCE(jsonb_agg(to_jsonb(r) ORDER BY to_jsonb(r)::text), '[]'::jsonb)::text FROM "+table+" r WHERE organization_id = ?", organization).Scan(&rows).Error)
		snapshot[table] = rows
	}
	return snapshot
}

func requireNativePointLedger(t *testing.T, db *gorm.DB, org string, committed int, pending string) {
	t.Helper()
	var operations []string
	require.NoError(t, db.Table("saas_organization_resource_operations").
		Where("organization_id=? AND operation_type LIKE 'model_point_%'", org).Pluck("operation_type", &operations).Error)
	var expected []string
	for range committed {
		expected = append(expected, "model_point_reserve", "model_point_actual_finalize")
	}
	if pending != "" {
		expected = append(expected, "model_point_reserve")
	}
	require.ElementsMatch(t, expected, operations)

	var rows []struct {
		OwnerAttemptID, State string
		Quantity              int64
		SettlementOperationID *string
	}
	require.NoError(t, db.Table("saas_organization_resource_reservations").Where("organization_id=?", org).Find(&rows).Error)
	var reserved int64
	for _, row := range rows {
		require.Positive(t, row.Quantity)
		require.NotEmpty(t, row.OwnerAttemptID)
		if row.OwnerAttemptID == pending {
			require.Equal(t, "reserved", row.State)
			require.Nil(t, row.SettlementOperationID)
			reserved = row.Quantity
			pending = ""
			continue
		}
		require.Equal(t, "committed", row.State)
		require.NotNil(t, row.SettlementOperationID)
		committed--
	}
	require.Zero(t, committed)
	require.Empty(t, pending)
	var held int64
	require.NoError(t, db.Raw("SELECT reserved FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", org).Row().Scan(&held))
	require.Equal(t, reserved, held)
}

// A rejection after claiming the payer, but before funding, records only
// the failed reservation and its zero-cost release. All balances stay intact.
func requireNativeClaimRejected(t *testing.T, db *gorm.DB, org string, before map[string]string) map[string]string {
	t.Helper()
	after := snapshotOrganizationResourceLedger(t, db, org)
	const table = "saas_organization_resource_operations"
	for name, rows := range before {
		if name != table {
			require.Equal(t, rows, after[name], name)
		}
	}
	var previous, current []json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(before[table]), &previous))
	require.NoError(t, json.Unmarshal([]byte(after[table]), &current))
	require.Len(t, current, len(previous)+2)
	for _, row := range previous {
		require.Contains(t, current, row)
	}
	var failed, released int64
	require.NoError(t, db.Table(table).Where("organization_id=? AND operation_type='model_point_reserve' AND state='failed' AND failure_code='model_not_dispatched'", org).Count(&failed).Error)
	require.NoError(t, db.Table(table).Where(`organization_id=? AND operation_type='model_point_finalize' AND state='succeeded'
		AND immutable_result_snapshot::jsonb @> '{"State":"released","Points":0}'::jsonb`, org).Count(&released).Error)
	require.EqualValues(t, 1, failed)
	require.EqualValues(t, 1, released)
	return after
}

// Missing usage retains only the new hold. No debit or second hold is allowed on replay.
func requireNativePendingLedger(t *testing.T, db *gorm.DB, org string, committed int, invocation string, before map[string]string) map[string]string {
	t.Helper()
	require.NotEmpty(t, invocation)
	requireNativePointLedger(t, db, org, committed, invocation)
	after := snapshotOrganizationResourceLedger(t, db, org)
	var previous []struct {
		ResourceType        string `json:"resource_type"`
		Available, Consumed int64
	}
	require.NoError(t, json.Unmarshal([]byte(before["saas_organization_resource_buckets"]), &previous))
	for _, b := range previous {
		if b.ResourceType == "ai_point" {
			var available, reserved, consumed int64
			require.NoError(t, db.Raw("SELECT available, reserved, consumed FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", org).Row().Scan(&available, &reserved, &consumed))
			require.Equal(t, b.Consumed, consumed)
			require.Equal(t, b.Available, available+reserved)
			return after
		}
	}
	t.Fatal("missing original AI point balance")
	return nil
}

func checkSharedProductPlanning(t *testing.T, actor context.Context, server *httptest.Server, app *aiWorkbenchApplication, selection aiworkbench.TaskSelection, grants *titleGrants, calls *atomic.Int32, choose func(testing.TB, string)) {
	t.Helper()
	selection.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
	body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	status, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), body)
	require.NoError(t, err)
	require.Equal(t, 200, status, string(raw))
	var created struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(raw, &created))
	path := workbenchChatBase + "/" + created.Conversation.ID + "/messages"
	message, err := json.Marshal(workbenchMessageBody{Content: "Plan an English title for the selected product.", TaskSelection: &selection})
	require.NoError(t, err)
	send := func(key string) string {
		status, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, string(message))
		require.NoError(t, err)
		require.Equal(t, 200, status, string(raw))
		var plan struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(raw, &plan))
		require.NotEmpty(t, plan.ProposalID, string(raw))
		return plan.ProposalID
	}
	before := calls.Load()
	route := func() string {
		resolver := app.service.Plan.(*workbenchPlanner).routes
		policy, err := resolver.Resolve(actor, aicapability.TextInputIdentity{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchChatPlan})
		require.NoError(t, err)
		return policy.Profile.ModelID
	}
	grants.chatOnly.Store(true)
	status, denied, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), string(message))
	grants.chatOnly.Store(false)
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, status, string(denied))
	require.JSONEq(t, `{"code":"FORBIDDEN","messageAccepted":false}`, string(denied))
	require.Equal(t, before, calls.Load(), "Chat permission cannot authorize a plan whose execution is forbidden")

	firstKey := uuid.NewString()
	firstModel := route()
	firstProposal := send(firstKey)
	checkSharedPlanningCommand(t, actor, app, firstKey, firstProposal, selection, firstModel)
	require.Equal(t, before+1, calls.Load())
	clarifyKey := uuid.NewString()
	followUp, err := json.Marshal(workbenchMessageBody{Content: "Ask which verified title fact to use", TaskSelection: &selection})
	require.NoError(t, err)
	status, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", clarifyKey, string(followUp))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status, string(raw))
	clarified, err := app.store.GetCommand(actor, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, clarifyKey)
	require.NoError(t, err)
	require.Equal(t, aiworkbench.PlanningComplete, clarified.State)
	require.Equal(t, aiworkbench.PlanClarify, clarified.Mode)
	require.Empty(t, clarified.ProposalID)
	require.Equal(t, before+2, calls.Load())
	before++
	if choose == nil {
		return
	}
	choose(t, "second")
	secondModel := route()
	require.NotEqual(t, firstModel, secondModel)
	require.Equal(t, firstProposal, send(firstKey))
	require.Equal(t, before+1, calls.Load(), "a settled plan keeps its original receipt after switching models")
	secondKey := uuid.NewString()
	secondProposal := send(secondKey)
	checkSharedPlanningCommand(t, actor, app, secondKey, secondProposal, selection, secondModel)
	require.Equal(t, before+2, calls.Load())

	choose(t, "withdraw second evidence")
	require.Equal(t, secondProposal, send(secondKey), "the completed receipt stays readable after capability withdrawal")
	status, rejected, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), string(message))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status, string(rejected))
	require.Contains(t, string(rejected), string(aiworkbench.PlanningFailedBeforeDispatch))
	require.Equal(t, before+2, calls.Load(), "withdrawn capability must not run the legacy planner")
	choose(t, "restore second evidence")
	unknownBody, err := json.Marshal(workbenchMessageBody{Content: "Simulate lost usage after sending", TaskSelection: &selection})
	require.NoError(t, err)
	unknownKey := uuid.NewString()
	unknown := func() {
		status, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", unknownKey, string(unknownBody))
		require.NoError(t, err)
		require.Equal(t, http.StatusAccepted, status, string(raw))
		var receipt struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(raw, &receipt))
		require.Empty(t, receipt.ProposalID)
	}
	unknown()
	require.Equal(t, before+3, calls.Load())
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	command, err := app.store.GetCommand(actor, owner, unknownKey)
	require.NoError(t, err)
	ledger := app.agent.config.Ledger
	pending, err := ledger.ReadModelInvocation(actor, owner.OrganizationID, command.PlannerInvocationID)
	require.NoError(t, err)
	require.Equal(t, aicapability.InvocationDispatched, pending.Outcome)
	require.False(t, pending.UsageKnown)
	choose(t, "first")
	unknown()
	require.Equal(t, before+3, calls.Load(), "an uncertain old request must not be sent to the new model")
	retained, err := ledger.ReadModelInvocation(actor, owner.OrganizationID, command.PlannerInvocationID)
	require.NoError(t, err)
	require.Equal(t, pending, retained)
}

func checkSharedPlanningCommand(t *testing.T, ctx context.Context, app *aiWorkbenchApplication, key, id string, selection aiworkbench.TaskSelection, model string) {
	t.Helper()
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	command, err := app.store.GetCommand(ctx, scope, key)
	require.NoError(t, err)
	require.Equal(t, aiworkbench.PlanningComplete, command.State)
	snapshot, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
	require.NoError(t, err)
	profile := snapshot.Profile
	require.True(t, profile.UsesProductPlanning())
	require.Equal(t, model, profile.ModelID)
	proposal, err := app.store.GetProposal(ctx, scope, id)
	require.NoError(t, err)
	require.Equal(t, &selection, proposal.Selection())
	invocation, err := app.agent.config.Ledger.ReadModelInvocation(ctx, scope.OrganizationID, command.PlannerInvocationID)
	require.NoError(t, err)
	require.Equal(t, aicapability.InvocationSucceeded, invocation.Outcome)
	require.Equal(t, model, invocation.ModelID)
	require.Equal(t, command.InputHash, invocation.InputHash)
	require.True(t, invocation.UsageKnown)
}

func sharedPlanningFixtureLatestMessage(t *testing.T, prompt string) string {
	t.Helper()
	var input struct{ History [][2]string }
	require.NoError(t, json.Unmarshal([]byte(prompt), &input))
	require.NotEmpty(t, input.History)
	return input.History[len(input.History)-1][1]
}

type nativeTitleLostSettlementAcknowledgment struct {
	*resourceadapter.GormModelInvocationRepository
}

func (f nativeTitleLostSettlementAcknowledgment) ConfirmDirectModelSettlement(ctx context.Context, org, invocationID string) error {
	if err := f.GormModelInvocationRepository.ConfirmDirectModelSettlement(ctx, org, invocationID); err != nil {
		return err
	}
	return errors.New("synthetic settlement acknowledgment lost")
}

func testNativeTitleConfirmationThroughOwners(t *testing.T, actor context.Context, ownerDB *gorm.DB, grants *titleGrants, app *aiWorkbenchApplication,
	content *productAgentApplication, server *httptest.Server, call func(string, string, string, any, int) []byte,
	binding agent.Binding, calls *atomic.Int32,
) {
	t.Helper()
	require.NotNil(t, content.nativeWorkbenchTitle)
	bailian := t.Name() == "TestNativeBailianTitleConfirmationUsesWorkbenchAndDirectLedger"
	expectedSends, expectedSettlements := int32(4), 3
	if bailian {
		expectedSends, expectedSettlements = 2, 1
	}
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	before := snapshotOwnedChannelPointLedger(t, ownerDB)
	createChat := func() string {
		var conversation struct{ Conversation aiworkbench.Conversation }
		body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), json.RawMessage(body), 200), &conversation))
		return conversation.Conversation.ID
	}
	message := func(requirement string) workbenchMessageBody {
		return workbenchMessageBody{
			Content: requirement,
			TaskSelection: &aiworkbench.TaskSelection{
				Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
				Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
			},
		}
	}
	newProposal := func(requirement string) (string, aiworkbench.ExecutionProposal) {
		chatID := createChat()
		messageKey := uuid.NewString()
		var planned struct{ ProposalID string }
		before := calls.Load()
		require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase+"/"+chatID+"/messages", messageKey, message(requirement), 200), &planned))
		require.NotEmpty(t, planned.ProposalID)
		require.Equal(t, before, calls.Load())
		command, err := app.store.GetCommand(actor, owner, messageKey)
		require.NoError(t, err)
		require.True(t, command.DirectContentAccepted())
		require.Empty(t, command.PlannerInvocationID)
		require.Empty(t, command.ModelProfile)
		proposal, err := app.store.GetProposal(actor, owner, planned.ProposalID)
		require.NoError(t, err)
		require.True(t, proposal.UsesNativeTitleExecution())
		var page struct{ Proposals []workbenchProposalCard }
		require.NoError(t, json.Unmarshal(call("GET", workbenchChatBase+"/"+chatID, "", nil, 200), &page))
		require.Len(t, page.Proposals, 1)
		card := page.Proposals[0]
		require.Equal(t, proposal.ID, card.ID)
		require.True(t, card.ExecutionAuthorized, card.ModeUnavailableReason)
		require.True(t, card.ExecutionProfileReady)
		require.Zero(t, card.MaximumCostMicros)
		require.Zero(t, card.MaximumTokens)
		require.Zero(t, card.MaximumModelCalls)
		return chatID, proposal
	}
	if strings.HasPrefix(t.Name(), "TestNativeBailianTitleDiagnosticsUsesWorkbenchAndDirectLedger") {
		scenario := t.Name()[strings.LastIndex(t.Name(), "/")+1:]
		if scenario == "settlement_ack_lost" {
			content.config.Ledger.SetUsageSettler(nativeTitleLostSettlementAcknowledgment{content.points})
		}
		if scenario == "run_checkpoint_interrupted" {
			// Only the test database rejects the Run CAS after the real SDK
			// rounds and Resource transactions have already completed.
			require.NoError(t, ownerDB.Exec(
				`CREATE FUNCTION refuse_native_checkpoint() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
	RAISE EXCEPTION 'synthetic lost Run checkpoint';
END;
$$;
CREATE TRIGGER refuse_native_checkpoint BEFORE UPDATE ON product_agent_runs
FOR EACH ROW WHEN (OLD.phase = 'running' AND NEW.phase <> 'running')
EXECUTE FUNCTION refuse_native_checkpoint()`).Error)
		}
		chatID, proposal := newProposal("Check whether the title source resolves the missing material.")
		key := uuid.NewString()
		path := workbenchChatBase + "/" + chatID + "/proposals/" + proposal.ID + "/confirm"
		var confirmed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", path, key, nil, 200), &confirmed))
		require.False(t, confirmed.Task.CanReview)
		task, err := app.store.GetTask(actor, owner, confirmed.Task.ID)
		require.NoError(t, err)
		scope := agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}
		run, found, err := content.store.Lookup(actor, scope, binding, task.ExecutionRequestKey)
		require.NoError(t, err)
		require.True(t, found)
		if scenario == "run_checkpoint_interrupted" {
			require.Equal(t, agent.Running, run.State.Phase)
			require.Empty(t, run.State.History)
			require.Empty(t, run.State.PendingInvocationID)
			require.EqualValues(t, 2, calls.Load())

			restarted, err := aistore.NewStartupInvocationRecorder(actor, ownerDB)
			require.NoError(t, err)
			originals, err := restarted.ReadProductContentRunInvocations(actor, owner.OrganizationID, owner.ActorID, "member-B-admin", task.ID, run.State.RunID)
			require.NoError(t, err)
			require.Len(t, originals, 2)
			for _, original := range originals {
				require.Equal(t, aicapability.InvocationSucceeded, original.Outcome)
				require.True(t, original.UsageKnown)
				require.NoError(t, content.points.ConfirmModelInvocationSettlement(actor, owner.OrganizationID, original.InvocationID, run.State.RunID))
			}
			requireNativePointLedger(t, ownerDB, owner.OrganizationID, 2, "")
			var holds int64
			require.NoError(t, ownerDB.Table("saas_model_text_risk_holds").Where("organization_id = ?", owner.OrganizationID).Count(&holds).Error)
			require.Zero(t, holds)
			after := snapshotOwnedChannelPointLedger(t, ownerDB)
			require.Contains(t, string(call("POST", path, key, nil, 200)), task.ID)
			grants.acquisitionOnly.Store(true)
			t.Cleanup(func() { grants.acquisitionOnly.Store(false) })
			call("GET", workbenchChatBase+"/"+chatID, "", nil, 403)
			var reloaded struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"/"+task.ID, "", nil, 200), &reloaded))
			require.Equal(t, task.ID, reloaded.Task.ID)
			require.False(t, reloaded.Task.CanStart)
			require.False(t, reloaded.Task.CanReview)
			require.Equal(t, "unknown", reloaded.Task.UsageStatus)
			require.Equal(t, []workbenchContentUsageReceipt{
				{InvocationID: originals[0].InvocationID, UsageKnown: true, SettlementConfirmed: true, Tokens: 30},
				{InvocationID: originals[1].InvocationID, UsageKnown: true, SettlementConfirmed: true, Tokens: 39},
			}, reloaded.Task.UsageReceipts)

			require.NoError(t, ownerDB.Exec("DROP TRIGGER refuse_native_checkpoint ON product_agent_runs").Error)
			run.State.StartedAt = time.Now().Add(-3 * time.Minute)
			run.State.Deadline = time.Now().Add(-time.Minute)
			payload, err := json.Marshal(run)
			require.NoError(t, err)
			update := ownerDB.Exec("UPDATE product_agent_runs SET payload = ? WHERE run_id = ?", payload, run.State.RunID)
			require.NoError(t, update.Error)
			require.EqualValues(t, 1, update.RowsAffected)
			taskPath := workbenchTaskBase + "/" + task.ID
			require.Contains(t, string(call("GET", taskPath, "", nil, 200)), `"canReconcile":true`)
			reconcileKey := uuid.NewString()
			reconciled := call("POST", taskPath+"/start", reconcileKey, nil, 200)
			require.Contains(t, string(reconciled), `"reason":"EXECUTION_OUTCOME_UNKNOWN"`)
			require.Contains(t, string(call("POST", taskPath+"/start", reconcileKey, nil, 200)), `"replay":true`)
			require.NoError(t, json.Unmarshal(call("GET", taskPath, "", nil, 200), &reloaded))
			require.Len(t, reloaded.Task.UsageReceipts, 2)
			require.Equal(t, "unknown", reloaded.Task.UsageStatus)
			require.False(t, reloaded.Task.CanReview)
			require.Empty(t, reloaded.Task.ReviewID)
			require.EqualValues(t, 2, calls.Load())
			require.Equal(t, after, snapshotOwnedChannelPointLedger(t, ownerDB))
			return
		}
		if scenario == "invalid_tool" || scenario == "contradictory_usage" || scenario == "settlement_ack_lost" {
			require.EqualValues(t, 1, calls.Load())
			require.Empty(t, run.State.Candidate.Changes)
			var invocationID string
			for _, observation := range run.State.History {
				require.Empty(t, observation.ProviderToolCallID)
				if observation.InvocationID != "" {
					require.Empty(t, invocationID)
					invocationID = observation.InvocationID
				}
			}
			require.NotEmpty(t, invocationID)
			record, err := content.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, invocationID)
			require.NoError(t, err)
			var consumed int64
			require.NoError(t, ownerDB.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id = ? AND resource_type = 'ai_point'", owner.OrganizationID).Scan(&consumed).Error)
			if scenario == "invalid_tool" {
				require.Equal(t, agent.StopInvalidOutput, run.State.StopReason)
				require.Empty(t, run.State.PendingInvocationID)
				require.EqualValues(t, 30, run.State.Usage.Tokens)
				require.EqualValues(t, 1, run.State.Usage.ModelCalls)
				require.Equal(t, aicapability.InvocationUsageObservedFailed, record.Outcome)
				require.True(t, record.UsageKnown)
				require.EqualValues(t, 50_000, consumed)
				require.NoError(t, content.points.ConfirmModelInvocationSettlement(actor, owner.OrganizationID, invocationID, run.State.RunID))
			} else if scenario == "contradictory_usage" {
				require.Equal(t, agent.StopModelUnknown, run.State.StopReason)
				require.Equal(t, invocationID, run.State.PendingInvocationID)
				require.Equal(t, aicapability.InvocationDispatched, record.Outcome)
				require.False(t, record.UsageKnown)
				require.Zero(t, consumed)
				requireNativePendingLedger(t, ownerDB, owner.OrganizationID, 0, invocationID, before)
			} else {
				require.Equal(t, agent.StopModelUnknown, run.State.StopReason)
				require.Equal(t, invocationID, run.State.PendingInvocationID)
				require.Equal(t, aicapability.InvocationSucceeded, record.Outcome)
				require.True(t, record.UsageKnown)
				require.EqualValues(t, 50_000, consumed)
				require.NoError(t, content.points.ConfirmModelInvocationSettlement(actor, owner.OrganizationID, invocationID, run.State.RunID))
			}
			if scenario != "contradictory_usage" {
				requireNativePointLedger(t, ownerDB, owner.OrganizationID, 1, "")
			}
			after := snapshotOwnedChannelPointLedger(t, ownerDB)
			require.Contains(t, string(call("POST", path, key, nil, 200)), task.ID)
			require.Equal(t, after, snapshotOwnedChannelPointLedger(t, ownerDB))
			require.EqualValues(t, 1, calls.Load())
			return
		}
		require.EqualValues(t, 2, calls.Load())
		require.Equal(t, agent.Interrupted, run.State.Phase)
		require.Equal(t, []string{"The source does not establish the material."}, run.State.Unresolved)
		require.Empty(t, run.State.Candidate.Changes)
		var observations []int
		var toolReads int
		for _, observation := range run.State.History {
			if observation.ProviderToolCallID == "call_native_title_source" {
				toolReads++
				require.Equal(t, commercetool.AuditStatusRecorded, observation.AuditStatus)
			}
			if observation.InvocationID == "" {
				continue
			}
			record, err := content.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, observation.InvocationID)
			require.NoError(t, err)
			require.True(t, record.UsageKnown)
			require.Equal(t, aicapability.InvocationDirectSettlementV1, record.SettlementVersion)
			require.NoError(t, content.points.ConfirmModelInvocationSettlement(actor, owner.OrganizationID, record.InvocationID, run.State.RunID))
			observations = append(observations, record.TotalTokens)
		}
		require.Equal(t, 1, toolReads)
		require.Equal(t, []int{30, 39}, observations)
		var consumed int64
		require.NoError(t, ownerDB.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id = ? AND resource_type = 'ai_point'", owner.OrganizationID).Scan(&consumed).Error)
		require.EqualValues(t, 105_000, consumed)
		requireNativePointLedger(t, ownerDB, owner.OrganizationID, 2, "")
		after := snapshotOwnedChannelPointLedger(t, ownerDB)
		require.Contains(t, string(call("POST", path, key, nil, 200)), task.ID)
		require.Equal(t, after, snapshotOwnedChannelPointLedger(t, ownerDB))
		require.EqualValues(t, 2, calls.Load())
		taskPath := workbenchTaskBase + "/" + task.ID
		var paused struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("GET", taskPath, "", nil, 200), &paused))
		require.True(t, paused.Task.CanResume, paused.Task.Reason)
		resumeKey := uuid.NewString()
		feedback := map[string]string{"revision": paused.Task.AgentRevision, "feedback": "Use only the saved product name."}
		var resumed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", taskPath+"/resume", resumeKey, feedback, 200), &resumed))
		require.True(t, resumed.Task.CanReview, "sends=%d resumed=%+v", calls.Load(), resumed.Task)
		require.Equal(t, paused.Task.AgentRunID, resumed.Task.AgentRunID)
		require.EqualValues(t, 3, calls.Load())
		require.NoError(t, ownerDB.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id = ? AND resource_type = 'ai_point'", owner.OrganizationID).Scan(&consumed).Error)
		require.EqualValues(t, 155_000, consumed)
		requireNativePointLedger(t, ownerDB, owner.OrganizationID, 3, "")
		afterResume := snapshotOwnedChannelPointLedger(t, ownerDB)
		require.Contains(t, string(call("POST", taskPath+"/resume", resumeKey, feedback, 200)), task.ID)
		require.EqualValues(t, 3, calls.Load())
		require.Equal(t, afterResume, snapshotOwnedChannelPointLedger(t, ownerDB))

		var reviewed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", taskPath+"/review", uuid.NewString(), nil, 200), &reviewed))
		result := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
		require.Equal(t, "pending", result.State)
		require.NotNil(t, result.Content)
		require.Len(t, result.Content.After, 1)
		require.Equal(t, "title", result.Content.After[0].Field)
		require.NotEmpty(t, result.Evidence)
		require.EqualValues(t, 3, calls.Load(), "original Review does not send again")
		return
	}
	chatID, proposal := newProposal("Write an English title using the saved facts. Keep the original product name.")
	scope := agent.Scope{OrganizationID: "B", ActorID: "admin"}
	const fixtureCalls = 1
	key := uuid.NewString()
	confirmPath := workbenchChatBase + "/" + chatID + "/proposals/" + proposal.ID + "/confirm"
	var available int64
	require.NoError(t, ownerDB.Raw("SELECT available FROM saas_organization_resource_buckets WHERE organization_id = ? AND resource_type = 'ai_point'", owner.OrganizationID).Scan(&available).Error)
	require.Positive(t, available)
	require.NoError(t, ownerDB.Exec("UPDATE saas_organization_resource_buckets SET available = 0 WHERE organization_id = ? AND resource_type = 'ai_point'", owner.OrganizationID).Error)
	require.Contains(t, string(call("POST", confirmPath, key, nil, 409)), "CONTENT_POINTS_INSUFFICIENT")
	require.Zero(t, calls.Load())
	_, acceptedWithoutFunds, err := app.store.LookupTask(actor, owner, chatID, proposal.ID, key)
	require.NoError(t, err)
	require.False(t, acceptedWithoutFunds)
	requireNativePointLedger(t, ownerDB, owner.OrganizationID, 0, "")
	require.NoError(t, ownerDB.Exec("UPDATE saas_organization_resource_buckets SET available = ? WHERE organization_id = ? AND resource_type = 'ai_point'", available, owner.OrganizationID).Error)
	// Two callers confirm the same original command together. The first
	// receipt may be returned while its Run is still executing.
	type confirmationResult struct {
		status int
		body   []byte
		err    error
	}
	begin := make(chan struct{})
	results := make(chan confirmationResult, 2)
	for range 2 {
		go func() {
			<-begin
			status, body, err := acquisitionHTTPRequest(server, "POST", confirmPath, owner.ActorID, owner.OrganizationID, key, "")
			results <- confirmationResult{status: status, body: body, err: err}
		}()
	}
	close(begin)
	var confirmed struct{ Task workbenchTaskView }
	for range 2 {
		result := <-results
		require.NoError(t, result.err)
		require.Equal(t, http.StatusOK, result.status, string(result.body))
		var reply struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(result.body, &reply))
		require.NotEmpty(t, reply.Task.ID)
		if confirmed.Task.ID != "" {
			require.Equal(t, confirmed.Task.ID, reply.Task.ID)
		}
		confirmed = reply
	}
	require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"/"+confirmed.Task.ID, "", nil, 200), &confirmed))
	require.True(t, confirmed.Task.CanReview, confirmed)
	require.EqualValues(t, fixtureCalls, calls.Load())
	task, err := app.store.GetTask(actor, owner, confirmed.Task.ID)
	require.NoError(t, err)
	snapshot, err := content.configuration.LoadSnapshot(actor, scope, task.ConfigurationSnapshotRef)
	require.NoError(t, err)
	require.Equal(t, agent.RuntimeADKNativeContentV1, snapshot.Request.RuntimeVersion)
	require.Empty(t, snapshot.Request.BudgetVersion)
	require.Empty(t, snapshot.Request.EstimatedTextApproval)
	require.Equal(t, proposal.ExecutionLimits, snapshot.Request.Limits)
	run, found, err := content.store.Lookup(actor, scope, binding, task.ExecutionRequestKey)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, agent.HumanReviewRequired, run.State.Phase)
	var invocations []agent.Observation
	for _, observation := range run.State.History {
		if observation.InvocationID != "" {
			invocations = append(invocations, observation)
		}
	}
	require.Len(t, invocations, fixtureCalls)
	invocation, err := content.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, invocations[0].InvocationID)
	require.NoError(t, err)
	require.True(t, invocation.UsageKnown)
	require.EqualValues(t, 30, invocation.TotalTokens)
	require.Equal(t, aicapability.InvocationDirectSettlementV1, invocation.SettlementVersion)
	require.Equal(t, aicapability.TextEstimate{}, invocation.TextEstimate)
	require.Equal(t, task.ID, invocation.BusinessTaskID)
	var sharedAccount string
	require.NoError(t, ownerDB.Table("ai_invocations").Where("tenant_id = ? AND invocation_id = ?", owner.OrganizationID, invocation.InvocationID).
		Select("coalesce(shared_dispatch_account, '')").Scan(&sharedAccount).Error)
	require.Equal(t, nativeTitleFixturePayer, sharedAccount)
	require.NotNil(t, invocation.BillableUsage)
	expectedDebit, err := invocation.OfficialTariff.SettlementMicropoints(*invocation.BillableUsage)
	require.NoError(t, err)
	if bailian {
		require.Equal(t, "qwen4-max", invocation.ModelID)
		require.Equal(t, "native-bailian-1", invocation.ProviderRequestID)
		require.EqualValues(t, 50_000, expectedDebit)
		t.Logf("Qwen synthetic tariff settled %d micropoints from %d tokens", expectedDebit, invocation.TotalTokens)
	} else {
		require.EqualValues(t, 40_314, expectedDebit)
	}
	var remaining, consumed int64
	row := ownerDB.Raw("SELECT available, consumed FROM saas_organization_resource_buckets WHERE organization_id = ? AND resource_type = 'ai_point'", owner.OrganizationID).Row()
	require.NoError(t, row.Scan(&remaining, &consumed))
	require.Equal(t, available-expectedDebit, remaining)
	require.Equal(t, expectedDebit, consumed)
	require.NoError(t, content.points.ConfirmModelInvocationSettlement(actor, owner.OrganizationID, invocation.InvocationID, run.State.RunID))

	requireNativePointLedger(t, ownerDB, owner.OrganizationID, 1, "")
	after := snapshotOwnedChannelPointLedger(t, ownerDB)
	require.NotEqual(t, before, after)
	require.Contains(t, string(call("POST", confirmPath, key, nil, 200)), task.ID)
	require.Equal(t, after, snapshotOwnedChannelPointLedger(t, ownerDB))
	require.EqualValues(t, fixtureCalls, calls.Load())

	var reviewed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+task.ID+"/review", uuid.NewString(), nil, 200), &reviewed))
	result := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
	require.Equal(t, "pending", result.State)
	require.NotNil(t, result.Content)
	require.Len(t, result.Content.After, 1)
	require.Equal(t, "title", result.Content.After[0].Field)

	if !bailian {
		chatID, diagnostic := newProposal("Check whether the source establishes the missing material before proposing a title.")
		confirmDiagnostic := workbenchChatBase + "/" + chatID + "/proposals/" + diagnostic.ID + "/confirm"
		require.NoError(t, json.Unmarshal(call("POST", confirmDiagnostic, uuid.NewString(), nil, 200), &confirmed))
		require.False(t, confirmed.Task.CanReview)
		require.EqualValues(t, 3, calls.Load())
		task, err = app.store.GetTask(actor, owner, confirmed.Task.ID)
		require.NoError(t, err)
		run, found, err = content.store.Lookup(actor, scope, binding, task.ExecutionRequestKey)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, agent.Interrupted, run.State.Phase)
		require.Equal(t, []string{"The source does not establish the material."}, run.State.Unresolved)
		require.Empty(t, run.State.Candidate.Changes)
		var diagnostics int
		var settled int
		for _, observation := range run.State.History {
			if observation.ProviderToolCallID == "call_native_title_source" {
				require.Equal(t, commercetool.AuditStatusRecorded, observation.AuditStatus)
				diagnostics++
			}
			if observation.InvocationID != "" {
				invocation, err := content.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, observation.InvocationID)
				require.NoError(t, err)
				require.Equal(t, aicapability.InvocationDirectSettlementV1, invocation.SettlementVersion)
				require.True(t, invocation.UsageKnown)
				require.NoError(t, content.points.ConfirmModelInvocationSettlement(actor, owner.OrganizationID, invocation.InvocationID, run.State.RunID))
				settled++
			}
		}
		require.Equal(t, 1, diagnostics)
		require.Equal(t, 2, settled)
		requireNativePointLedger(t, ownerDB, owner.OrganizationID, 3, "")
	}

	chatID, unknown := newProposal("Draft a title, then preserve this task if the provider reports no usage.")
	unknownConfirm := workbenchChatBase + "/" + chatID + "/proposals/" + unknown.ID + "/confirm"
	unknownKey := uuid.NewString()
	beforeUnknown := snapshotOwnedChannelPointLedger(t, ownerDB)
	require.NoError(t, json.Unmarshal(call("POST", unknownConfirm, unknownKey, nil, 200), &confirmed))
	require.False(t, confirmed.Task.CanReview)
	require.Equal(t, expectedSends, calls.Load())
	task, err = app.store.GetTask(actor, owner, confirmed.Task.ID)
	require.NoError(t, err)
	run, found, err = content.store.Lookup(actor, scope, binding, task.ExecutionRequestKey)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, agent.StopModelUnknown, run.State.StopReason)
	pending := run.State.PendingInvocationID
	require.NotEmpty(t, pending)
	fact, err := content.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, pending)
	require.NoError(t, err)
	require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
	require.False(t, fact.UsageKnown)
	afterUnknown := requireNativePendingLedger(t, ownerDB, owner.OrganizationID, expectedSettlements, pending, beforeUnknown)
	require.Contains(t, string(call("POST", unknownConfirm, unknownKey, nil, 200)), task.ID)
	require.Contains(t, string(call("GET", workbenchTaskBase+"/"+task.ID, "", nil, 200)), task.ID)
	readBack, err := content.config.Ledger.ReadModelInvocation(actor, owner.OrganizationID, pending)
	require.NoError(t, err)
	require.Equal(t, fact, readBack)
	restarted, err := aistore.NewStartupInvocationRecorder(actor, ownerDB)
	require.NoError(t, err)
	originals, err := restarted.ReadProductContentRunInvocations(actor, owner.OrganizationID, owner.ActorID, fact.MemberID, task.ID, run.State.RunID)
	require.NoError(t, err)
	require.Equal(t, []aicapability.InvocationRecord{fact}, originals)
	require.Equal(t, afterUnknown, snapshotOwnedChannelPointLedger(t, ownerDB))
	require.Equal(t, expectedSends, calls.Load())

	blockedChat, blockedProposal := newProposal("Create another English title from the saved product facts.")
	blockedConfirm := workbenchChatBase + "/" + blockedChat + "/proposals/" + blockedProposal.ID + "/confirm"
	var blocked struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", blockedConfirm, uuid.NewString(), nil, 200), &blocked))
	require.False(t, blocked.Task.CanReview)
	blockedTask, err := app.store.GetTask(actor, owner, blocked.Task.ID)
	require.NoError(t, err)
	blockedRun, found, err := content.store.Lookup(actor, scope, binding, blockedTask.ExecutionRequestKey)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, agent.StopDependency, blockedRun.State.StopReason)
	require.Empty(t, blockedRun.State.PendingInvocationID)
	require.Equal(t, expectedSends, calls.Load(), "the unresolved shared payer blocks a separate new Chat")
	require.Equal(t, afterUnknown, snapshotOwnedChannelPointLedger(t, ownerDB))

	var purposes []string
	require.NoError(t, ownerDB.Table("ai_invocations").Where("tenant_id = ?", owner.OrganizationID).Pluck("operation", &purposes).Error)
	purpose := string(aicapability.OperationProductContentDecision)
	require.Len(t, purposes, int(expectedSends))
	for _, op := range purposes {
		require.Equal(t, purpose, op)
	}
	var sharedInvocations int64
	require.NoError(t, ownerDB.Table("ai_invocations").Where("tenant_id = ? AND shared_dispatch_account = ?", owner.OrganizationID, nativeTitleFixturePayer).
		Count(&sharedInvocations).Error)
	require.EqualValues(t, expectedSends, sharedInvocations)
	var sharedUsageObserved int64
	require.NoError(t, ownerDB.Table("ai_invocations").
		Where("tenant_id = ? AND shared_dispatch_account = ? AND shared_usage_observed_at IS NOT NULL", owner.OrganizationID, nativeTitleFixturePayer).
		Count(&sharedUsageObserved).Error)
	require.EqualValues(t, expectedSettlements, sharedUsageObserved)
	requireNativePointLedger(t, ownerDB, owner.OrganizationID, expectedSettlements, pending)
	var riskHolds int64
	require.NoError(t, ownerDB.Table("saas_model_text_risk_holds").Where("organization_id = ?", owner.OrganizationID).Count(&riskHolds).Error)
	require.Zero(t, riskHolds)

	// A selected title stays on the isolated route when its payer policy is unavailable,
	// including the ordinary browser payload that still carries the optional budget version.
	missingPolicy := content.config.nativeTitle
	content.config.nativeTitle = &isolatedNativeContentConfig{}
	missingPolicyChat := createChat()
	missingPolicyKey := uuid.NewString()
	missingPolicyMessage := message("Prepare a title while the shared payment policy is unavailable.")
	missingPolicyMessage.BudgetVersion = aicapability.AuthorizedTextBudgetVersion
	rejectedPolicy := call("POST", workbenchChatBase+"/"+missingPolicyChat+"/messages", missingPolicyKey, missingPolicyMessage, 503)
	content.config.nativeTitle = missingPolicy
	require.Contains(t, string(rejectedPolicy), "DEPENDENCY_UNAVAILABLE")
	_, err = app.store.GetCommand(actor, owner, missingPolicyKey)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	require.Equal(t, expectedSends, calls.Load(), "an unavailable payer policy must not reach the legacy planner")
	require.Equal(t, afterUnknown, snapshotOwnedChannelPointLedger(t, ownerDB))

	// The server still selects the isolated path even if its runtime is unavailable.
	content.nativeWorkbenchTitle = nil
	missingRuntime := workbenchChatBase + "/" + createChat() + "/messages"
	rejected := call("POST", missingRuntime, uuid.NewString(), message("Prepare a title with the native executor offline."), 503)
	require.Contains(t, string(rejected), "DEPENDENCY_UNAVAILABLE")
	require.Equal(t, expectedSends, calls.Load(), "an unavailable native runtime must not reach the old planner")
	require.Equal(t, afterUnknown, snapshotOwnedChannelPointLedger(t, ownerDB))

	// The original manual Review alone can create a new Catalog version.
	require.Nil(t, result.Receipt)
	titleApply(t, server, result, uuid.NewString(), 409)
	accepted := titleDecision(t, server, result, "accept", "admin", "", 200)
	adoptionKey := uuid.NewString()
	applied := titleApply(t, server, accepted, adoptionKey, 200)
	require.NotNil(t, applied.Receipt)
	priorVersion, err := strconv.ParseUint(binding.CatalogVersion, 10, 64)
	require.NoError(t, err)
	require.Greater(t, applied.Receipt.ProductVersion, priorVersion)
	readBackReview := titleCall(t, server, "GET", titleBasePath+"/"+applied.ID, "admin", "B", "", "", 200)
	require.Equal(t, applied.Receipt, readBackReview.Receipt)
	require.Equal(t, expectedSends, calls.Load(), "manual adoption must never send a model request")
	require.Equal(t, afterUnknown, snapshotOwnedChannelPointLedger(t, ownerDB))
}

func replyNativeTitleFixture(t *testing.T, w http.ResponseWriter, raw []byte) {
	t.Helper()
	var request struct {
		Messages []struct {
			Role       string
			Content    string
			ToolCallID string `json:"tool_call_id"`
		}
	}
	require.NoError(t, json.Unmarshal(raw, &request))
	require.NotEmpty(t, request.Messages)
	reply := `{"Candidate":{"Changes":[{"Field":"title","Value":"Synthetic Product B","EvidenceIDs":["981645030344"]}]}}`
	message, finish := fmt.Sprintf(`{"role":"assistant","content":%q}`, reply), "stop"
	if strings.Contains(string(raw), "Check whether the source establishes the missing material") {
		last := request.Messages[len(request.Messages)-1]
		if last.Role == "tool" {
			require.Equal(t, "call_native_title_source", last.ToolCallID)
			require.Contains(t, last.Content, "requested_reference")
			message = fmt.Sprintf(`{"role":"assistant","content":%q}`, `{"Unresolved":["The source does not establish the material."]}`)
		} else {
			message = `{"role":"assistant","content":null,"tool_calls":[{"id":"call_native_title_source","type":"function","function":{"name":"inspect_product_source","arguments":"{}"}}]}`
			finish = "tool_calls"
		}
	} else if strings.Contains(string(raw), "preserve this task if the provider reports no usage") {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"native-title-unknown-fixture","object":"chat.completion","created":1,"model":"gpt-5.4-mini-2026-03-17","choices":[{"index":0,"message":%s,"finish_reason":"stop"}]}`, message)
		return
	} else {
		require.Contains(t, string(raw), "Keep the original product name.")
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"id":"native-title-fixture","object":"chat.completion","created":1,"model":"gpt-5.4-mini-2026-03-17","choices":[{"index":0,"message":%s,"finish_reason":%q}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0},"completion_tokens_details":{"reasoning_tokens":0}}}`, message, finish)
}
