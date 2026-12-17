package target

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	amazonmarket "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/amazonus"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	shopify "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	temugoods "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/goods"
	temumodel "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/model"
	tiktok "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/tiktokshop"
	walmart "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"reflect"
	"time"
)

var ErrTargetUnknown = errors.New("listing target command outcome is unknown; read the original command key")

// Target records use the current private source selection. They neither wrap
// the older local draft service nor accept ProductKey as read authority.
type TargetInput struct {
	Shopify           *shopify.Input            `json:"shopify,omitempty"`
	Amazon            *amazonmarket.DraftInput  `json:"amazon,omitempty"`
	LocalTrial        *LocalTrial               `json:"localTrial,omitempty"`
	TargetID          string                    `json:"targetId,omitempty"`
	ColorPartition    *ColorPartition           `json:"colorPartition,omitempty"`
	WalmartRules      *walmart.RuleSelection    `json:"walmartRules,omitempty"`
	SourceID          string                    `json:"sourceId"`
	StoreID           string                    `json:"storeId"`
	ExpectedRevision  int64                     `json:"expectedRevision"`
	EffectiveVersion  uint64                    `json:"effectiveVersion,string"`
	ApplyReceiptID    string                    `json:"applyReceiptId,omitempty"`
	Draft             goods.OfficialDraftInput  `json:"draft"`
	TemuRules         *temumodel.RuleSelection  `json:"temuRules,omitempty"`
	Temu              *temugoods.DraftInput     `json:"temu,omitempty"`
	TikTok            *tiktok.DraftInput        `json:"tiktok,omitempty"`
	Walmart           *walmart.DraftInput       `json:"walmart,omitempty"`
	TikTokRules       *tiktok.RuleSelection     `json:"tiktokRules,omitempty"`
	CompletionDraft   *CompletionDraftSelection `json:"completionDraft,omitempty"`
	SheinSalesMapping *SheinSalesMapping        `json:"sheinSalesMapping,omitempty"`
	SheinImport       *SheinImport              `json:"sheinImport,omitempty"`
}
type TargetRecord struct {
	PODPrivateMainImage      *PODPrivateMainImage                  `json:"podPrivateMainImage,omitempty"`
	Shopify                  *shopify.Draft                        `json:"shopify,omitempty"`
	Amazon                   *AmazonTarget                         `json:"amazon,omitempty"`
	LocalTrial               *LocalTrial                           `json:"localTrial,omitempty"`
	ID                       string                                `json:"id"`
	TargetID                 string                                `json:"targetId"`
	Revision                 int64                                 `json:"revision"`
	Source                   preparation.SourceItem                `json:"source"`
	EffectiveVersion         uint64                                `json:"effectiveVersion,string"`
	ApplyReceiptID           string                                `json:"applyReceiptId,omitempty"`
	ProductHash              string                                `json:"productHash"`
	InventoryHash            string                                `json:"inventoryHash"`
	RulesHash                string                                `json:"rulesHash"`
	Merchant                 storecenter.ProductMerchantBinding    `json:"merchant"`
	Input                    TargetInput                           `json:"input"`
	Result                   goods.OfficialDraft                   `json:"result"`
	ImageObservations        []goods.OfficialImageObservation      `json:"imageObservations,omitempty"`
	ProofObservations        []goods.OfficialStockProofObservation `json:"proofObservations,omitempty"`
	Temu                     *temugoods.Draft                      `json:"temu,omitempty"`
	TemuRuleSnapshot         *temugoods.RuleSnapshot               `json:"temuRuleSnapshot,omitempty"`
	TemuImageObservations    []temugoods.ImageObservation          `json:"temuImageObservations,omitempty"`
	TikTok                   *tiktok.Draft                         `json:"tiktok,omitempty"`
	Walmart                  *walmart.Draft                        `json:"walmart,omitempty"`
	WalmartRuleSnapshot      *walmart.RuleSnapshot                 `json:"walmartRuleSnapshot,omitempty"`
	WalmartImageObservations []walmart.ImageObservation            `json:"walmartImageObservations,omitempty"`
	TikTokRuleSnapshot       *tiktok.RuleSnapshot                  `json:"tiktokRuleSnapshot,omitempty"`
	TikTokImageObservations  []tiktok.ImageObservation             `json:"tiktokImageObservations,omitempty"`
	CreatedAt                time.Time                             `json:"createdAt"`
}
type TargetReceipt struct {
	Record   TargetRecord `json:"record"`
	Replayed bool         `json:"replayed"`
}

// TargetCommitFacts are transient owner reads for a local Agent adoption.
// They are not accepted from HTTP/model output or persisted as another fact.
type TargetCommitFacts struct {
	Record    TargetRecord
	Rules     goods.OfficialRuleSnapshot
	Inventory asset.ApprovedAssetInventory
}

// TargetAgentGuard rechecks the exact run/configuration/current execution mode
// at the existing Target transaction's new-write checkpoints.
type TargetAgentGuard func(context.Context, TargetCommitFacts) error

type TargetPrepared struct {
	scope             collection.Scope
	key, inputHash    string
	source            preparation.AuthorizedSource
	record            TargetRecord
	agentGuard        TargetAgentGuard
	rules             goods.OfficialRuleSnapshot
	inventory         asset.ApprovedAssetInventory
	completionVersion func(context.Context) error
}

func (p TargetPrepared) Read(ctx context.Context) (collection.Scope, string, string, TargetRecord, error) {
	scope, source, _, err := p.source.Read(ctx)
	if err != nil || scope != p.scope || source != p.record.Source || !collection.ValidID(p.key) || collection.Digest(p.record.Input) != p.inputHash {
		return collection.Scope{}, "", "", TargetRecord{}, ErrForbidden
	}
	if p.completionVersion != nil {
		if err = p.completionVersion(ctx); err != nil {
			return collection.Scope{}, "", "", TargetRecord{}, err
		}
	}
	cloned, err := cloneTarget(p.record)
	if err != nil {
		return collection.Scope{}, "", "", TargetRecord{}, ErrUnavailable
	}
	return scope, p.key, p.inputHash, cloned, nil
}

// CheckAgentCommit is separate from Read so a committed command can be replayed
// under current read authority without applying a gate for a new mutation.
func (p TargetPrepared) CheckAgentCommit(ctx context.Context) error {
	if p.agentGuard == nil {
		return nil
	}
	_, _, _, value, err := p.Read(ctx)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(TargetCommitFacts{Record: value, Rules: p.rules, Inventory: p.inventory})
	if err != nil {
		return ErrUnavailable
	}
	var copied TargetCommitFacts
	if json.Unmarshal(raw, &copied) != nil {
		return ErrUnavailable
	}
	return p.agentGuard(ctx, copied)
}
func cloneTarget(input TargetRecord) (TargetRecord, error) {
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > MaxPayloadBytes {
		return TargetRecord{}, ErrTooLarge
	}
	var output TargetRecord
	err = json.Unmarshal(raw, &output)
	return output, err
}

type TargetSourceSelector interface {
	Select(context.Context, string) (preparation.AuthorizedSource, error)
}

type TargetExecutionSourceSelector interface {
	SelectForExecution(context.Context, collection.Scope, string) (preparation.AuthorizedSource, error)
}
type EffectiveTargetProductReader interface {
	ReadEffectiveTargetProduct(context.Context, preparation.AuthorizedSource, uint64, string) (catalog.PublishedSnapshot, error)
}

type ApprovedAssetReader interface {
	GetApprovedInventory(context.Context, asset.InventoryScope) (asset.ApprovedAssetInventory, error)
}
type TargetRuleReader interface {
	ReadTargetRules(context.Context, collection.Scope, string, goods.OfficialDraftInput) (storecenter.ProductMerchantBinding, goods.OfficialRuleSnapshot, error)
}
type TargetTemuRuleReader interface {
	ReadTemuTargetRules(context.Context, collection.Scope, string, temumodel.RuleSelection) (storecenter.ProductMerchantBinding, temugoods.RuleSnapshot, error)
}

type TargetTemuImageReader interface {
	ProbeTemu(context.Context, asset.ApprovedAsset, int64, int64, string) (temugoods.ImageObservation, error)
}

type TargetTikTokRuleReader interface {
	ReadTikTokTargetRules(context.Context, collection.Scope, string, tiktok.RuleSelection) (storecenter.ProductMerchantBinding, tiktok.RuleSnapshot, error)
}
type TargetTikTokImageReader interface {
	ProbeTikTok(context.Context, asset.ApprovedAsset, string) (tiktok.ImageObservation, error)
}

type TargetQuery interface {
	ReadTargetHead(context.Context, collection.Scope, string) (TargetRecord, error)
	ReadTargetRecord(context.Context, collection.Scope, string) (TargetRecord, error)
	ReadTargetCommand(context.Context, collection.Scope, string) (TargetReceipt, error)
}
type TargetRepository interface {
	TargetQuery
	FindTargetCommand(context.Context, collection.Scope, string, string) (TargetReceipt, error)
	// SaveTarget replays an exact committed command before applying any new
	// Agent write gate. New writes check CheckAgentCommit after CAS and again
	// before commit, rolling back all record/head/command effects on denial.
	SaveTarget(context.Context, TargetPrepared) (TargetReceipt, error)
}
type TargetDependencies struct {
	PODPrivateImage        func(context.Context, collection.Scope, preparation.SourceItem, catalog.PublishedSnapshot) (PODPrivateMainImage, error)
	ShopifyStores          ShopifyTargetStore
	Amazon                 AmazonTargetPreparer
	Sources                TargetSourceSelector
	Products               EffectiveTargetProductReader
	Assets                 ApprovedAssetReader
	Rules                  TargetRuleReader
	TemuRules              TargetTemuRuleReader
	TemuImages             TargetTemuImageReader
	TikTokRules            TargetTikTokRuleReader
	TikTokImages           TargetTikTokImageReader
	WalmartRules           TargetWalmartRuleReader
	WalmartImages          TargetWalmartImageReader
	CompletionVersions     TargetCompletionVersionReader
	Records                TargetRepository
	Images                 TargetImageReader
	Authorizer             preparation.Authorizer
	ExecutionSources       TargetExecutionSourceSelector
	ExecutionAuthorization collection.ExecutionAuthorizer
}
type TargetService struct {
	dependencies TargetDependencies
	localTrial   *LocalTrialPolicy
}

func NewTargetService(d TargetDependencies) (*TargetService, error) {
	if d.Sources == nil || d.Products == nil || d.Assets == nil || d.Rules == nil || d.Records == nil || d.Authorizer == nil || d.Images == nil {
		return nil, ErrUnavailable
	}
	return &TargetService{dependencies: d}, nil
}
func TargetIdentity(scope collection.Scope, sourceID, storeID string) string {
	return collection.StableID(scope.OrganizationID, scope.ActorID, "supply-target", sourceID, storeID)
}
func (s *TargetService) Create(ctx context.Context, key string, input TargetInput) (TargetReceipt, error) {
	return s.createForRequest(ctx, key, input, nil)
}

// CreateForAgent only exposes the existing local Target owner. A nonnil guard
// is mandatory and cannot be selected or supplied by an untrusted caller.
func (s *TargetService) CreateForAgent(ctx context.Context, key string, input TargetInput, guard TargetAgentGuard) (TargetReceipt, error) {
	if guard == nil || input.ColorPartition != nil || input.LocalTrial != nil || s != nil && s.localTrial != nil {
		return TargetReceipt{}, ErrForbidden
	}
	return s.createForRequest(ctx, key, input, guard)
}

func (s *TargetService) createForRequest(ctx context.Context, key string, input TargetInput, guard TargetAgentGuard) (TargetReceipt, error) {
	if ctx == nil || s == nil {
		return TargetReceipt{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	scope, err := s.authorizeTarget(ctx, preparation.PermissionManage)
	if err != nil {
		return TargetReceipt{}, err
	}
	return s.create(ctx, scope, key, input, s.dependencies.Sources.Select, func(ctx context.Context) error {
		current, err := s.authorizeTarget(ctx, preparation.PermissionManage)
		if err != nil {
			return err
		}
		if current != scope {
			return ErrForbidden
		}
		return nil
	}, guard)
}

func (s *TargetService) CreateForExecution(ctx context.Context, scope collection.Scope, key string, input TargetInput) (TargetReceipt, error) {
	return s.createForExecution(ctx, scope, key, input, nil)
}

func (s *TargetService) CreateForExecutionForAgent(ctx context.Context, scope collection.Scope, key string, input TargetInput, guard TargetAgentGuard) (TargetReceipt, error) {
	if guard == nil || input.ColorPartition != nil {
		return TargetReceipt{}, ErrForbidden
	}
	return s.createForExecution(ctx, scope, key, input, guard)
}

func (s *TargetService) createForExecution(ctx context.Context, scope collection.Scope, key string, input TargetInput, guard TargetAgentGuard) (TargetReceipt, error) {
	if input.LocalTrial != nil || s != nil && s.localTrial != nil {
		return TargetReceipt{}, ErrForbidden
	}
	if input.ColorPartition != nil || ctx == nil || s == nil || scope.Validate() != nil || s.dependencies.ExecutionSources == nil || s.dependencies.ExecutionAuthorization == nil {
		return TargetReceipt{}, ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	reauthorize := func(ctx context.Context) error {
		if err := s.dependencies.ExecutionAuthorization.AuthorizeExecution(ctx, scope, preparation.PermissionManage); err != nil {
			return ErrForbidden
		}
		return nil
	}
	if err := reauthorize(ctx); err != nil {
		return TargetReceipt{}, err
	}
	return s.create(ctx, scope, key, input, func(ctx context.Context, id string) (preparation.AuthorizedSource, error) {
		return s.dependencies.ExecutionSources.SelectForExecution(ctx, scope, id)
	}, reauthorize, guard)
}

func (s *TargetService) create(ctx context.Context, scope collection.Scope, key string, input TargetInput, selectSource func(context.Context, string) (preparation.AuthorizedSource, error), reauthorize func(context.Context) error, guard TargetAgentGuard) (TargetReceipt, error) {
	if input.LocalTrial != nil && s.localTrial == nil || s.localTrial != nil && (scope != s.localTrial.Scope || input.LocalTrial == nil || *input.LocalTrial != s.localTrial.Binding) {
		return TargetReceipt{}, ErrForbidden
	}
	if !ValidColorPartition(scope, input) {
		return TargetReceipt{}, ErrInvalid
	}
	if input.Shopify != nil && !validShopifyTargetInput(input) || input.Amazon != nil && !validAmazonInput(input) {
		return TargetReceipt{}, ErrInvalid
	}
	if input.SheinSalesMapping != nil && (input.SheinImport != nil || input.CompletionDraft != nil || input.ColorPartition != nil || input.Temu != nil || input.TikTok != nil || input.Walmart != nil || input.TemuRules != nil || input.TikTokRules != nil || input.WalmartRules != nil) {
		return TargetReceipt{}, ErrInvalid
	}
	if input.SheinImport != nil && (input.Temu != nil || input.TikTok != nil || input.Walmart != nil || input.TemuRules != nil || input.TikTokRules != nil || input.WalmartRules != nil || input.CompletionDraft != nil) {
		return TargetReceipt{}, ErrInvalid
	}
	// Named TEMU metadata is query-only until the admitted TEMU record/payload
	// variant is complete. Never save it through the qualified SHEIN builder.
	if input.TemuRules != nil || input.TikTokRules != nil || input.WalmartRules != nil {
		return TargetReceipt{}, ErrNotReady
	}
	if input.Walmart != nil && (input.Temu != nil || input.TikTok != nil || !reflect.DeepEqual(input.Draft, goods.OfficialDraftInput{})) {
		return TargetReceipt{}, ErrInvalid
	}
	if input.Temu != nil && input.TikTok != nil || (input.Temu != nil || input.TikTok != nil) && !reflect.DeepEqual(input.Draft, goods.OfficialDraftInput{}) {
		return TargetReceipt{}, ErrInvalid
	}
	if input.CompletionDraft != nil && (input.TikTok == nil && input.Walmart == nil || !collection.ValidID(input.CompletionDraft.RecordID) || input.CompletionDraft.Revision < 1) {
		return TargetReceipt{}, ErrInvalid
	}
	if !collection.ValidID(key) || !collection.ValidID(input.SourceID) || !collection.ValidID(input.StoreID) || input.ExpectedRevision < 0 || input.ExpectedRevision >= 1<<63-1 || input.EffectiveVersion == 0 || input.EffectiveVersion > 1<<63-1 || input.ApplyReceiptID != "" && !authidentity.IsBoundedIdentifier(input.ApplyReceiptID) {
		return TargetReceipt{}, ErrInvalid
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > MaxPayloadBytes {
		return TargetReceipt{}, ErrTooLarge
	}
	var copied TargetInput
	if json.Unmarshal(raw, &copied) != nil {
		return TargetReceipt{}, ErrInvalid
	}
	input = copied
	if input.SheinSalesMapping != nil {
		normalizeSalesSelection(&input.SheinSalesMapping.Selection)
	}
	inputHash := collection.Digest(input)
	prior, err := s.dependencies.Records.FindTargetCommand(ctx, scope, key, inputHash)
	if err == nil {
		return prior, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return TargetReceipt{}, err
	}
	if input.ColorPartition != nil {
		repo, e := s.colorRepo()
		if e != nil {
			return TargetReceipt{}, e
		}
		initial, e := repo.ReadColorSplitCreation(ctx, scope, input.ColorPartition.FamilyID)
		if e != nil {
			return TargetReceipt{}, e
		}
		base, e := s.dependencies.Records.ReadTargetRecord(ctx, scope, input.ColorPartition.BaseRecordID)
		if e != nil {
			return TargetReceipt{}, e
		}
		if e := ValidateColorEdit(initial, input, base); e != nil {
			return TargetReceipt{}, e
		}
	}
	selected, err := selectSource(ctx, input.SourceID)
	if err != nil {
		return TargetReceipt{}, err
	}
	selectedScope, source, _, err := selected.Read(ctx)
	if err != nil || selectedScope != scope {
		return TargetReceipt{}, ErrForbidden
	}
	var completionVersion func(context.Context) error
	if s.localTrial != nil {
		completionVersion = func(ctx context.Context) error { return s.validateLocalCandidate(ctx, scope, source) }
		if err = completionVersion(ctx); err != nil {
			return TargetReceipt{}, err
		}
	}
	if input.CompletionDraft != nil {
		if s.dependencies.CompletionVersions == nil {
			return TargetReceipt{}, ErrUnavailable
		}
		completionVersion = func(ctx context.Context) error {
			saved, e := s.dependencies.CompletionVersions.ReadVersion(ctx, scope, input.CompletionDraft.RecordID)
			if e != nil {
				return e
			}
			return validateCompletionVersion(input, source, saved)
		}
		if err = completionVersion(ctx); err != nil {
			return TargetReceipt{}, err
		}
	}
	product, err := s.dependencies.Products.ReadEffectiveTargetProduct(ctx, selected, input.EffectiveVersion, input.ApplyReceiptID)
	if err != nil {
		return TargetReceipt{}, err
	}
	if product.Identity.TenantID != scope.OrganizationID || product.Identity.ProductKey != source.Source.ProductKey || product.Version != input.EffectiveVersion || product.PublicationID == "" {
		return TargetReceipt{}, ErrNotReady
	}
	if input.Shopify != nil && input.Shopify.InitialInventory != nil && source.Source.Kind != "own" {
		return TargetReceipt{}, ErrInvalid
	}
	if err = s.validateLocalInput(scope, input, source, product); err != nil {
		return TargetReceipt{}, err
	}
	platform := "shein"
	if input.Temu != nil {
		platform = "temu"
	}
	if input.TikTok != nil {
		platform = "tiktokshop"
	}
	if input.Walmart != nil {
		platform = "walmart"
	}
	if input.Amazon != nil || input.Shopify != nil {
		// Both platforms consume the existing approved product images.
		platform = "product"
	}
	inventoryScope := asset.InventoryScope{TenantID: scope.OrganizationID, ProductKey: source.Source.ProductKey, TargetPlatform: platform, SourceSnapshotVersion: product.Version}
	inventory, err := s.dependencies.Assets.GetApprovedInventory(ctx, inventoryScope)
	if errors.Is(err, asset.ErrApprovedAssetsNotReady) {
		inventory = asset.ApprovedAssetInventory{Scope: inventoryScope, Assets: []asset.ApprovedAsset{}}
	} else if err != nil {
		return TargetReceipt{}, ErrUnavailable
	}
	if inventory.Scope != inventoryScope {
		return TargetReceipt{}, ErrNotReady
	}
	prepared, err := s.preparePlatform(ctx, scope, input, inventory, product)
	if err != nil {
		return TargetReceipt{}, err
	}
	if input.SheinImport != nil {
		completionVersion = func(ctx context.Context) error { return s.validateSheinImport(ctx, scope, input, source, prepared) }
		if err = completionVersion(ctx); err != nil {
			return TargetReceipt{}, err
		}
	}
	if input.SheinSalesMapping != nil {
		completionVersion = func(ctx context.Context) error {
			return s.validateSheinSalesMapping(ctx, scope, input, source, prepared, product, inventory)
		}
		if err = completionVersion(ctx); err != nil {
			return TargetReceipt{}, err
		}
	}
	value := TargetRecord{ID: collection.StableID(scope.OrganizationID, scope.ActorID, "supply-record", key), TargetID: RecordIdentity(scope, input), Revision: input.ExpectedRevision + 1, Source: source, EffectiveVersion: product.Version, ApplyReceiptID: input.ApplyReceiptID, ProductHash: collection.Digest(product.Snapshot), InventoryHash: collection.Digest(inventory), RulesHash: prepared.rulesHash, Merchant: prepared.merchant, Input: input, Result: prepared.shein, CreatedAt: time.Now().UTC()}
	if input.Shopify != nil && collection.IsPODShopifyDraftProductKey(source.Source.ProductKey) {
		if s.dependencies.PODPrivateImage == nil || input.LocalTrial != nil {
			return TargetReceipt{}, ErrNotReady
		}
		readPrivate := func(ctx context.Context) (PODPrivateMainImage, error) {
			return s.dependencies.PODPrivateImage(ctx, scope, source, product)
		}
		private, e := readPrivate(ctx)
		if e != nil {
			return TargetReceipt{}, e
		}
		value.Shopify = prepared.shopify
		value.PODPrivateMainImage = &private
		if !private.ValidFor(value) || private.ApprovedCurrency != "USD" || private.ApprovedCurrency != input.Shopify.Currency || len(input.Shopify.Prices) != 1 || private.ApprovedPrice == "" || private.ApprovedPrice != input.Shopify.Prices[0] {
			return TargetReceipt{}, ErrNotReady
		}
		previousCheck := completionVersion
		completionVersion = func(ctx context.Context) error {
			if previousCheck != nil {
				if e := previousCheck(ctx); e != nil {
					return e
				}
			}
			current, e := readPrivate(ctx)
			if e != nil || current != private {
				return ErrConflict
			}
			return nil
		}
	}
	value.ImageObservations = prepared.images
	value.LocalTrial = input.LocalTrial
	value.Shopify = prepared.shopify
	value.ProofObservations = prepared.proofs
	value.Temu, value.TemuRuleSnapshot = prepared.temu, prepared.temuRules
	value.TemuImageObservations = prepared.temuImages
	value.TikTok, value.TikTokRuleSnapshot, value.TikTokImageObservations = prepared.tiktok, prepared.tiktokRules, prepared.tiktokImages
	value.Walmart, value.WalmartRuleSnapshot, value.WalmartImageObservations = prepared.walmart, prepared.walmartRules, prepared.walmartImages
	value.Amazon = prepared.amazon
	// Merchant reads can outlast the five-second source proof. Obtain fresh
	// current source authority before committing the same immutable reference.
	selected, err = selectSource(ctx, input.SourceID)
	if err != nil {
		return TargetReceipt{}, err
	}
	freshScope, freshSource, _, err := selected.Read(ctx)
	if err != nil || freshScope != scope || freshSource != source {
		return TargetReceipt{}, ErrConflict
	}
	if err = reauthorize(ctx); err != nil {
		return TargetReceipt{}, err
	}
	return s.dependencies.Records.SaveTarget(ctx, TargetPrepared{scope: scope, key: key, inputHash: inputHash, source: selected, record: value, agentGuard: guard, rules: prepared.sheinRules, inventory: inventory, completionVersion: completionVersion})
}
func (s *TargetService) authorizeTarget(ctx context.Context, purpose string) (collection.Scope, error) {
	scope, err := s.dependencies.Authorizer.Authorize(ctx, purpose)
	if err != nil {
		return collection.Scope{}, err
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || scope.Validate() != nil || identity.TenantID != scope.OrganizationID || identity.EffectiveOrganizationID != scope.OrganizationID || identity.UserID != scope.ActorID || identity.EffectiveMemberID != scope.MemberID || ctx.Err() != nil || !time.Now().Before(identity.TokenExpiresAt) {
		return collection.Scope{}, ErrForbidden
	}
	return scope, nil
}

func (s *TargetService) ReadHead(ctx context.Context, targetID string) (TargetRecord, error) {
	if ctx == nil || s == nil || !collection.ValidID(targetID) {
		return TargetRecord{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	scope, err := s.authorizeTarget(ctx, preparation.PermissionRead)
	if err != nil {
		return TargetRecord{}, err
	}
	return s.dependencies.Records.ReadTargetHead(ctx, scope, targetID)
}
func (s *TargetService) ReadCommand(ctx context.Context, key string) (TargetReceipt, error) {
	if ctx == nil || s == nil || !collection.ValidID(key) {
		return TargetReceipt{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	scope, err := s.authorizeTarget(ctx, preparation.PermissionRead)
	if err != nil {
		return TargetReceipt{}, err
	}
	return s.dependencies.Records.ReadTargetCommand(ctx, scope, key)
}

// OriginalTargetProduct is the explicit unoptimized branch. Non-original
// versions require the Review owner, not an arbitrary Catalog version read.
type OriginalTargetProduct struct{}

func (OriginalTargetProduct) ReadEffectiveTargetProduct(ctx context.Context, selected preparation.AuthorizedSource, version uint64, applyID string) (catalog.PublishedSnapshot, error) {
	_, _, snapshot, err := selected.Read(ctx)
	if err != nil || version != snapshot.Version || applyID != "" {
		return catalog.PublishedSnapshot{}, ErrNotReady
	}
	return snapshot, nil
}

var _ ApprovedAssetReader = (asset.Repository)(nil)
