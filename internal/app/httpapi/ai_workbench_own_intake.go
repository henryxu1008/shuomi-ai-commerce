package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
)

var errOwnIntakeInputRejected = errors.New("workbench own product input rejected before save")

type ownIntakeInput struct {
	DraftRevision int64                       `json:"draftRevision,omitempty"`
	Command       json.RawMessage             `json:"command"`
	Images        []collection.OwnIntakeImage `json:"images"`
}

type homeScene struct {
	Key   string                   `json:"key"`
	Image *agentconfig.SetTemplate `json:"image"`
}

type savedShot struct {
	Purpose  string `json:"purpose"`
	Decision string `json:"decision"`
	Value    string `json:"value"`
	Image    string `json:"image,omitempty"`
}
type savedGallery struct {
	Assessment     []savedShot                  `json:"assessment,omitempty"`
	Expansion      *imageagent.GalleryExpansion `json:"expansion,omitempty"`
	ConversationID string                       `json:"conversationId"`
	MessageID      string                       `json:"messageId"`
	homeScene
	Originals       []string         `json:"originals"`
	Shots           []savedShot      `json:"shots"`
	Storyboard      *savedStoryboard `json:"storyboard,omitempty"`
	RemainingKey    string           `json:"remainingKey"`
	RemainingAction string           `json:"remainingAction"`
}
type savedScene struct {
	media         []collection.OwnIntakeImage
	Gallery       *savedGallery `json:"gallery,omitempty"`
	Home          homeScene     `json:"home"`
	Manual        bool          `json:"manual,omitempty"`
	TransferKey   string        `json:"transferKey"`
	PlanKey       string        `json:"planKey"`
	ConfirmKey    string        `json:"confirmKey"`
	ApprovalKey   string        `json:"approvalKey"`
	Value         string        `json:"value"`
	Image         string        `json:"image"`
	PublicationID string        `json:"publicationId"`
	Version       uint64        `json:"version,string"`
}
type ownIntakeView struct {
	Preparation              *intake.Candidate `json:"preparation,omitempty"`
	GalleryDeliveryAvailable bool              `json:"galleryDeliveryAvailable,omitempty"`
	Scene                    *savedScene       `json:"scene,omitempty"`
	source                   collection.Source

	Draft     *proposalView `json:"draft,omitempty"`
	State     string        `json:"state"`
	MessageID string        `json:"messageId"`
	Key       string        `json:"key,omitempty"`
	ItemID    string        `json:"itemId,omitempty"`
	Title     string        `json:"title,omitempty"`
}

func (a *aiWorkbenchApplication) ownProductIntake(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, action string) {
	if a.ownIntake == nil && a.nativeOwnIntake == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	conversationID, message := c.Param("conversation_id"), c.Param("message_id")
	if !acquisitionHTTPUUID(conversationID) || action != "own-intake-open" && !acquisitionHTTPUUID(message) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	permission := authz.PermissionWorkbenchCollectionManage
	if action == "own-intake-read" {
		permission = authz.PermissionWorkbenchCollectionRead
	}
	ctx, err := a.scopeIdentity(ctx, scope, permission)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	identity, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	members := c.Request.Header.Values("X-Expected-Member-ID")
	if len(members) != 1 || identity.EffectiveMemberID == "" || members[0] != identity.EffectiveMemberID {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	conversation, err := a.store.Get(ctx, scope, conversationID)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if _, allowed := a.authorizedConversation(ctx, scope, conversation); !allowed || !messageListingConversation(conversation) ||
		conversation.BusinessScope.TrialQuoteOnly {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if action != "own-intake-read" && conversation.Archived {
		writeAIWorkbenchError(c, aiworkbench.ErrConversationArchived)
		return
	}
	if message != "" {
		if _, _, ok := a.store.CommerceLongReplyOrigin(ctx, scope, conversationID, message, identity.EffectiveMemberID); ok {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
	}
	if a.nativeOwnIntake != nil && message != "" {
		if origin, notes, ok := a.store.CommerceGoalOrigin(ctx, scope, conversationID, message, identity.EffectiveMemberID); ok && (!a.retainedFullCommerce || origin.WorkScope.CommerceGoalRouteRevision != "") {
			a.serveNativeOwnIntake(c, ctx, origin, notes, conversation, action)
			return
		}
	}
	if a.ownIntake == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if action == "own-intake-shopify-preview" {
		card := workstore.OwnDraftCard{Scope: scope, Conversation: conversationID, Message: message, Member: identity.EffectiveMemberID}
		preview, e := a.previewOwnShopify(c, ctx, card)
		if e != nil {
			writeAIWorkbenchError(c, messageListingError(e))
			return
		}
		workbenchReply(c, http.StatusOK, preview)
		return
	}
	view, err := a.runOwnIntake(c, ctx, scope, conversationID, message, identity.EffectiveMemberID, action)
	if errors.Is(err, errOwnIntakeInputRejected) {
		workbenchReply(c, http.StatusBadRequest, gin.H{"code": "INVALID_REQUEST", "commandAccepted": false})
		return
	}
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	if view.State == "saved" && !conversation.Archived {
		card := workstore.OwnDraftCard{Scope: scope, Member: identity.EffectiveMemberID, Conversation: conversationID, Message: message}
		view.Scene = a.savedSceneAdvice(ctx, card, view.source)
	}
	if a.chatGallery != nil && !conversation.Archived {
		if g, ok := chatGalleryIdentity(c, ctx, scope); ok {
			if view.State == "saved" && view.Scene != nil && view.Scene.Gallery != nil {
				view.GalleryDeliveryAvailable = true
			}
			if view.State == "recheck" {
				if _, err := a.chatGallery.Get(ctx, g, ""); err == nil {
					view.GalleryDeliveryAvailable = true
				}
			}
		}
	}
	workbenchReply(c, http.StatusOK, view)
}

func (a *aiWorkbenchApplication) previewOwnShopify(c *gin.Context, ctx context.Context, card workstore.OwnDraftCard) (gin.H, error) {
	if a.messageListings == nil || a.scopes.reader.Store == nil {
		return nil, aiworkbench.ErrNotFound
	}
	for _, permission := range []string{authz.PermissionWorkbenchListingRead, authz.PermissionWorkbenchListingManage, authz.PermissionWorkbenchListingSubmit} {
		checked, err := a.scopeIdentity(ctx, card.Scope, permission)
		if err != nil {
			return nil, err
		}
		ctx = checked
	}
	key, err := workbenchKey(c)
	var in struct {
		StoreID      string         `json:"storeId"`
		Expected     int64          `json:"expected"`
		Product      ownIntakeInput `json:"product"`
		LocationHash string         `json:"locationHash,omitempty"`
	}
	if err != nil || workbenchJSONLimit(c, &in, workstore.MaxOwnIntakeBytes) != nil || !acquisitionHTTPUUID(in.StoreID) || in.Expected <= 0 || in.Product.DraftRevision != 0 || (in.LocationHash != "" && len(in.LocationHash) != 64) {
		return nil, aiworkbench.ErrInvalid
	}
	d, err := a.store.OwnDraft(ctx, card)
	if err != nil {
		return nil, err
	}
	record, err := a.store.ReadOwnIntake(ctx, card.Scope, card.Conversation, card.Message, card.Member)
	if err != nil {
		return nil, err
	}
	if d.Request == "" || d.Revision != in.Expected || d.SaveHash != "" || record != nil {
		return nil, aiworkbench.ErrProposalStale
	}
	copy, err := draftCopy(d)
	if err != nil {
		return nil, err
	}
	for _, image := range in.Product.Images {
		if !slices.Contains(copy.Input.Photos, image) {
			return nil, aiworkbench.ErrInvalid
		}
	}
	command, err := collectionhttp.ParseMutation(in.Product.Command)
	if err != nil || command.Product == nil {
		return nil, aiworkbench.ErrInvalid
	}
	if _, err = a.ownIntake.PrepareOwnIntake(ctx, key, command, in.Product.Images); err != nil {
		return nil, err
	}
	store, err := a.scopes.reader.Store(ctx, card.Scope, in.StoreID)
	if err != nil || store.ID != in.StoreID || store.Platform != "shopify" || store.Version == 0 {
		return nil, aiworkbench.ErrNotFound
	}
	owner := collection.Scope{OrganizationID: card.Scope.OrganizationID, ActorID: card.Scope.ActorID, MemberID: card.Member}
	preview, err := a.messageListings.supply.PreviewOwnShopify(ctx, owner, in.StoreID, store.Version, card.Message, *command.Product, in.LocationHash)
	if err != nil {
		return nil, err
	}
	result := gin.H{"storeId": in.StoreID, "storeVersion": store.Version, "messageId": card.Message, "revision": d.Revision, "draft": preview.Draft}
	if preview.Inventory != nil {
		result["inventory"] = preview.Inventory
	}
	return result, nil
}

func (a *aiWorkbenchApplication) runOwnIntake(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, conversation, message, member, action string) (ownIntakeView, error) {
	switch action {
	case "own-intake-open":
		id, err := workbenchKey(c)
		if err != nil || workbenchEmptyBody(c) != nil {
			return ownIntakeView{}, aiworkbench.ErrInvalid
		}
		if err := a.store.OpenOwnIntake(ctx, scope, conversation, id); err != nil {
			return ownIntakeView{}, err
		}
		return ownIntakeView{State: "editing", MessageID: id}, nil
	case "own-intake-proposal":
		return a.writeProposal(c, ctx, workstore.OwnDraftCard{Scope: scope, Member: member, Conversation: conversation, Message: message})
	case "own-intake-save":
		return a.freezeAndSaveOwnIntake(c, ctx, scope, conversation, message, member)
	case "own-intake-continue":
		key, err := workbenchKey(c)
		if err != nil || workbenchEmptyBody(c) != nil {
			return ownIntakeView{}, aiworkbench.ErrInvalid
		}
		record, err := a.store.ReadOwnIntake(ctx, scope, conversation, message, member)
		if err != nil {
			return ownIntakeView{}, err
		}
		if record == nil || record.Key != key {
			return ownIntakeView{}, aiworkbench.ErrNotFound
		}
		prior, err := a.projectOwnIntake(ctx, message, record)
		if err != nil || prior.State != "pending" {
			return prior, err
		}
		return a.executeOwnIntake(ctx, message, *record)
	default:
		record, err := a.store.ReadOwnIntake(ctx, scope, conversation, message, member)
		if err != nil {
			return ownIntakeView{}, err
		}
		view, err := a.projectOwnIntake(ctx, message, record)
		card := workstore.OwnDraftCard{Scope: scope, Member: member, Conversation: conversation, Message: message}
		if err == nil && record == nil {
			if a.canPropose(ctx, card) {
				view.Draft, err = a.projectProposal(ctx, card)
			} else if existing, e := a.store.HasOwnDraft(ctx, card); e != nil || existing {
				if e != nil {
					return ownIntakeView{}, e
				}
				view.State = "draft_unavailable"
			}
		}
		return view, err
	}
}

func (a *aiWorkbenchApplication) freezeAndSaveOwnIntake(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, conversation, message, member string) (ownIntakeView, error) {
	key, err := workbenchKey(c)
	var input ownIntakeInput
	if err != nil || workbenchJSONLimit(c, &input, workstore.MaxOwnIntakeBytes) != nil {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	command, err := collectionhttp.ParseMutation(input.Command)
	if err != nil {
		return ownIntakeView{}, a.ownIntakeInputError(ctx, scope, conversation, message, member, err)
	}
	digest, err := a.ownIntake.PrepareOwnIntake(ctx, key, command, input.Images)
	if err != nil {
		return ownIntakeView{}, a.ownIntakeInputError(ctx, scope, conversation, message, member, err)
	}
	input.Command, err = json.Marshal(command)
	if err != nil {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	frozen := frozenOwnStoryboard{ownIntakeInput: input}
	if input.DraftRevision > 0 || a.galleryStoryboardEnabled {
		prior, e := a.store.ReadOwnIntake(ctx, scope, conversation, message, member)
		if e != nil {
			return ownIntakeView{}, e
		}
		if prior != nil {
			var recognized bool
			frozen.Policy, recognized = frozenStoryboardPolicy(prior)
			if !recognized {
				return ownIntakeView{}, aiworkbench.ErrUnavailable
			}
		} else if a.galleryStoryboardEnabled && input.DraftRevision > 0 {
			frozen.Policy = imageagent.GalleryStoryboardVersion
		}
	}
	raw, err := json.Marshal(frozen)
	if err != nil {
		return ownIntakeView{}, aiworkbench.ErrInvalid
	}
	record, first, err := a.store.FreezeOwnIntakeRevision(ctx, scope, conversation, message, member,
		workstore.OwnIntakeRecord{Key: key, InputHash: digest, Input: string(raw)}, input.DraftRevision)
	if err != nil {
		return ownIntakeView{}, err
	}
	if !first {
		return a.projectOwnIntake(ctx, message, &record)
	}
	return a.executeOwnIntake(ctx, message, record)
}

// An invalid submission leaves editing available only while no confirmation for
// this message already exists. A later valid submission still has to win FreezeOwnIntake.
func (a *aiWorkbenchApplication) ownIntakeInputError(ctx context.Context, scope aiworkbench.Scope, conversation, message, member string, cause error) error {
	if !errors.Is(cause, collection.ErrInvalid) {
		return cause
	}
	record, err := a.store.ReadOwnIntake(ctx, scope, conversation, message, member)
	if err != nil {
		return err
	}
	if record == nil {
		return errOwnIntakeInputRejected
	}
	return cause
}

func ownIntakeCommand(record workstore.OwnIntakeRecord) (collection.Mutation, []collection.OwnIntakeImage, error) {
	var input ownIntakeInput
	if json.Unmarshal([]byte(record.Input), &input) != nil {
		return collection.Mutation{}, nil, aiworkbench.ErrUnavailable
	}
	command, err := collectionhttp.ParseMutation(input.Command)
	if err != nil || collection.Digest(command) != record.InputHash {
		return collection.Mutation{}, nil, aiworkbench.ErrUnavailable
	}
	return command, input.Images, nil
}

func (a *aiWorkbenchApplication) executeOwnIntake(ctx context.Context, message string, record workstore.OwnIntakeRecord) (ownIntakeView, error) {
	command, images, err := ownIntakeCommand(record)
	if err != nil {
		return ownIntakeView{}, err
	}
	digest, err := a.ownIntake.PrepareOwnIntake(ctx, record.Key, command, images)
	if err != nil {
		return ownIntakeView{}, err
	}
	if digest != record.InputHash {
		return ownIntakeView{}, aiworkbench.ErrUnavailable
	}
	if _, err := a.ownIntake.Mutate(ctx, record.Key, command); err != nil {
		return ownIntakeView{}, err
	}
	return a.projectOwnIntake(ctx, message, &record)
}

func (a *aiWorkbenchApplication) projectOwnIntake(ctx context.Context, message string, record *workstore.OwnIntakeRecord) (ownIntakeView, error) {
	return projectOwnIntakeWithOwner(ctx, a.ownIntake, message, record)
}

func projectOwnIntakeWithOwner(ctx context.Context, owner *collection.Service, message string, record *workstore.OwnIntakeRecord) (ownIntakeView, error) {
	return projectOwnIntakeProof(message, record, func(r workstore.OwnIntakeRecord) (collection.OwnCreateProof, error) {
		return ownIntakeProof(ctx, owner, r)
	})
}

func projectOwnIntakeProof(message string, record *workstore.OwnIntakeRecord, read func(workstore.OwnIntakeRecord) (collection.OwnCreateProof, error)) (ownIntakeView, error) {
	view := ownIntakeView{State: "editing", MessageID: message}
	if record == nil {
		return view, nil
	}
	view.State, view.Key = "pending", record.Key
	proof, err := read(*record)
	if errors.Is(err, collection.ErrNotFound) {
		return view, nil
	}
	if err != nil {
		return ownIntakeView{}, err
	}
	if proof.Item == nil {
		view.State, view.Key = "recheck", ""
		return view, nil
	}
	view.source = proof.Item.Source
	view.State, view.Key, view.ItemID, view.Title = "saved", "", proof.Item.ID, proof.Item.Title
	return view, nil
}

func (a *aiWorkbenchApplication) readOwnIntakeProof(ctx context.Context, record workstore.OwnIntakeRecord) (collection.OwnCreateProof, error) {
	return ownIntakeProof(ctx, a.ownIntake, record)
}

func ownIntakeProof(ctx context.Context, owner *collection.Service, record workstore.OwnIntakeRecord) (collection.OwnCreateProof, error) {
	command, _, err := ownIntakeCommand(record)
	if err != nil {
		return collection.OwnCreateProof{}, err
	}
	return owner.ReadOwnCreateProof(ctx, record.Key, command)
}

// The key is a locator, not authority. Callers must independently validate the original save and resource.
func ownIntakeSceneKey(card workstore.OwnDraftCard, saveKey, publication, action string) string {
	data, _ := json.Marshal([]string{"shuomi/chat/scene/v1", card.Scope.OrganizationID, card.Scope.ActorID, card.Member, card.Conversation, card.Message, saveKey, publication, action})
	return uuid.NewSHA1(uuid.NameSpaceURL, data).String()
}

// Advice is optional. Lost evidence never hides the actual save receipt and
// cannot turn a later edit, a private reference or an unselected photo into input.
func (a *aiWorkbenchApplication) savedSceneAdvice(ctx context.Context, card workstore.OwnDraftCard, source collection.Source) *savedScene {
	if source.Kind != "own" || source.PublicationID == "" || source.Version == 0 || !a.canPropose(ctx, card) {
		return nil
	}
	d, err := a.store.OwnDraft(ctx, card)
	if err != nil || d.Request == "" || d.SaveHash == "" {
		return nil
	}
	record, err := a.store.ReadOwnIntake(ctx, card.Scope, card.Conversation, card.Message, card.Member)
	if err != nil || record == nil || d.SaveHash != record.InputHash {
		return nil
	}
	w, err := draftCopy(d)
	if err != nil {
		return nil
	}
	receipt, err := a.proposals.runner.ReadProposal(ctx, w.context(card, d))
	if err != nil || receipt == nil {
		return nil
	}
	policy, knownPolicy := frozenStoryboardPolicy(record)
	if !knownPolicy {
		return nil
	}
	scene := receipt.Result.Scene
	command, images, err := ownIntakeCommand(*record)
	if err != nil || command.Product == nil {
		return nil
	}
	for _, image := range images {
		if sceneReference(receipt.Result, image, w.Input.Photos, command.Product.Images) {
			// All tabs resolve the same immutable save and one plan. IDs are
			// lookup keys only. Each owner still checks scope and exact input.
			// The first and remainder requests share this immutable expansion.
			var expansionDigest string
			if e := receipt.Result.Expansion; e != nil {
				raw, _ := json.Marshal(e)
				expansionDigest = "/expansion/" + intakeDigest(raw)
			}
			key := func(action string) string {
				return ownIntakeSceneKey(card, record.Key, source.PublicationID, action+expansionDigest)
			}
			value := "用已保存的商品主图作参考。"
			if scene != nil {
				value = scene.Value
			}
			gallery := savedGalleryPlan(receipt.Result, images, w.Input.Photos, command.Product.Images, key)
			planKey, confirmKey := key("prepare"), key("confirm")
			manual := scene == nil
			if gallery != nil {
				gallery.ConversationID = card.Conversation
				gallery.MessageID = card.Message
				if policy == imageagent.GalleryStoryboardVersion {
					if gallery.Expansion != nil {
						return nil
					}
					proof, err := a.readOwnIntakeProof(ctx, *record)
					if err != nil || proof.Item == nil || proof.Item.Source != source {
						return nil
					}
					version, err := a.ownIntake.ReadOwnVersion(ctx, proof.Item.ID, source.Version)
					if err != nil || version.Version.Version != source.Version || version.Version.PublicationID != source.PublicationID {
						return nil
					}
					gallery.Storyboard, err = buildSavedStoryboard(card, source, version.Product, image.URL, gallery, images, receipt.Result)
					if err != nil {
						return nil
					}
					planKey, confirmKey = key(policy+"/prepare"), key(policy+"/confirm")
					gallery.RemainingKey, gallery.RemainingAction = imageagent.GalleryNext(planKey), imageagent.GalleryNext(confirmKey)
					galleryStoryboardShots(gallery)
					manual = false
				}
			}
			if receipt.Result.Gallery != nil && gallery == nil {
				return nil
			}
			return &savedScene{media: images, Gallery: gallery, Manual: manual, Home: homeScene{Key: key(agentconfig.HomeScenePreset), Image: agentconfig.HomeSceneInput().Image}, Value: value, Image: image.URL, PublicationID: source.PublicationID, Version: source.Version, TransferKey: key("transfer"), PlanKey: planKey, ConfirmKey: confirmKey, ApprovalKey: key("approve")}
		}
	}
	return nil
}

// A manual request starts from the original shared cover. A recommendation
// stays bound to its precise photo, even if another photo is the cover.
func sceneReference(p intake.Proposal, image collection.OwnIntakeImage, inputs []collection.OwnIntakeImage, gallery []string) bool {
	if !slices.Contains(inputs, image) || !slices.Contains(gallery, image.URL) {
		return false
	}
	if p.Scene != nil {
		return p.Scene.ID == image.Hash
	}
	return gallery[0] == image.URL && slices.ContainsFunc(p.Photos, func(c intake.PhotoChoice) bool { return c.ID == image.Hash && c.Use == "common" })
}

// Only the exact common photos of this saved message can drive the gallery.
// A rejected or removed photo never becomes a substitute reference.
func savedGalleryPlan(p intake.Proposal, images, inputs []collection.OwnIntakeImage, urls []string, key func(string) string) *savedGallery {
	if len(p.Gallery) == 0 || len(urls) == 0 {
		return nil
	}
	common := map[string]string{}
	for _, img := range images {
		if slices.Contains(inputs, img) && slices.Contains(urls, img.URL) && slices.ContainsFunc(p.Photos, func(c intake.PhotoChoice) bool { return c.ID == img.Hash && c.Use == "common" }) {
			common[img.Hash] = img.URL
		}
	}
	if len(common) == 0 {
		return nil
	}
	plan := &savedGallery{homeScene: homeScene{Key: key(agentconfig.GalleryPreset), Image: agentconfig.GalleryInput().Image}, Originals: urls,
		RemainingKey: imageagent.GalleryNext(key("prepare")), RemainingAction: imageagent.GalleryNext(key("confirm"))}
	for _, task := range append(plan.Image.Carousel, plan.Image.Detail...) {
		r, ok := p.Gallery[task.Purpose]
		if task.Purpose == "usage_scene" {
			if p.Scene != nil {
				r, ok = intake.SceneAssessment{Decision: "recommend", SceneSuggestion: *p.Scene}, true
			} else if p.SceneReview != nil {
				r, ok = *p.SceneReview, true
			}
		}
		if !ok {
			return nil
		}
		shot := savedShot{Purpose: task.Purpose, Decision: r.Decision, Value: r.Value}
		if r.Decision == "covered" || r.Decision == "recommend" {
			shot.Image = common[r.ID]
			if shot.Image == "" {
				return nil
			}
		}
		plan.Shots = append(plan.Shots, shot)
	}
	if e := p.Expansion; e != nil {
		// Only retained common originals count. A changed selection must not
		// silently substitute another reference, or inflate the requested total.
		if len(common) != len(urls) || len(common)+len(e.Frames) != e.Total || len(e.Frames) == 0 {
			return nil
		}
		distinct := map[string]bool{}
		for _, url := range common {
			if url == "" || distinct[url] {
				return nil
			}
			distinct[url] = true
		}
		for _, photo := range p.Photos {
			if photo.Use == "common" && common[photo.ID] == "" {
				return nil
			}
		}
		plan.Assessment, plan.Shots = plan.Shots, nil
		plan.Expansion = &imageagent.GalleryExpansion{Total: e.Total, Style: e.Style}
		for i, f := range e.Frames {
			url := common[f.ID]
			if url == "" {
				return nil
			}
			plan.Shots = append(plan.Shots, savedShot{Purpose: imageagent.GalleryFrameID(i), Decision: "recommend", Value: f.Value, Image: url})
			plan.Expansion.Frames = append(plan.Expansion.Frames, imageagent.GalleryFrame{Purpose: f.Purpose, Value: f.Value})
		}
	}

	return plan
}

// A supply source also exposes variant-specific photos. Rebuild the exact
// Chat allowlist from the original proposal and save, never the browser.
func (s *savedScene) matchesGallery(organization string, g *imageagent.GalleryStage) bool {
	if s == nil || s.Gallery == nil || g == nil || s.PlanKey != g.FirstKey || s.ConfirmKey != g.FirstAction ||
		s.Gallery.ConversationID != g.ConversationID || s.Gallery.MessageID != g.MessageID || !reflect.DeepEqual(s.Gallery.Expansion, g.Expansion) {
		return false
	}
	if plan := s.Gallery.Storyboard; plan != nil {
		if g.StoryboardDigest != plan.Digest || !slices.EqualFunc(g.Shots, plan.generation, func(a, b imageagent.ImageSetSlotOriginal) bool {
			return a.TaskID == b.TaskID && a.OriginalID == b.OriginalID && a.OriginalIDs == nil && a.Color == ""
		}) {
			return false
		}
	} else if g.StoryboardDigest != "" {
		return false
	}
	i := 0
	for _, shot := range s.Gallery.Shots {
		if shot.Decision != "recommend" {
			continue
		}
		if shot.Image == "" || i >= len(g.Shots) || g.Shots[i].TaskID != shot.Purpose || g.Shots[i].OriginalID != collection.StableID(organization, s.PublicationID, "source-image", shot.Image) {
			return false
		}
		i++
	}
	return i > 0 && i == len(g.Shots)
}

func (a *aiWorkbenchApplication) verifyChatGallery(ctx context.Context, id imageagent.ExecutionIdentity, g *imageagent.GalleryStage, source imageagent.ImageSourceBinding) *savedScene {
	if g == nil || g.StoryboardDigest != "" && !a.galleryStoryboardEnabled || !acquisitionHTTPUUID(g.ConversationID) || !acquisitionHTTPUUID(g.MessageID) || source.ContextKind != imageagent.ImageSourceListing ||
		source.OperationID != id.BusinessTaskID || source.ApplyReceiptID != "" || source.EffectiveVersion != source.OriginalVersion {
		return nil
	}
	scope := aiworkbench.Scope{OrganizationID: id.TenantID, ActorID: id.UserID}
	ctx, err := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchCollectionRead)
	if err != nil {
		return nil
	}
	conversation, err := a.store.Get(ctx, scope, g.ConversationID)
	if err != nil || conversation.Archived || !messageListingConversation(conversation) || conversation.BusinessScope.TrialQuoteOnly {
		return nil
	}
	if _, ok := a.authorizedConversation(ctx, scope, conversation); !ok {
		return nil
	}
	receipt, err := a.store.ReadOwnIntake(ctx, scope, g.ConversationID, g.MessageID, id.MemberID)
	if err != nil || receipt == nil {
		return nil
	}
	view, err := a.projectOwnIntake(ctx, g.MessageID, receipt)
	if err != nil || view.State != "saved" || view.source.PublicationID != source.OriginalPublicationID ||
		view.source.ProductKey != source.ProductID || view.source.Version != source.OriginalVersion {
		return nil
	}
	card := workstore.OwnDraftCard{Scope: scope, Member: id.MemberID, Conversation: g.ConversationID, Message: g.MessageID}
	scene := a.savedSceneAdvice(ctx, card, view.source)
	if !scene.matchesGallery(id.TenantID, g) {
		return nil
	}
	if g.StoryboardDigest != "" {
		current, err := a.readOwnIntakeProof(ctx, *receipt)
		if err != nil || current.Item == nil || current.Item.Source != view.source {
			return nil
		}
		bound, err := boundChatGalleryTransfer(ctx, a.storyboardSupply, scene.TransferKey, *current.Item)
		if err != nil || bound.ID != source.OperationID {
			return nil
		}
	}
	return scene
}
