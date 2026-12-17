package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

const chatProductGalleryRoute = workbenchChatBase + "/:conversation_id/own-product-intakes/:message_id/gallery"

func (a *aiWorkbenchApplication) attachChatGallery(ctx context.Context, db *gorm.DB, images *fullImageApplication, owns *collection.Service, supply *preparation.Service) error {
	if a.conversationOnly || a.ownIntake == nil || a.proposals == nil || images == nil || images.delivery == nil || images.runs() == nil || owns == nil {
		return asset.ErrRepositoryUnavailable
	}
	support, ok := images.delivery.Materials.(imageapp.DeliveryMaterials)
	if !ok || support.RunAdmission == nil || support.Candidates == nil || support.WriteSources == nil || support.Generated == nil ||
		support.OwnedSource == nil || support.OwnedReference == nil {
		return asset.ErrRepositoryUnavailable
	}
	store, err := assetstore.NewChatGalleryRepository(ctx, db)
	if err != nil {
		return err
	}
	objects, ok := images.delivery.Storage.(asset.GalleryPrivateObjects)
	if !ok {
		return asset.ErrRepositoryUnavailable
	}
	a.chatGallery = &asset.GalleryDelivery{Proofs: chatGalleryProofs{workbench: a, runs: images.runs(),
		collection: owns, supply: supply, materials: support, restricted: images.restrictedOrganization}, Records: store, Objects: objects}
	a.chatGalleryCapacity = images.capacity
	a.storyboardSupply = supply
	return nil
}

func chatGalleryIdentity(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) (asset.GalleryScope, bool) {
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	members := c.Request.Header.Values("X-Expected-Member-ID")
	out := asset.GalleryScope{TenantID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: identity.EffectiveMemberID,
		ConversationID: c.Param("conversation_id"), MessageID: c.Param("message_id")}
	return out, ok && identity.EffectiveOrganizationID == scope.OrganizationID && identity.UserID == scope.ActorID &&
		len(members) == 1 && members[0] == out.MemberID && out.Valid()
}

func (a *aiWorkbenchApplication) productGallery(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, action string) {
	s, ok := chatGalleryIdentity(c, ctx, scope)
	if !ok || a.chatGallery == nil || a.chatGalleryCapacity == nil {
		writeChatGalleryError(c, asset.ErrGalleryNotFound)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	svc := a.chatGallery
	query := c.Request.URL.Query()
	if action != "chat-gallery-zip" && c.Request.URL.RawQuery != "" || action == "chat-gallery-origin" && c.GetHeader("Idempotency-Key") != "" {
		writeChatGalleryError(c, asset.ErrGalleryInput)
		return
	}
	if action == "chat-gallery-confirm" || action == "chat-gallery-storyboard-confirm" || action == "chat-gallery-recover" || action == "chat-gallery-retire-outline" || action == "chat-gallery-preview" || action == "chat-gallery-image" || action == "chat-gallery-zip" || action == "chat-gallery-origin" || action == "chat-gallery-overview" {
		done, err := a.chatGalleryCapacity.Acquire(ctx, 1)
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		defer done()
	}
	switch action {
	case "chat-gallery-overview":
		// Historical read and fresh write authority are separate. Revoking the
		// latter must not invalidate an otherwise still-authorized Ready pack.
		g, readErr := svc.Get(ctx, s, "")
		if readErr != nil && !errors.Is(readErr, asset.ErrGalleryNotFound) {
			writeChatGalleryError(c, readErr)
			return
		}
		b, basisErr := svc.Basis(ctx, s)
		overview := gin.H{}
		if readErr == nil {
			overview["receipt"] = chatGalleryReadableReceipt(ctx, svc, g)
		}
		// Turning off new writes preserves the receipt for already-saved packs
		// without presenting a storyboard basis as the legacy review mode.
		if basisErr == nil && (b.StoryboardIdentity == "" || a.galleryStoryboardEnabled) {
			// An aborted attempt did not supersede the previously saved pack.
			// Resolve only the exact historical parent through the normal permission check.
			ready := g
			if g.ParentActionID != "" && (g.State == asset.GalleryQuotaRejected || g.State == asset.GallerySourceChanged || g.State == asset.GalleryClosed) {
				parent, err := svc.Get(ctx, s, g.ParentActionID)
				if err != nil || parent.State != asset.GalleryReady {
					c.JSON(http.StatusOK, overview)
					return
				}
				ready = parent
			}
			b = b.KeepReviewedDetail(ready)
			slots := make([]gin.H, 0, len(b.Slots))
			for _, slot := range b.Slots {
				slots = append(slots, gin.H{"role": slot.Role, "available": slot.Input != nil, "facts": slot.Facts})
			}
			projection := gin.H{"digest": b.Digest(), "slots": slots}
			if readErr == nil && b.CanReviewOutlinePredecessor(ready) {
				projection["outlineReviewActionId"] = ready.ActionID
			}
			if b.StoryboardIdentity != "" {
				projection["storyboardIdentity"] = b.StoryboardIdentity
				if options := b.DetailChoices(); len(options) != 0 && (ready.State != asset.GalleryReady || !slices.ContainsFunc(ready.Slots, func(slot asset.GalleryReviewSlot) bool {
					return slot.Role == asset.GalleryDetail
				})) {
					projection["detailChoices"] = options
				}
			}
			overview["basis"] = projection
		} else if readErr != nil {
			if basisErr == nil {
				basisErr = asset.ErrGalleryNotFound
			}
			writeChatGalleryError(c, basisErr)
			return
		}
		c.JSON(http.StatusOK, overview)
	case "chat-gallery-origin":
		value, err := svc.Origin(ctx, s, c.Param("action_id"), asset.GalleryRole(c.Param("slot")))
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		c.JSON(http.StatusOK, value)
	case "chat-gallery-status":
		g, err := svc.Get(ctx, s, c.Param("action_id"))
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		c.JSON(http.StatusOK, chatGalleryReadableReceipt(ctx, svc, g))
	case "chat-gallery-preview":
		var in asset.GalleryPreviewRequest
		if workbenchJSONLimit(c, &in, 16<<10) != nil {
			writeChatGalleryError(c, asset.ErrGalleryInput)
			return
		}
		p, err := svc.Preview(ctx, s, in)
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		c.Header("X-Chat-Gallery-Preview", p.Digest)
		if frame := p.PhotoFrame; !frame.Empty() {
			c.Header("X-Chat-Gallery-Photo-Frame", fmt.Sprintf("%d,%d,%d,%d", frame.Min.X, frame.Min.Y, frame.Dx(), frame.Dy()))
		}
		c.Header("X-Chat-Gallery-SHA256", p.File.Digest)
		c.Header("Content-Length", strconv.Itoa(len(p.PNG)))
		c.Data(http.StatusOK, "image/png", p.PNG)
	case "chat-gallery-confirm":
		var in asset.GalleryConfirmRequest
		key, err := workbenchKey(c)
		if err != nil || workbenchJSONLimit(c, &in, 16<<10) != nil || key != in.ActionID {
			writeChatGalleryError(c, asset.ErrGalleryInput)
			return
		}
		g, err := svc.Confirm(ctx, s, in)
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		c.JSON(http.StatusOK, g.GalleryReceipt)
	case "chat-gallery-storyboard-confirm":
		if !a.galleryStoryboardEnabled {
			writeChatGalleryError(c, asset.ErrGalleryNotFound)
			return
		}
		var in asset.GalleryStoryboardConfirmRequest
		key, err := workbenchKey(c)
		if err != nil || workbenchJSONLimit(c, &in, 16<<10) != nil || key != in.ActionID {
			writeChatGalleryError(c, asset.ErrGalleryInput)
			return
		}
		g, err := svc.ConfirmStoryboard(ctx, s, in)
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		c.JSON(http.StatusOK, g.GalleryReceipt)
	case "chat-gallery-retire-outline":
		var in asset.GalleryRetirementRequest
		key, err := workbenchKey(c)
		if err != nil || key != c.Param("action_id") || workbenchJSONLimit(c, &in, 16<<10) != nil || key != in.ActionID {
			writeChatGalleryError(c, asset.ErrGalleryInput)
			return
		}
		result, err := svc.RetireOutline(ctx, s, in)
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		c.JSON(http.StatusOK, result)
	case "chat-gallery-recover":
		key, err := workbenchKey(c)
		if err != nil || key != c.Param("action_id") || workbenchEmptyBody(c) != nil {
			writeChatGalleryError(c, asset.ErrGalleryInput)
			return
		}
		g, err := svc.Recover(ctx, s, key)
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		c.JSON(http.StatusOK, g.GalleryReceipt)
	case "chat-gallery-image", "chat-gallery-zip":
		role := c.Param("slot")
		single := action == "chat-gallery-image"
		roles := []asset.GalleryRole{asset.GalleryRole(role)}
		if !single {
			if len(query) != 1 || len(query["slots"]) != 1 || len(query.Get("slots")) > 80 {
				writeChatGalleryError(c, asset.ErrGalleryInput)
				return
			}
			roles = nil
			for _, slot := range strings.Split(query.Get("slots"), ",") {
				roles = append(roles, asset.GalleryRole(slot))
			}
		}
		raw, name, err := svc.Download(ctx, s, c.Param("action_id"), roles, single)
		if err != nil {
			writeChatGalleryError(c, err)
			return
		}
		typ := "application/zip"
		if single {
			typ = "image/png"
		}
		sum := sha256.Sum256(raw)
		c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
		c.Header("Content-Length", strconv.Itoa(len(raw)))
		c.Header("X-Chat-Gallery-SHA256", hex.EncodeToString(sum[:]))
		c.Data(http.StatusOK, typ, raw)
	default:
		writeChatGalleryError(c, asset.ErrGalleryNotFound)
	}
}

// RecoveryAllowed is read metadata about this exact pending action, never
// a recorded grant or a substitute for Recover's fresh authorization.
func chatGalleryReadableReceipt(ctx context.Context, svc *asset.GalleryDelivery, record asset.GalleryRecord) any {
	type receiptWithRecovery struct {
		asset.GalleryReceipt
		RecoveryAllowed bool `json:"recoveryAllowed,omitempty"`
	}
	return receiptWithRecovery{
		GalleryReceipt: record.GalleryReceipt,
		RecoveryAllowed: record.State == asset.GalleryPending &&
			svc.Proofs.AuthorizeGalleryRecovery(ctx, record.Source) == nil,
	}
}

func writeChatGalleryError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE"
	switch {
	case errors.Is(err, asset.ErrGalleryNotFound) || errors.Is(err, asset.ErrSourceApprovalForbidden) || errors.Is(err, aiworkbench.ErrNotFound):
		status, code = http.StatusNotFound, "NOT_FOUND"
	case errors.Is(err, asset.ErrDeliveryImage) || errors.Is(err, asset.ErrDeliverySize):
		status, code = http.StatusUnprocessableEntity, "GALLERY_SOURCE_FORMAT"
	case errors.Is(err, asset.ErrGalleryInput):
		status, code = http.StatusBadRequest, "GALLERY_INPUT"
	case errors.Is(err, asset.ErrGalleryIncomplete):
		status, code = http.StatusConflict, "GALLERY_INCOMPLETE"
	case errors.Is(err, asset.ErrGalleryRendererChanged):
		status, code = http.StatusConflict, "GALLERY_RENDER_CHANGED"
	case errors.Is(err, asset.ErrGalleryChanged) || errors.Is(err, imageagent.ErrRevisionConflict):
		status, code = http.StatusConflict, "GALLERY_CHANGED"
	case errors.Is(err, asset.ErrGalleryRetirementUnavailable):
		status, code = http.StatusServiceUnavailable, "GALLERY_RETIREMENT_UNAVAILABLE"
	case errors.Is(err, asset.ErrGalleryPending):
		status, code = http.StatusServiceUnavailable, "GALLERY_PENDING"
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(status, gin.H{"code": code})
}
