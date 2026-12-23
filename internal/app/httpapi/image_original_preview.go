package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	kernelmodule "github.com/henryxu1008/shuomi-ai-commerce/internal/kernel/module"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"gorm.io/gorm"
)

// The same protected media reader is usable without an execution service. The
// standalone composition registers only the own-item GET needed by the Chat card.
type protectedOriginalModule struct {
	current    catalog.CompleteSnapshotReader
	sources    imageapp.ImageSetSourceReader
	managed    *imageapp.ManagedOriginals
	restricted string
	bind       func(context.Context, string) (context.Context, error)
}

func (protectedOriginalModule) Name() string                { return "product-image-set" }
func (protectedOriginalModule) Enabled(*config.Config) bool { return true }
func (m protectedOriginalModule) Register(reg *kernelmodule.Registry) error {
	if m.sources == nil || m.managed == nil || m.bind == nil || m.current == nil {
		return imageagent.ErrCommandBlocked
	}
	reg.AddRoutes(m.ownRoute())
	return nil
}
func (m protectedOriginalModule) ownRoute() httproute.Descriptor {
	return m.route(imageSetRouteOwner{ownProductImageSetBase, "item_id", imageagent.ImageSourceOwnProduct})
}
func (m protectedOriginalModule) route(owner imageSetRouteOwner) httproute.Descriptor {
	return httproute.Descriptor{Method: http.MethodGet, Path: owner.base + "/originals/:asset_id", Module: m.Name(), AuthPolicy: httproute.AuthPolicyVerifiedIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, Permission: authz.PermissionImageAgentRead, RequestTimeout: 30 * time.Second, Handler: func(c *gin.Context) { m.read(c, owner) }}
}
func readAuthorizedOriginals(c *gin.Context, ctx context.Context, exec imageagent.ExecutionIdentity, kind imageagent.ImageSourceContextKind, reader imageapp.ImageSetSourceReader, preview bool) (imageagent.ImageSetPreparation, error) {
	var empty imageagent.ImageSetPreparation
	q := c.Request.URL.Query()
	for key, values := range q {
		if len(values) != 1 || (key != "effectiveCatalogVersion" && key != "applyReceiptId" && (!preview || key != "publicationId") && (kind != imageagent.ImageSourceOwnProduct || key != "originalCatalogVersion")) {
			return empty, imageagent.ErrValidation
		}
	}
	version, e := fullImageCatalogVersion(q.Get("effectiveCatalogVersion"))
	if e != nil {
		return empty, e
	}
	original, e := fullImageCatalogVersion(q.Get("originalCatalogVersion"))
	if e != nil {
		return empty, e
	}
	apply := q.Get("applyReceiptId")
	if apply != "" && (!acquisitionHTTPUUID(apply) || version == 0) {
		return empty, imageagent.ErrValidation
	}
	if preview && (version == 0 || q.Get("publicationId") == "") {
		return empty, imageagent.ErrRunNotFound
	}
	if reader == nil {
		return empty, imageagent.ErrCommandBlocked
	}
	src, e := reader.ReadImageSetSource(ctx, exec, imageagent.PrepareImageSetInput{ContextKind: kind, ContextID: exec.BusinessTaskID, Target: imageagent.ImageTargetSelection{Platform: "product"}, EffectiveCatalogVersion: version, OriginalCatalogVersion: original, ApplyReceiptID: apply, ListManagedOriginals: true})
	if e == nil && preview && (!src.OwnProduct || src.Source.OriginalPublicationID != q.Get("publicationId") || src.Source.OperationID != exec.BusinessTaskID || src.Source.ContextKind != kind || src.Source.EffectiveVersion != version || src.Source.ApplyReceiptID != apply) {
		return empty, imageagent.ErrRunNotFound
	}
	return src, e
}
func (m protectedOriginalModule) read(c *gin.Context, owner imageSetRouteOwner) {
	identity, ok := authidentity.AuthenticatedIdentityFromContext(c.Request.Context())
	if !ok || identity.TenantID == "" || identity.TenantID != identity.EffectiveOrganizationID || identity.EffectiveMemberID == "" || identity.UserID == "" || m.restricted != "" && m.restricted != identity.TenantID {
		writeFullImageError(c, imageagent.ErrIdentityRequired, false)
		return
	}
	id := c.Param(owner.param)
	if !acquisitionHTTPUUID(id) {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	if m.bind == nil || m.sources == nil || m.managed == nil {
		writeFullImageError(c, imageagent.ErrCommandBlocked, false)
		return
	}
	if !emptyAcquisitionImageBody(c) {
		return
	}
	ctx, e := m.bind(c.Request.Context(), c.GetHeader("Authorization"))
	if e != nil {
		writeFullImageError(c, e, false)
		return
	}
	exec := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: identity.TenantID, UserID: identity.UserID, MemberID: identity.EffectiveMemberID, BusinessTaskID: id}
	src, e := readAuthorizedOriginals(c, ctx, exec, owner.kind, m.sources, true)
	if e != nil {
		writeFullImageError(c, e, false)
		return
	}
	if m.current != nil {
		b := src.Source
		if src.HistoricalSource {
			writeFullImageError(c, imageagent.ErrRevisionConflict, false)
			return
		}
		head, e := m.current.GetCurrentSnapshot(ctx, catalog.SnapshotIdentity{TenantID: exec.TenantID, ProductKey: b.ProductID})
		if e != nil || head.Identity.TenantID != exec.TenantID || head.Identity.ProductKey != b.ProductID || head.Version != b.EffectiveVersion || head.PublicationID != src.EffectivePublicationID {
			writeFullImageError(c, imageagent.ErrRevisionConflict, false)
			return
		}
	}
	original, ok := originalRef(src, c.Param("asset_id"))
	if !ok || original.ManagedProductOriginalDigest() == "" {
		writeFullImageError(c, imageagent.ErrRunNotFound, false)
		return
	}
	bound := src.Source
	bound.OwnProduct = true
	data, e := m.managed.Read(ctx, exec, bound, original, 3<<20)
	if e != nil {
		writeFullImageError(c, e, false)
		return
	}
	content := http.DetectContentType(data)
	if content != "image/jpeg" && content != "image/png" {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, content, data)
}

func managedOriginalReader(db *gorm.DB, media *collectionSourceMediaDependencies) (*imageapp.ManagedOriginals, error) {
	pub, e := newOwnProductHistoryReader(db)
	if e != nil {
		return nil, e
	}
	// Even when storage is disabled, recognize reserved source-media references
	// and suppress them. Never turn a former private upload into a public URL.
	if media == nil {
		media = &collectionSourceMediaDependencies{}
	}
	return &imageapp.ManagedOriginals{Publications: pub, IdentifyOriginals: listingapp.SourceImages, OwnedReference: media.classifyPublishedReference, OwnedSource: media.readAuthorizedPublished}, nil
}
func (a *aiWorkbenchApplication) composeGoalOriginals(db *gorm.DB, media *collectionSourceMediaDependencies, live collection.ExecutionAuthorizer, restricted string) (*protectedOriginalModule, error) {
	if a.messageListings == nil || !a.messageListings.goals || !a.messageListings.goalImages {
		return nil, nil
	}
	d := a.messageListings
	effective, ok := d.supply.Products.(listingapp.EffectiveProductReader)
	if !ok || effective.Snapshots == nil {
		return nil, nil
	}
	heads, ok := effective.Snapshots.(catalog.CompleteSnapshotReader)
	if !ok {
		return nil, nil
	}
	applied, ok := effective.Reviews.(review.AppliedPublicationLookup)
	if !ok {
		return nil, nil
	}
	managed, e := managedOriginalReader(db, media)
	if e != nil {
		return nil, e
	}
	sources := imageapp.ImageSetSourceRouter{OwnProduct: listingapp.OwnProductImageSources{Items: d.items, Authorization: live, Products: imageapp.EffectiveImageProductReader{Snapshots: effective.Snapshots, Applied: applied}, Managed: managed}, Supply: listingapp.ImageSetSources{Permission: preparation.PermissionRead, Sources: d.supply.Sources, Authorization: d.supply.Authorization, Products: effective, Managed: managed}}
	a.attachGoalOriginals(sources, restricted)
	if d.originals == nil || media == nil || media.Storage == nil {
		return nil, nil
	}
	return &protectedOriginalModule{current: heads, sources: sources, managed: managed, restricted: restricted, bind: (productReviewCapabilityBinder{now: time.Now}).Bind}, nil
}
