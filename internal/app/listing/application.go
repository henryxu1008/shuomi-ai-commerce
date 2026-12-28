package listingapp

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	temugoods "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/goods"
	tiktok "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/tiktokshop"
	walmart "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"reflect"
	"time"
)

type Application struct {
	WalmartRuleCapture interface {
		RuleCaptureEnabled() bool
		RuleCatalog(context.Context, string, string) (WalmartCopyRuleCatalog, error)
		CaptureRule(context.Context, string, string, string, copydraft.RuleCaptureInput) (copydraft.RuleCaptureState, error)
		RuleCaptureCommand(context.Context, string, string, string) (copydraft.RuleCaptureState, error)
	}
	WalmartCopyReview interface {
		Options(context.Context, string, string) (WalmartReviewOptions, error)
		Requirements(context.Context, string, string, string) (WalmartReviewRequirements, error)
		Prepare(context.Context, string, string, copydraft.ReviewInput) (WalmartReviewPreview, error)
		Confirm(context.Context, string, string, string, copydraft.ReviewConfirm) (TargetCopyDraftView, error)
	}
	WalmartDrafts interface {
		Read(context.Context, string, string, string) (TargetCopyDraftView, error)
		Save(context.Context, string, string, string, copydraft.SaveInput) (TargetCopyDraftView, error)
	}
	ShopifyReuse interface {
		History(context.Context, string, string) (ShopifyDraftHistory, error)
		Preview(context.Context, string, string) (WalmartTextPreview, error)
	}
	MatchesUploadedOriginal func(context.Context, string, string) bool
	ReadShopifyDraftContent func(context.Context, collection.Scope, catalog.PublishedSnapshot) (*AdoptedSourceContent, error)
	ShopifyChannel          *ShopifyChannelPublicationService
	Amazon                  *AmazonListingService
	CockpitSubmissionStores func(context.Context, collection.Scope, []string) ([]CockpitSubmissionStore, error)
	TemuCreateSource        TemuCreateMetricsSource
	TemuCreateMerchant      func(context.Context, collection.Scope, string) (storecenter.ProductMerchantBinding, error)
	SheinPublishSource      SheinPublishMetricsSource
	SheinPublishMerchant    func(context.Context, collection.Scope, string) (storecenter.ProductMerchantBinding, error)
	TikTokPublishSource     TikTokPublishMetricsSource
	TikTokPublishMerchant   func(context.Context, collection.Scope, string) (submission.TikTokGlobalPublishReadScope, error)
	WalmartFeedSource       WalmartFeedMetricsSource
	WalmartFeedMerchant     func(context.Context, collection.Scope, string) (storecenter.ProductMerchantBinding, error)
	CockpitStoreAccess      func(context.Context, collection.Scope, []string) error
	UploadPlans             *preparation.UploadPlanService
	SourceMaterialsOnly     bool
	SheinPublication        *SheinPublicationService
	ShopifyStatus           *ShopifyStatusService
	ShopifyMedia            *ShopifyMediaPreviewService
	ShopifyMediaConfirm     *ShopifyMediaConfirmation
	WalmartCatalog          WalmartRuleReader
	Preparations            *preparation.Service
	Sources                 *preparation.SourceSelector
	Operations              *preparation.OperationService
	Execution               OperationApplication
	Targets                 *record.TargetService
	Records                 record.TargetRepository
	ValidateTargetInput     func(collection.Scope, record.TargetInput) error
	LocalDraftBootstrap     func(context.Context, string, string) (record.TargetInput, error)
	LocalDraftContext       func(context.Context, string, record.CompletionDraftSelection) (LocalDraftContext, error)
	Products                record.EffectiveTargetProductReader
	Rules                   record.TargetRuleReader
	TemuRules               TemuTargetRuleReader
	TikTokRules             record.TargetTikTokRuleReader
	TikTokCatalog           TikTokRuleReader
	TikTokStatusStores      TikTokRuleStore
	WalmartRules            record.TargetWalmartRuleReader
	WalmartStatusStores     WalmartRuleStore
	WalmartResults          submission.WalmartResultRepository
	Assets                  record.ApprovedAssetReader
	Approvals               *asset.SourceApprovalService
	Authorization           preparation.Authorizer
	PublicationReceipts     submission.OfficialReceiptRepository
	PublicationStores       RuleStore
	TargetMerchants         StageMerchantReader
	AuthorizeOptimization   func(context.Context, preparation.OperationInput) error
	OptimizationOptions     func(context.Context, collection.Query) (OptimizationOptions, error)
	StageProjection         ReviewProjection
	Uploader                *UploadService
	// Trial admission narrows reads to explicitly prepared test records.
	ValidateDraftRead func(context.Context, collection.Scope, record.TargetRecord) error
}
type SourceImageView struct {
	Uploaded bool   `json:"uploaded,omitempty"`
	ID       string `json:"id"`
	URL      string `json:"url"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
}
type SourceDetail struct {
	ContentChanged bool                    `json:"contentChanged,omitempty"`
	Adopted        *AdoptedSourceContent   `json:"adopted,omitempty"`
	Source         preparation.SourceItem  `json:"source"`
	Product        catalog.ProductSnapshot `json:"product"`
	Images         []SourceImageView       `json:"images"`
}

func (a *Application) Source(ctx context.Context, id string) (SourceDetail, error) {
	selected, err := a.Sources.Select(ctx, id)
	if err != nil {
		return SourceDetail{}, err
	}
	scope, source, product, err := selected.Read(ctx)
	if err != nil {
		return SourceDetail{}, err
	}
	images := []SourceImageView{}
	for _, image := range SourceImages(product) {
		view := SourceImageView{ID: image.ID, URL: image.URL, Width: image.Width, Height: image.Height}
		if source.Source.Kind == "own" && a.MatchesUploadedOriginal != nil {
			view.Uploaded = a.MatchesUploadedOriginal(ctx, scope.ActorID, image.URL)
		}
		images = append(images, view)
	}
	detail := SourceDetail{Source: source, Product: product.Snapshot, Images: images}
	if a.ReadShopifyDraftContent != nil && source.Source.Kind == "own" {
		detail.Adopted, err = a.ReadShopifyDraftContent(ctx, scope, product)
		if errors.Is(err, record.ErrNotReady) {
			detail.ContentChanged = true
			return detail, nil
		}
		if err != nil {
			return SourceDetail{}, err
		}
	}
	return detail, nil
}

type ShopifyStoreDetails struct {
	Locations     *[]InventoryLocationChoice `json:"locations,omitempty"`
	Stock         []InitialStock             `json:"stock,omitempty"`
	Currency      string                     `json:"currency"`
	PriorRevision int64                      `json:"priorRevision,omitempty"`
	ProductCheck  shopify.DraftProductCheck  `json:"productCheck"`
}

type TargetRules struct {
	Shopify        *ShopifyStoreDetails               `json:"shopify,omitempty"`
	InitialInput   *record.TargetInput                `json:"initialInput,omitempty"`
	WalmartCatalog *walmart.RuleCatalog               `json:"walmartCatalog,omitempty"`
	Merchant       storecenter.ProductMerchantBinding `json:"merchant"`
	Rules          goods.OfficialRuleSnapshot         `json:"rules,omitzero"`
	Temu           *temugoods.RuleSnapshot            `json:"temu,omitempty"`
	TikTok         *tiktok.RuleSnapshot               `json:"tiktok,omitempty"`
	TikTokCatalog  *TikTokCatalog                     `json:"tiktokCatalog,omitempty"`
	Walmart        *walmart.RuleSnapshot              `json:"walmart,omitempty"`
}

func (a *Application) QueryRules(ctx context.Context, in record.TargetInput) (TargetRules, error) {
	return a.queryRules(ctx, in, nil)
}
func (a *Application) CheckShopifyTarget(ctx context.Context, in record.TargetInput) (TargetRules, error) {
	if in.Shopify == nil || in.Shopify.InventoryLocations {
		return TargetRules{}, record.ErrInvalid
	}
	initial := in.Shopify.InitialInventory
	in.Shopify = &shopify.Input{}
	return a.queryRules(ctx, in, initial)
}
func (a *Application) queryRules(ctx context.Context, in record.TargetInput, initial *shopify.InitialInventoryInput) (TargetRules, error) {
	if ctx == nil || a == nil || a.Authorization == nil || a.Sources == nil || a.Products == nil {
		return TargetRules{}, preparation.ErrUnavailable
	}
	if in.WalmartRules != nil && (in.Walmart != nil || in.Temu != nil || in.TikTok != nil || in.TemuRules != nil || in.TikTokRules != nil || !reflect.DeepEqual(in.Draft, goods.OfficialDraftInput{})) {
		return TargetRules{}, record.ErrInvalid
	}
	if in.Walmart != nil && (in.Temu != nil || in.TikTok != nil || in.TemuRules != nil || in.TikTokRules != nil || !reflect.DeepEqual(in.Draft, goods.OfficialDraftInput{})) {
		return TargetRules{}, record.ErrInvalid
	}
	if in.Temu != nil || in.TikTok != nil || in.TemuRules != nil && in.TikTokRules != nil || (in.TemuRules != nil || in.TikTokRules != nil) && !reflect.DeepEqual(in.Draft, goods.OfficialDraftInput{}) {
		return TargetRules{}, record.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return TargetRules{}, err
	}
	if a.ValidateTargetInput != nil {
		if err = a.ValidateTargetInput(scope, in); err != nil {
			return TargetRules{}, err
		}
	}
	selected, err := a.Sources.Select(ctx, in.SourceID)
	if err != nil {
		return TargetRules{}, err
	}
	owner, source, _, err := selected.Read(ctx)
	if err != nil || owner != scope {
		return TargetRules{}, preparation.ErrForbidden
	}
	product, err := a.Products.ReadEffectiveTargetProduct(ctx, selected, in.EffectiveVersion, in.ApplyReceiptID)
	if err != nil {
		return TargetRules{}, err
	}
	result, err := a.readPlatformRules(ctx, scope, source, product, in, initial)
	if err != nil {
		return TargetRules{}, err
	}
	// A store binding does not authorize the retained product. Renew the source
	// after the last platform read (including any local prefill).
	fresh, err := a.Sources.Select(ctx, in.SourceID)
	if err != nil {
		return TargetRules{}, err
	}
	currentScope, currentSource, _, err := fresh.Read(ctx)
	if err != nil || currentScope != scope || currentSource != source {
		return TargetRules{}, preparation.ErrForbidden
	}
	current, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil || current != scope || ctx.Err() != nil {
		return TargetRules{}, preparation.ErrForbidden
	}
	return result, nil
}

func (a *Application) readPlatformRules(ctx context.Context, scope collection.Scope, source preparation.SourceItem, product catalog.PublishedSnapshot, in record.TargetInput, initial *shopify.InitialInventoryInput) (TargetRules, error) {
	if in.Shopify != nil {
		if !record.IsShopifyRulesQuery(in) || a.TargetMerchants == nil {
			return TargetRules{}, record.ErrInvalid
		}
		binding, err := a.TargetMerchants.ReadTargetMerchant(ctx, scope, in.StoreID)
		if err != nil || !binding.ValidShopifyApplication() || !validTargetMerchant(scope, in.StoreID, binding) {
			return TargetRules{}, record.ErrForbidden
		}
		details := &ShopifyStoreDetails{
			Currency: binding.Shopify.Currency, ProductCheck: shopify.InspectDraftProduct(product.Snapshot),
		}
		if initial != nil {
			reader, ok := a.TargetMerchants.(record.ShopifyInventoryStore)
			if !ok || source.Source.Kind != "own" || initial.LocationID == "" || product.Identity.TenantID != scope.OrganizationID || product.Identity.ProductKey != source.Source.ProductKey || product.Version != in.EffectiveVersion {
				return TargetRules{}, record.ErrInvalid
			}
			location, e := reader.ShopifyLocation(ctx, scope, binding, initial.LocationID, storecenter.ProductPurposeListingTarget)
			if e != nil {
				return TargetRules{}, e
			}
			if _, e := shopify.FreezeInitialInventory(*initial, location, product.Snapshot); e != nil {
				return TargetRules{}, record.ErrInvalid
			}
		}
		if in.Shopify.InventoryLocations {
			reader, ok := a.TargetMerchants.(inventoryOptionsReader)
			if !ok || source.Source.Kind != "own" || product.Identity.TenantID != scope.OrganizationID || product.Identity.ProductKey != source.Source.ProductKey || product.Version != in.EffectiveVersion {
				return TargetRules{}, record.ErrForbidden
			}
			details.Stock, err = initialStockRows(product.Snapshot)
			if err != nil {
				return TargetRules{}, err
			}
			options, e := reader.ShopifyLocationOptions(ctx, scope, binding)
			if e != nil {
				return TargetRules{}, e
			}
			details.Locations = &options
		}
		if revisions, ok := a.Records.(interface {
			ReadFrozenShopifyRevision(context.Context, collection.Scope, string) (int64, error)
		}); ok {
			details.PriorRevision, err = revisions.ReadFrozenShopifyRevision(ctx, scope, record.TargetIdentity(scope, in.SourceID, in.StoreID))
			if err != nil {
				return TargetRules{}, err
			}
		}
		return TargetRules{Merchant: binding, Shopify: details}, nil
	}
	if in.WalmartRules != nil {
		selection := *in.WalmartRules
		if selection.ProductType == "" && selection.Version == "" {
			b, c, e := a.WalmartCatalog.ReadCatalog(ctx, scope, in.StoreID, selection.FeedType)
			if e != nil {
				return TargetRules{}, e
			}
			return TargetRules{Merchant: b, WalmartCatalog: &c}, nil
		}
		if a.WalmartRules == nil {
			return TargetRules{}, record.ErrUnavailable
		}
		b, r, e := a.WalmartRules.ReadWalmartTargetRules(ctx, scope, in.StoreID, selection)
		if e != nil {
			return TargetRules{}, e
		}
		return TargetRules{Merchant: b, Walmart: &r}, nil
	}
	if in.Walmart != nil {
		if a.WalmartRules == nil {
			return TargetRules{}, record.ErrUnavailable
		}
		b, r, e := a.WalmartRules.ReadWalmartTargetRules(ctx, scope, in.StoreID, in.Walmart.Selection)
		if e != nil {
			return TargetRules{}, e
		}
		return TargetRules{Merchant: b, Walmart: &r}, nil
	}
	if in.TikTokRules != nil {
		if a.TikTokRules == nil {
			return TargetRules{}, record.ErrUnavailable
		}
		var result TargetRules
		if in.TikTokRules.CategoryID == "" {
			merchant, catalog, e := a.TikTokCatalog.ReadCatalog(ctx, scope, in.StoreID, in.TikTokRules.Method)
			if e != nil {
				return TargetRules{}, e
			}
			result = TargetRules{Merchant: merchant, TikTokCatalog: &catalog}
		} else {
			merchant, rules, e := a.TikTokRules.ReadTikTokTargetRules(ctx, scope, in.StoreID, *in.TikTokRules)
			if e != nil {
				return TargetRules{}, e
			}
			result = TargetRules{Merchant: merchant, TikTok: &rules}
		}
		return result, nil
	}
	if in.TemuRules != nil {
		if a.TemuRules == nil {
			return TargetRules{}, record.ErrUnavailable
		}
		merchant, rules, err := a.TemuRules.ReadTemuTargetRules(ctx, scope, in.StoreID, *in.TemuRules)
		if err != nil {
			return TargetRules{}, err
		}
		return TargetRules{Merchant: merchant, Temu: &rules}, nil
	}
	if a.Rules == nil {
		return TargetRules{}, record.ErrUnavailable
	}
	merchant, rules, err := a.Rules.ReadTargetRules(ctx, scope, in.StoreID, in.Draft)
	result := TargetRules{Merchant: merchant, Rules: rules}
	if err == nil && a.LocalDraftBootstrap != nil && in.ExpectedRevision == 0 {
		initial, e := a.LocalDraftBootstrap(ctx, in.SourceID, in.StoreID)
		if e != nil {
			return TargetRules{}, e
		}
		result.InitialInput = &initial
	}
	return result, err
}

// A missing prerequisite is not a negative lookup of the original command.
func commandAccessError(err error) error {
	if errors.Is(err, preparation.ErrNotFound) || errors.Is(err, collection.ErrNotFound) || errors.Is(err, record.ErrNotFound) || errors.Is(err, submission.ErrExecutionNotFound) {
		return record.ErrForbidden
	}
	return err
}

func (a *Application) ReadTargetCommand(ctx context.Context, key string) (record.TargetReceipt, error) {
	if a == nil || a.Records == nil || a.Authorization == nil || a.Sources == nil || !collection.ValidID(key) {
		return record.TargetReceipt{}, record.ErrInvalid
	}
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return record.TargetReceipt{}, commandAccessError(err)
	}
	value, err := a.Records.ReadTargetCommand(ctx, scope, key)
	if err != nil {
		return value, err
	}
	selected, err := a.Sources.Select(ctx, value.Record.Source.ID)
	if err != nil {
		return record.TargetReceipt{}, commandAccessError(err)
	}
	owner, source, _, err := selected.Read(ctx)
	if err != nil || owner != scope || source != value.Record.Source {
		return record.TargetReceipt{}, record.ErrForbidden
	}
	if a.ValidateDraftRead != nil {
		if err = a.ValidateDraftRead(ctx, scope, value.Record); err != nil {
			return record.TargetReceipt{}, commandAccessError(err)
		}
	}
	return value, nil
}
func (a *Application) ReadTarget(ctx context.Context, sourceID, storeID string) (record.TargetRecord, error) {
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return record.TargetRecord{}, err
	}
	selected, err := a.Sources.Select(ctx, sourceID)
	if err != nil {
		return record.TargetRecord{}, err
	}
	owner, _, _, err := selected.Read(ctx)
	if err != nil || owner != scope {
		return record.TargetRecord{}, preparation.ErrForbidden
	}
	if !collection.ValidID(storeID) {
		return record.TargetRecord{}, record.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, record.Timeout)
	defer cancel()
	current, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return record.TargetRecord{}, err
	}
	if current != scope {
		return record.TargetRecord{}, preparation.ErrForbidden
	}
	value, err := a.Records.ReadTargetHead(ctx, scope, record.TargetIdentity(scope, sourceID, storeID))
	if err == nil && a.ValidateDraftRead != nil {
		err = a.ValidateDraftRead(ctx, scope, value)
	}
	return value, err
}
func (a *Application) ReadRecord(ctx context.Context, id string) (record.TargetRecord, error) {
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return record.TargetRecord{}, err
	}
	if !collection.ValidID(id) {
		return record.TargetRecord{}, record.ErrInvalid
	}
	value, err := a.Records.ReadTargetRecord(ctx, scope, id)
	if err != nil {
		return record.TargetRecord{}, err
	}
	if _, err = a.Sources.Select(ctx, value.Source.ID); err != nil {
		return record.TargetRecord{}, err
	}
	if a.ValidateDraftRead != nil {
		if err = a.ValidateDraftRead(ctx, scope, value); err != nil {
			return record.TargetRecord{}, err
		}
	}
	return value, nil
}
func (a *Application) Inventory(ctx context.Context, input asset.SourceSelectionRequest) (asset.ApprovedAssetInventory, error) {
	if a == nil || a.Assets == nil {
		return asset.ApprovedAssetInventory{}, preparation.ErrUnavailable
	}
	reader := SourceImageReader{Sources: a.Sources, Products: a.Products, Authorization: a.Authorization, OriginalOnly: a.SourceMaterialsOnly}
	selection, err := reader.ReadSourceSelection(ctx, input)
	if err != nil {
		return asset.ApprovedAssetInventory{}, err
	}
	scope := asset.InventoryScope{TenantID: selection.TenantID, ProductKey: selection.ProductKey, TargetPlatform: selection.TargetPlatform, SourceSnapshotVersion: selection.EffectiveCatalogVersion}
	inventory, err := a.Assets.GetApprovedInventory(ctx, scope)
	if errors.Is(err, asset.ErrApprovedAssetsNotReady) {
		return asset.ApprovedAssetInventory{Scope: scope, Assets: []asset.ApprovedAsset{}}, nil
	}
	return inventory, err
}
func (a *Application) OperationByKey(ctx context.Context, key string) (preparation.Operation, error) {
	scope, err := a.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil {
		return preparation.Operation{}, err
	}
	if !collection.ValidID(key) {
		return preparation.Operation{}, preparation.ErrInvalid
	}
	return a.Operations.Read(ctx, preparation.OperationCommandID(scope, key))
}

// LocalDraftContext is a read capability description, never an official binding.
type LocalDraftContext struct {
	SourceID        string                          `json:"sourceId"`
	CompletionDraft record.CompletionDraftSelection `json:"completionDraft"`
	StoreID         string                          `json:"storeId"`
	WritesEnabled   bool                            `json:"writesEnabled"`
}
