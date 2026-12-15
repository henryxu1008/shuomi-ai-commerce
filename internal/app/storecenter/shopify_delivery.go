package storecenterapp

import (
	"context"
	"time"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

func (w ShopifyChannelWindow) deliverySourceScope(binding MerchantBinding) wire.DeliverySourceScope {
	if w.DeliverySource == (wire.DeliverySourceRegistration{}) {
		return wire.DeliverySourceScope{}
	}
	// Identity content survives renewal of the exclusive window, but changing
	// the registered source, installation or merchant invalidates old consent.
	digest := collection.Digest([]any{1, w.Subject, binding, w.ShopID, w.InstallationID, w.Domain, w.DeliverySource})
	return wire.DeliverySourceScope{Registration: w.DeliverySource, BindingDigest: digest}
}

// Both purposes require the exact channel window, service term and an explicit
// delivery pairing on this generation, independently of Shopify's live scopes.
func (a ShopifyChannelAccess) deliveryMaterial(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow, repair bool) (storecenter.ShopifyBinding, error) {
	value, current, e := a.material(ctx, subject, expected)
	if e != nil || window.DeliveryVersion != 1 || current != window {
		return storecenter.ShopifyBinding{}, ErrProductAccessChanged
	}
	subject.Purpose = storecenter.ProductPurposeShopifyDelivery
	if repair {
		subject.Purpose = storecenter.ProductPurposeShopifyRepair
	}
	binding, exact, e := a.Access.shopifyMaterial(ctx, subject, expected.StoreID, true)
	if e != nil || binding != value || exact != expected {
		return storecenter.ShopifyBinding{}, ErrProductAccessChanged
	}
	return value, nil
}
func (a ShopifyChannelAccess) Delivery(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow, product string, draft shopify.Draft, to shopify.DeliveryDestination) ([]shopify.DeliveryMarket, shopify.DeliveryCheck, error) {
	var empty shopify.DeliveryCheck
	value, err := a.deliveryMaterial(ctx, subject, expected, window, false)
	if err != nil || draft.InitialInventory == nil || len(draft.InventoryIDs) == 0 {
		return nil, empty, ErrProductAccessChanged
	}
	app := a.Access.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return nil, empty, ErrProductAccessChanged
	}
	identity := shopifyWireIdentity(value.ShopifyInstallation)
	var markets []wire.DeliveryMarket
	var facts wire.DeliveryFacts
	if to == (shopify.DeliveryDestination{}) {
		markets, err = app.Admin.DeliveryMarkets(ctx, identity, token.Value)
	} else {
		facts, err = app.Admin.DeliveryFacts(ctx, identity, token.Value, product, shopifyDraftWire(draft), to.MarketID,
			window.deliverySourceScope(expected), func(markets []wire.DeliveryMarket) string {
				return shopifyDeliveryRuleMarket(markets, to)
			})
		markets = facts.Markets
	}
	if err != nil {
		return nil, empty, err
	}
	if _, e := a.deliveryMaterial(ctx, subject, expected, window, false); e != nil {
		return nil, empty, e
	}
	options := shopifyDeliveryMarkets(markets)
	if to == (shopify.DeliveryDestination{}) {
		return options, empty, nil
	}
	return options, shopify.CheckDelivery(draft, shopifyDeliveryFacts(facts, options), to), nil
}

func shopifyDeliveryRuleMarket(markets []wire.DeliveryMarket, to shopify.DeliveryDestination) string {
	market, reason := shopify.ResolveDeliveryMarket(shopifyDeliveryMarkets(markets), to)
	if reason != "" {
		return ""
	}
	return market
}

func shopifyDeliveryMarkets(markets []wire.DeliveryMarket) []shopify.DeliveryMarket {
	if markets == nil {
		return nil
	}
	out := make([]shopify.DeliveryMarket, len(markets))
	for i, market := range markets {
		out[i] = shopify.DeliveryMarket{
			ID: market.ID, Name: market.Name, Countries: market.Countries, Parents: market.Parents,
			Shipping: market.Shipping, Unsupported: market.Unsupported,
		}
	}
	return out
}

func shopifyDeliveryFacts(f wire.DeliveryFacts, markets []shopify.DeliveryMarket) shopify.DeliveryFacts {
	out := shopify.DeliveryFacts{
		Version: f.Version, ProductID: f.ProductID, LocationID: f.LocationID, RuleMarketID: f.RuleMarketID,
		LocationReady: f.LocationReady, MarketDriven: f.MarketDriven, Markets: markets,
		Profiles: shopifyDeliveryProfiles(f.Profiles), MerchantProfiles: shopifyDeliveryProfiles(f.MerchantProfiles),
		Collections: make(map[string]shopify.DeliveryCollection, len(f.Collections)),
	}
	for _, s := range f.Stock {
		out.Stock = append(out.Stock, shopify.DeliveryStock{
			Identity: shopify.InventoryIdentity(s.Identity), SKU: s.SKU, Available: s.Available, Matches: s.Matches, Physical: s.Physical,
		})
	}
	if f.Groups != nil {
		out.Groups = make([]shopify.DeliveryGroup, len(f.Groups))
	}
	for i, g := range f.Groups {
		group := shopify.DeliveryGroup{
			ID: g.ID, OptionID: g.OptionID, Option: g.Option, Origins: g.Origins, Collections: g.Collections, FreeOver: g.FreeOver,
		}
		for _, rate := range g.Rates {
			group.Rates = append(group.Rates, shopify.DeliveryRate(rate))
		}
		out.Groups[i] = group
	}
	for id, c := range f.Collections {
		out.Collections[id] = shopify.DeliveryCollection{
			ID: c.ID, Title: c.Title, SourceID: c.SourceID, Revision: c.Revision, Member: c.Member, CanAdd: c.CanAdd,
			Variants: c.Variants, SourceEvidence: shopify.DeliverySourceEvidence(c.SourceEvidence),
			ExpectedMembersDigest: c.ExpectedMembersDigest, ObservedExclusion: c.ObservedExclusion, AddRestriction: c.AddRestriction,
		}
	}
	return out
}

func shopifyDeliveryProfiles(profiles []wire.DeliveryProfile) []shopify.DeliveryProfile {
	if profiles == nil {
		return nil
	}
	out := make([]shopify.DeliveryProfile, len(profiles))
	for i, profile := range profiles {
		out[i] = shopify.DeliveryProfile(profile)
	}
	return out
}

func (a ShopifyChannelAccess) verifyDelivery(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow, product string, draft shopify.Draft, proof shopify.DeliveryProof) error {
	var check shopify.DeliveryCheck
	if window.DeliveryVersion == 1 {
		if !proof.Valid() {
			return ErrProductAccessChanged
		}
		_, verified, err := a.Delivery(ctx, subject, expected, window, product, draft, proof.Destination())
		if err != nil {
			return wire.ErrDeliveryIncomplete
		}
		check = verified
	}
	if !proof.Allows(window.DeliveryVersion, check) {
		return ErrProductAccessChanged
	}
	return nil
}

type DeliveryWriter interface {
	StartDeadline() time.Time
	Add(context.Context) (wire.DeliveryResponse, error)
}
type checkedDeliveryWriter struct {
	writer *wire.DeliveryAddition
	check  func(context.Context) error
}

func (w checkedDeliveryWriter) StartDeadline() time.Time { return w.writer.StartDeadline() }
func (w checkedDeliveryWriter) Add(ctx context.Context) (wire.DeliveryResponse, error) {
	if err := w.check(ctx); err != nil {
		return wire.DeliveryResponse{}, err
	}
	return w.writer.Add(ctx, w.check)
}
func (a ShopifyChannelAccess) CanRepairDelivery(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow) bool {
	_, err := a.deliveryMaterial(ctx, subject, expected, window, true)
	return err == nil
}
func (a ShopifyChannelAccess) VerifyDeliveryAddition(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow, product string, draft shopify.Draft, images []string, proof shopify.DeliveryProof) (DeliveryWriter, error) {
	value, err := a.deliveryMaterial(ctx, subject, expected, window, true)
	if err != nil {
		return nil, err
	}
	current, seen, err := a.Preview(ctx, subject, expected, product, draft, images)
	if err != nil || current != window || seen.Active || seen.Published || seen.ProductID != product {
		return nil, ErrProductAccessChanged
	}
	_, check, err := a.Delivery(ctx, subject, expected, window, product, draft, proof.Destination())
	if err != nil || check.Repair == nil || check.Proof() != proof || !proof.Valid() {
		return nil, ErrProductAccessChanged
	}
	app := a.Access.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil {
		return nil, ErrProductAccessChanged
	}
	repair := check.Repair
	target := wire.DeliveryRepairTarget{
		Revision: repair.Revision, CollectionID: repair.CollectionID, SourceID: repair.SourceID, Title: repair.Title,
		SourceEvidence: wire.DeliverySourceEvidence(repair.SourceEvidence), ExpectedMembersDigest: repair.ExpectedMembersDigest,
	}
	writer, err := app.Admin.PrepareDeliveryAddition(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value, product, target, window.deliverySourceScope(expected))
	if err != nil || writer == nil {
		return nil, ErrProductAccessChanged
	}
	recheck := func(ctx context.Context) error {
		exact, err := a.deliveryMaterial(ctx, subject, expected, window, true)
		if err != nil || exact != value {
			return ErrProductAccessChanged
		}
		return nil
	}
	if err := recheck(ctx); err != nil {
		return nil, err
	}
	return checkedDeliveryWriter{writer, recheck}, nil
}
func (a ShopifyChannelAccess) DeliveryMember(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding, window ShopifyChannelWindow, product, id, source, job string, evidence shopify.DeliverySourceEvidence) bool {
	value, err := a.deliveryMaterial(ctx, subject, expected, window, false)
	if err != nil {
		return false
	}
	app := a.Access.applications.shopify
	token, err := app.Issuer.Issue(ctx, value.Domain)
	if err != nil || !app.Admin.VerifyDeliveryMember(ctx, shopifyWireIdentity(value.ShopifyInstallation), token.Value, product, id, source, job, wire.DeliverySourceEvidence(evidence), window.deliverySourceScope(expected)) {
		return false
	}
	exact, err := a.deliveryMaterial(ctx, subject, expected, window, false)
	return err == nil && exact == value
}
