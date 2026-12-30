package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/localtrial"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"

	"gorm.io/gorm"
)

// InstallProductReviewSchema atomically initializes all three current owners
// in one empty task schema. It is explicit startup work, never request DDL.
func InstallProductReviewSchema(db *gorm.DB) error {
	if db == nil || db.Dialector.Name() != "postgres" {
		return review.ErrUnavailable
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := productsourcing.InstallSchema(tx); err != nil {
			return err
		}
		return reviewstore.InstallSchema(tx)
	})
}

// Issue36LocalTrialSourceWiring keeps the one-shot synthetic sample on the
// admitted Product Review/SRC-1 composition. It is never a serving route.
func Issue36LocalTrialSourceWiring() localtrial.SourceWiring {
	return localtrial.SourceWiring{
		NewProducer: productsourcing.NewInternalProducer,
		NewTransactionReader: func(tx *gorm.DB) (review.SourcePublicationReader, error) {
			return productsourcing.NewTransactionReader(tx)
		},
	}
}

func productReviewSchemaReady(db *gorm.DB) bool {
	if db == nil || db.Dialector.Name() != "postgres" {
		return false
	}
	for _, table := range []string{
		"product_snapshot_versions", "product_snapshot_heads",
		"product_source_publications", "product_source_publication_receipts",
		"product_title_proposals", "product_title_operations",
	} {
		if !db.Migrator().HasTable(table) {
			return false
		}
	}
	return true
}

type productReviewCore struct {
	reader       catalog.CompleteSnapshotReader
	sourceReader *sourcing.InternalProducer
	store        *reviewstore.Repository
}

// Read consumers reuse the current Review owner without constructing its
// producer, mutation service or operation inventory.
func newProductAppliedPublicationReader(db *gorm.DB) (review.AppliedPublicationLookup, error) {
	return newProductReviewRepository(db)
}

// The current Review repository owns this transaction source binding. Native
// draft observations reuse its assembly without constructing title execution.
func newProductReviewRepository(db *gorm.DB) (*reviewstore.Repository, error) {
	return reviewstore.NewRepository(db, func(tx *gorm.DB) (review.SourcePublicationReader, error) {
		return productsourcing.NewTransactionReader(tx)
	})
}

func buildProductReviewCore(db *gorm.DB, resolver *workbenchcontext.Resolver, auth *authz.ListingKitAuthorizer) (productReviewCore, error) {
	if db == nil || resolver == nil || auth == nil || !productReviewSchemaReady(db) {
		return productReviewCore{}, review.ErrUnavailable
	}
	reader, err := catalogstore.NewBoundedSnapshotReader(db, 2<<20)
	if err != nil {
		return productReviewCore{}, err
	}
	store, err := newProductReviewRepository(db)
	if err != nil {
		return productReviewCore{}, err
	}
	sourceReader, err := productsourcing.NewInternalProducer(db, &productReviewLiveOrganizationAccess{resolver: resolver, now: time.Now}, auth)
	if err != nil {
		return productReviewCore{}, err
	}
	return productReviewCore{reader: reader, sourceReader: sourceReader, store: store}, nil
}

type productReviewCapabilityContextKey struct{}

type productReviewRequestCapability struct {
	bearerToken             string
	actorID                 string
	homeOrganizationID      string
	effectiveOrganizationID string
	tokenExpiresAt          time.Time
}

type productReviewCapabilityBinder struct{ now func() time.Time }

func (binder productReviewCapabilityBinder) Bind(ctx context.Context, authorization string) (context.Context, error) {
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	bearer := requestBearerToken(authorization)
	now := binder.now
	if now == nil {
		now = time.Now
	}
	if !ok || bearer == "" || identity.UserID == "" || identity.EffectiveOrganizationID == "" ||
		identity.TenantID != identity.EffectiveOrganizationID || identity.TokenExpiresAt.IsZero() || !now().Before(identity.TokenExpiresAt) {
		return ctx, review.ErrForbidden
	}
	capability := productReviewRequestCapability{
		bearerToken: bearer, actorID: identity.UserID, homeOrganizationID: identity.HomeOrganizationID,
		effectiveOrganizationID: identity.EffectiveOrganizationID, tokenExpiresAt: identity.TokenExpiresAt,
	}
	return context.WithValue(review.WithRenewalBudget(ctx), productReviewCapabilityContextKey{}, capability), nil
}

type productReviewLiveOrganizationAccess struct {
	resolver organizationIdentityResolver
	now      func() time.Time
}

func (access *productReviewLiveOrganizationAccess) ResolveLiveRoles(ctx context.Context, organizationID, actorID string) ([]string, error) {
	if access == nil || access.resolver == nil {
		return nil, sourcing.ErrSourcePublicationUnavailable
	}
	capability, ok := ctx.Value(productReviewCapabilityContextKey{}).(productReviewRequestCapability)
	identity, authenticated := authidentity.AuthenticatedIdentityFromContext(ctx)
	now := access.now
	if now == nil {
		now = time.Now
	}
	if !ok || !authenticated || capability.bearerToken == "" ||
		capability.actorID != actorID || capability.effectiveOrganizationID != organizationID ||
		identity.UserID != actorID || identity.EffectiveOrganizationID != organizationID || identity.TenantID != organizationID ||
		capability.tokenExpiresAt.IsZero() || !now().Before(capability.tokenExpiresAt) {
		return nil, sourcing.ErrPublicationForbidden
	}
	resolved, err := access.resolver.Resolve(ctx, httproute.OrganizationAccessPolicyLiveWrite, workbenchcontext.ResolveInput{
		Identity: authidentity.AuthenticatedIdentity{
			UserID: actorID, HomeOrganizationID: capability.homeOrganizationID, TokenExpiresAt: capability.tokenExpiresAt,
		},
		BearerToken: capability.bearerToken, RequestedOrganizationID: organizationID,
	})
	if err != nil {
		switch e := reviewAccessError(ctx, err); e {
		case review.ErrForbidden:
			return nil, sourcing.ErrPublicationForbidden
		case review.ErrAccessCheckFailed:
			return nil, sourcing.ErrAccessCheckFailed
		case review.ErrAccessUnavailable:
			return nil, sourcing.ErrReadAccessUnavailable
		case context.Canceled, context.DeadlineExceeded:
			return nil, e
		default:
			return nil, sourcing.ErrSourcePublicationUnavailable
		}
	}
	if resolved.UserID != actorID || resolved.EffectiveOrganizationID != organizationID || resolved.TenantID != organizationID {
		return nil, sourcing.ErrPublicationForbidden
	}
	if identity.EffectiveMemberID != "" && resolved.EffectiveMemberID != identity.EffectiveMemberID {
		return nil, sourcing.ErrPublicationForbidden
	}
	return append([]string(nil), resolved.Roles...), nil
}

var _ sourcing.LiveOrganizationAccess = (*productReviewLiveOrganizationAccess)(nil)

// An inaccessible subject and a failed read both stop disclosure and writes.
// Only a single known lookup failure is eligible for an internal recheck.
func reviewAccessError(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil:
		return nil
	case workbenchIdentityRejected(err):
		return review.ErrForbidden
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	case err == authz.ErrRolePolicyReadFailed || err == workbenchcontext.ErrAuthorizationLookupUnavailable:
		return review.ErrAccessCheckFailed
	case err == workbenchcontext.ErrAuthorizationReadFailed:
		return review.ErrAccessUnavailable
	default:
		return review.ErrUnavailable
	}
}
