package listingapp

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	model "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/model"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

type rulesFixture struct {
	mu      sync.Mutex
	binding storecenter.ProductMerchantBinding
	groups  []model.LinkedRuleGroup
	changed bool
}

func (s *rulesFixture) StageMerchantCurrent(ctx context.Context, scope collection.Scope, expected storecenter.ProductMerchantBinding) bool {
	got, err := s.ReadTargetMerchant(ctx, scope, expected.StoreID)
	return err == nil && expected == got
}
func (s *rulesFixture) ReadTargetMerchant(_ context.Context, scope collection.Scope, storeID string) (storecenter.ProductMerchantBinding, error) {
	if scope.OrganizationID != s.binding.OrganizationID || storeID != s.binding.StoreID {
		return storecenter.ProductMerchantBinding{}, record.ErrForbidden
	}
	return s.binding, nil
}

func (s *rulesFixture) RulesMerchant(_ context.Context, scope collection.Scope, storeID string, expected *storecenter.ProductMerchantBinding) (RulesMerchant, error) {
	if scope.OrganizationID != s.binding.OrganizationID || storeID != s.binding.StoreID || expected != nil && (*expected != s.binding || s.changed) {
		return nil, record.ErrForbidden
	}
	return s, nil
}
func (s *rulesFixture) Binding() storecenter.ProductMerchantBinding { return s.binding }
func (s *rulesFixture) Sites(context.Context) ([]model.MainSite, error) {
	return []model.MainSite{}, nil
}
func (s *rulesFixture) Warehouses(context.Context) ([]model.Warehouse, error) {
	return []model.Warehouse{}, nil
}
func (s *rulesFixture) Categories(context.Context) ([]model.Category, error) {
	leaf := true
	return []model.Category{{ID: 123, ProductTypeID: 456, Leaf: &leaf}}, nil
}
func (s *rulesFixture) Brands(context.Context) ([]model.Brand, error) { return []model.Brand{}, nil }
func (s *rulesFixture) FillStandards(context.Context, int64) (model.FillStandards, error) {
	return model.FillStandards{}, nil
}
func (s *rulesFixture) Attributes(context.Context, int64) (model.AttributeTemplate, error) {
	return model.AttributeTemplate{ProductTypeID: 456}, nil
}
func (s *rulesFixture) LinkedRules(_ context.Context, input model.LinkedRulesRequest) ([]model.LinkedRules, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(input.Groups) > 10 {
		return nil, record.ErrInvalid
	}
	output := []model.LinkedRules{}
	for _, group := range input.Groups {
		s.groups = append(s.groups, group)
		output = append(output, model.LinkedRules{GroupID: group.ID, Attributes: []model.LinkedAttributeRule{}})
	}
	return output, nil
}
func TestMerchantRuleReaderCapturesAllCombinationsWithExactStoreBinding(t *testing.T) {
	scope := collection.Scope{"org-a", "actor-a", "member-a"}
	storeID := uuid.NewString()
	fixture := &rulesFixture{binding: storecenter.ProductMerchantBinding{OrganizationID: scope.OrganizationID, StoreID: storeID, Site: "shein-us", StoreVersion: 1, ConnectionRevision: 2, ApplicationRevision: "v1:self_operated", ApplicationID: "app-a", ApplicationType: storecenter.ApplicationSelfOperated, SupplierIdentityHash: collection.Digest("merchant"), ServiceExpiresAt: time.Now().Add(time.Hour)}}
	input := goods.OfficialDraftInput{Product: model.PublishProduct{CategoryID: 123, ProductTypeID: 999}}
	for i := 0; i < 25; i++ {
		input.Product.SKCs = append(input.Product.SKCs, model.ProductSKC{SKUs: []model.ProductSKU{{}}})
	}
	reader := RuleReader{Stores: fixture}
	binding, snapshot, err := reader.ReadTargetRules(context.Background(), scope, storeID, input)
	require.NoError(t, err)
	require.Equal(t, fixture.binding, binding)
	require.Len(t, snapshot.Linked, 26)
	require.Len(t, fixture.groups, 26)
	for _, group := range fixture.groups {
		require.EqualValues(t, 456, group.ProductTypeID)
		require.EqualValues(t, 123, group.CategoryID)
	}
	fixture.changed = true
	_, _, err = reader.ReadTargetRules(context.Background(), scope, storeID, input)
	require.ErrorIs(t, err, record.ErrUnavailable, "changed merchant binding never mixes rules from another connection")
}

func TestCandidateCategoryRulesNeverReadOldAttributeCombinations(t *testing.T) {
	scope := collection.Scope{"org-a", "actor-a", "member-a"}
	f := &rulesFixture{binding: storecenter.ProductMerchantBinding{OrganizationID: scope.OrganizationID, StoreID: uuid.NewString(), Site: "shein-us", ApplicationID: "app", ApplicationType: storecenter.ApplicationSelfOperated}}
	reader, ok := any(RuleReader{Stores: f}).(interface {
		ReadCandidateCategoryRules(context.Context, collection.Scope, string, int64) (storecenter.ProductMerchantBinding, goods.OfficialRuleSnapshot, error)
	})
	require.True(t, ok, "candidate category needs the existing owner's narrow base-rule reader")
	if !ok {
		return
	}
	merchant, rules, err := reader.ReadCandidateCategoryRules(context.Background(), scope, f.binding.StoreID, 123)
	require.NoError(t, err)
	require.Equal(t, f.binding, merchant)
	require.EqualValues(t, 456, rules.Attributes.ProductTypeID)
	require.Empty(t, f.groups, "no LinkedRules call without candidate-category attribute values")
	require.Empty(t, rules.Linked)
	_, _, err = reader.ReadCandidateCategoryRules(context.Background(), scope, f.binding.StoreID, 999)
	require.ErrorIs(t, err, record.ErrInvalid, "an unknown category is not an empty valid template")
	f.changed = true
	_, _, err = reader.ReadCandidateCategoryRules(context.Background(), scope, f.binding.StoreID, 123)
	require.Error(t, err, "final expected Store binding must still be authorized")
}
