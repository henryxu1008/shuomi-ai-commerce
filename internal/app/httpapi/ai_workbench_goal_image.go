package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

func (a *aiWorkbenchApplication) listingGoalImage(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, action string) {
	chat, msg := c.Param("conversation_id"), c.Param("message_id")
	if !acquisitionHTTPUUID(chat) || !acquisitionHTTPUUID(msg) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	if action == "originals" && !emptyAcquisitionImageBody(c) {
		return
	}
	write := action != "status" && action != "originals"
	ctx, r, err := a.imageRoot(ctx, scope, chat, msg, write)
	if err != nil {
		writeAIWorkbenchError(c, goalImageWriteError(err))
		return
	}
	status, err := a.goalImageRequest(c, ctx, r, action)
	if err != nil {
		if rejected, ok := err.(staleOriginalSelection); action == "adopt-original" && ok {
			workbenchReply(c, http.StatusConflict, gin.H{"code": "ORIGINAL_SELECTION_STALE", "commandAccepted": false, "requestKey": rejected.requestKey})
			return
		}
		writeAIWorkbenchError(c, goalImageWriteError(err))
		return
	}
	_, again, err := a.imageRoot(ctx, scope, chat, msg, write)
	if err != nil || !r.current(again) {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	status["itemVersion"] = r.facts.version
	workbenchReply(c, http.StatusOK, status)
}
func (r goalImageRoot) current(n goalImageRoot) bool {
	return r.owner == n.owner && r.goal == n.goal && r.facts.version == n.facts.version && r.facts.store.Version == n.facts.store.Version && r.facts.item.Item.Source == n.facts.item.Item.Source && r.facts.item.Item.Revision == n.facts.item.Item.Revision && r.publication == n.publication && r.apply == n.apply
}
func goalImageBlocked(reason string) gin.H { return gin.H{"state": "blocked", "reason": reason} }
func goalImageUnknown(key string) gin.H {
	return gin.H{"state": "unknown", "requestKey": key, "reason": "请求已记录，暂未读到确定结果。请刷新查看，不要重复提交。"}
}
func (a *aiWorkbenchApplication) goalImageRequest(c *gin.Context, ctx context.Context, r goalImageRoot, action string) (gin.H, error) {
	if action == "originals" || action == "adopt-original" {
		return a.goalOriginalRequest(c, ctx, r, action)
	}
	act, found, err := r.lookup(ctx, a, "prepare")
	if err != nil {
		return nil, err
	}
	if found {
		kind, err := goalImageActionKind(act)
		if err != nil {
			return nil, err
		}
		if kind == "original" {
			if action == "status" {
				return a.readOriginalClaim(ctx, r, act)
			}
			return nil, aiworkbench.ErrIdempotencyConflict
		}
	}
	approved, full, err := a.goalMainImageInventory(ctx, r.owner, r.facts)
	if err != nil {
		return nil, err
	}
	if approved && action == "status" {
		return gin.H{"state": "approved"}, nil
	}
	if !approved && full {
		if action == "status" {
			return goalImageBlocked(fmt.Sprintf("该商品已批准 %d 张图片，未留主图位置。请先在商品图片中调整已采用的图片，再回来处理主图。", asset.MaxApprovedImages)), nil
		}
		return nil, aiworkbench.ErrProposalStale
	}
	img := a.messageListings.contentImages
	if !a.messageListings.goalImages || img == nil || img.executionDisabled || img.readSources == nil || img.service == nil || img.runs() == nil || img.capacity == nil || img.selections == nil || img.inventories == nil || img.approvals == nil || img.quotes == nil {
		if action == "status" {
			return goalImageBlocked("尚未配置可用的商品图片工作台。"), nil
		}
		return nil, aiworkbench.ErrUnavailable
	}
	if img.restrictedOrganization != "" && img.restrictedOrganization != r.scope.OrganizationID {
		return nil, aiworkbench.ErrNotFound
	}
	var key string
	if action != "status" {
		key, err = workbenchKey(c)
		if err != nil {
			return nil, err
		}
	}
	var f goalImageFrozen
	if found && (json.Unmarshal([]byte(act.Input), &f) != nil || !f.matches(r)) {
		return nil, aiworkbench.ErrProposalStale
	}
	if approved {
		if action != "approve" {
			return nil, aiworkbench.ErrProposalStale
		}
		var in goalImageApproval
		if workbenchJSONLimit(c, &in, 2048) != nil {
			return nil, aiworkbench.ErrInvalid
		}
		ok, e := r.sameClaim(ctx, a, "approve", key, &in)
		if e != nil {
			return nil, e
		}
		if !ok {
			return nil, aiworkbench.ErrProposalStale
		}
		return r.approvedReply(ctx, img, in)
	}
	if action == "prepare" {
		var in goalImagePrepare
		if workbenchJSONLimit(c, &in, 1024) != nil || in.ItemVersion == 0 || in.OriginalID == "" || len(in.OriginalID) > 192 || len(in.OptionID) != 64 {
			return nil, aiworkbench.ErrInvalid
		}
		if in.ItemVersion != r.facts.version {
			return nil, aiworkbench.ErrProposalStale
		}
		if found {
			if act.RequestKey != key || f.Pick != in {
				return nil, aiworkbench.ErrIdempotencyConflict
			}
		} else {
			f, err = r.freeze(ctx, a, img, in)
			if err != nil {
				return nil, err
			}
			if err = a.startMainImage(ctx, r, img, key, f); err != nil && !errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
				return nil, err
			}
			lostRace := errors.Is(err, aiworkbench.ErrIdempotencyConflict)
			act, found, err = r.lookup(ctx, a, "prepare")
			if !found && err == nil && lostRace {
				return nil, aiworkbench.ErrIdempotencyConflict
			}
			if err != nil || !found {
				return nil, aiworkbench.ErrUnavailable
			}
			// A concurrent tab may have won with different private owner keys.
			// Read its exact input for same-request recovery; never re-dispatch.
			if json.Unmarshal([]byte(act.Input), &f) != nil || !f.matches(r) {
				return nil, aiworkbench.ErrProposalStale
			}
			if act.RequestKey != key || f.Pick != in {
				return nil, aiworkbench.ErrIdempotencyConflict
			}
		}
	}
	if !found {
		if action != "status" {
			return nil, aiworkbench.ErrNotFound
		}
		return r.imageOptions(ctx, img)
	}
	sid, err := f.transferSource(ctx, a.messageListings.supply.Preparations)
	if errors.Is(err, preparation.ErrNotFound) && (action == "status" || action == "prepare") {
		return goalImageUnknown(act.RequestKey), nil
	}
	if err != nil {
		return nil, err
	}
	p, err := r.verifiedRun(ctx, img, f, sid)
	if errors.Is(err, imageagent.ErrRunNotFound) && (action == "status" || action == "prepare") {
		return goalImageUnknown(act.RequestKey), nil
	}
	if err != nil {
		return nil, err
	}
	if action == "confirm" || action == "approve" {
		if err = a.advanceGoalImage(c, ctx, r, img, p, action, key); err != nil {
			return nil, err
		}
		p, err = r.verifiedRun(ctx, img, f, sid)
		if err != nil {
			return nil, err
		}
		if yes, e := a.goalMainApproved(ctx, r.owner, r.facts); e != nil {
			return nil, e
		} else if yes {
			if action == "approve" {
				claim, ok, x := r.lookup(ctx, a, "approve")
				var input goalImageApproval
				if x != nil || !ok || claim.RequestKey != key || json.Unmarshal([]byte(claim.Input), &input) != nil {
					return nil, aiworkbench.ErrProposalStale
				}
				return r.approvedReply(ctx, img, input)
			}
			return gin.H{"state": "approved"}, nil
		}
	}
	return a.projectGoalImage(ctx, r, img, p, act)
}
func (a *aiWorkbenchApplication) startMainImage(ctx context.Context, r goalImageRoot, img *fullImageApplication, key string, f goalImageFrozen) error {
	release, e := img.capacity.Acquire(ctx, 1)
	if e != nil {
		return e
	}
	defer release()
	if e = a.checkImageBeforeWrite(ctx, r); e != nil {
		return e
	}
	first, e := r.claim(ctx, a, "prepare", key, f)
	if e != nil || !first {
		return e
	}
	sid, e := a.transferChosenOriginal(ctx, r, f.goalImageTransfer, f.Pick.OriginalID, img.readSources)
	if e != nil {
		return e
	}
	_, e = img.service.PrepareImageSet(ctx, f.imageInput(sid))
	return e
}
func (a *aiWorkbenchApplication) checkImageBeforeWrite(ctx context.Context, r goalImageRoot) error {
	fresh, n, e := a.imageRoot(ctx, r.scope, r.chat, r.message, true)
	if e != nil {
		return e
	}
	if !r.current(n) {
		return aiworkbench.ErrProposalStale
	}
	yes, full, e := a.goalMainImageInventory(fresh, r.owner, n.facts)
	if e != nil {
		return e
	}
	if yes || full {
		return aiworkbench.ErrProposalStale
	}
	return nil
}

// Never expose a private owner's URL: the same row builder serves both routes.
func goalImageOriginalOptions(src imageagent.ImageSetPreparation) []gin.H {
	return goalImageOriginalRows(src, nil)
}
func goalImageOriginalRows(src imageagent.ImageSetPreparation, include func(imageagent.AuthorizedAsset, gin.H) bool) []gin.H {
	originals := make([]gin.H, 0, len(src.Catalog.Assets))
	position := 0
	for _, o := range imageSetOrderedOriginals(src) {
		if o.Type != imageagent.AuthorizedAssetSource {
			continue
		}
		position++
		label := fmt.Sprintf("备选原图 %d", position)
		if pos := src.OriginalPositions[o.ID]; pos > 0 {
			label = fmt.Sprintf("商品原图 %d", pos)
		}
		row := gin.H{"id": o.ID, "url": imageSetOriginalDisplay(src.Source, o), "label": label}
		if include == nil || include(o, row) {
			originals = append(originals, row)
		}
	}
	return originals
}

func (r goalImageRoot) imageOptions(ctx context.Context, img *fullImageApplication) (gin.H, error) {
	src, err := r.source(ctx, img.readSources, imageagent.ImageSourceOwnProduct, r.goal.ItemID)
	if err != nil {
		return nil, err
	}
	var options []gin.H
	originals := goalImageOriginalOptions(src)
	if len(originals) == 0 {
		return goalImageBlocked("这件商品还没有可编辑的已授权原图。"), nil
	}
	opts, err := r.options(ctx, img)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		return nil, err
	}
	switch {
	case errors.Is(err, errGoalImageTemplate):
		return goalImageBlocked("请先启用商品图片工作台，并配置含一个商品识别主图任务的默认模板。"), nil
	case errors.Is(err, errGoalImageBudget):
		return goalImageBlocked("处理一张主图的报价超过本次任务上限，不会开始或扣费。"), nil
	case errors.Is(err, errGoalImageMode):
		return goalImageBlocked("当前图片工作台的执行模式不允许处理主图。"), nil
	case errors.Is(err, imageagent.ErrBudgetQuoteUnavailable):
		return goalImageBlocked("无法核实一张图的费用上限，本次不会执行。"), nil
	case err != nil:
		return goalImageBlocked("暂时无法读取图片工作台的配置或报价。"), nil
	case len(opts) == 0:
		return goalImageBlocked("没有获准用于商品参考图编辑的模型。"), nil
	}
	for _, o := range opts {
		options = append(options, gin.H{"id": collection.Digest(o), "label": o.Label})
	}
	return gin.H{"state": "choose", "originals": originals, "options": options}, nil
}
func (r goalImageRoot) sameClaim(ctx context.Context, a *aiWorkbenchApplication, action, key string, v any) (bool, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return false, err
	}
	x, ok, e := r.lookup(ctx, a, action)
	if e != nil || !ok {
		return false, e
	}
	if x.RequestKey != key || x.Input != string(raw) {
		return false, aiworkbench.ErrIdempotencyConflict
	}
	return true, nil
}
func (a *aiWorkbenchApplication) advanceGoalImage(c *gin.Context, ctx context.Context, r goalImageRoot, img *fullImageApplication, p imageagent.RunProjection, action, key string) error {
	var v any
	if action == "confirm" {
		v = &goalImageConfirm{}
	} else {
		v = &goalImageApproval{}
	}
	if workbenchJSONLimit(c, v, 2048) != nil {
		return aiworkbench.ErrInvalid
	}
	if same, e := r.sameClaim(ctx, a, action, key, v); e != nil || same {
		return e
	}
	if e := a.checkImageBeforeWrite(ctx, r); e != nil {
		return e
	}
	switch in := v.(type) {
	case *goalImageConfirm:
		q, e := imageagent.PreparedImageSetFromProjection(p)
		if e != nil {
			return e
		}
		if p.Run.Status != imageagent.RunStatusAwaitingPlanApproval || p.Run.ImageAdmission != nil || in.ItemVersion != r.facts.version || in.RunID != p.Run.ID || in.PlanRevision != p.Plan.Revision || in.PlanDigest != q.PlanDigest || in.QuoteDigest != q.QuoteDigest || q.Points <= 0 || q.Images != 1 || p.Plan.Slots[0].Recipe.Quote.UsesProviderUsage() {
			return aiworkbench.ErrProposalStale
		}
		first, e := r.claim(ctx, a, action, key, v)
		if e != nil || !first {
			return e
		}
		if e = a.checkImageBeforeWrite(ctx, r); e != nil {
			return e
		}
		_, e = img.service.ConfirmImagePlan(ctx, imageagent.ConfirmImagePlanInput{RunID: p.Run.ID, ActionID: key, ExpectedRevision: p.Plan.Revision, PlanDigest: q.PlanDigest, QuoteDigest: q.QuoteDigest})
		return e
	case *goalImageApproval:
		expected, command, _, e := r.preview(ctx, img, p)
		if e != nil {
			return e
		}
		if expected != *in || key != expected.ActionID {
			return aiworkbench.ErrProposalStale
		}
		confirmed, yes, e := r.lookup(ctx, a, "confirm")
		if e != nil || !yes || p.Run.ImageAdmission == nil || p.Run.ImageAdmission.Command.ConfirmActionID != confirmed.RequestKey {
			return aiworkbench.ErrProposalStale
		}
		first, e := r.claim(ctx, a, action, key, v)
		if e != nil || !first {
			return e
		}
		if e = a.checkImageBeforeWrite(ctx, r); e != nil {
			return e
		}
		return img.service.ApproveImageSet(ctx, p.Run.ID, p.Plan.Revision, p.ResultDigest, key, command)
	}
	return aiworkbench.ErrInvalid
}
func (a *aiWorkbenchApplication) projectGoalImage(ctx context.Context, r goalImageRoot, img *fullImageApplication, p imageagent.RunProjection, prepare workstore.GoalImageAction) (gin.H, error) {
	confirm, hasConfirm, err := r.lookup(ctx, a, "confirm")
	if err != nil {
		return nil, err
	}
	approval, hasApproval, err := r.lookup(ctx, a, "approve")
	if err != nil {
		return nil, err
	}
	if hasConfirm && (p.Run.ImageAdmission == nil || p.Run.ImageAdmission.Command.ConfirmActionID != confirm.RequestKey) {
		return goalImageUnknown(confirm.RequestKey), nil
	}
	if p.Run.ImageAdmission != nil && !hasConfirm {
		return nil, aiworkbench.ErrProposalStale
	}
	if hasApproval {
		return goalImageUnknown(approval.RequestKey), nil
	}
	switch p.Run.Status {
	case imageagent.RunStatusAwaitingPlanApproval:
		if hasConfirm {
			return gin.H{"state": "processing"}, nil
		}
		q, e := imageagent.PreparedImageSetFromProjection(p)
		if e != nil {
			return nil, e
		}
		slot := p.Plan.Slots[0].Recipe
		if q.Images != 1 || q.Points <= 0 || slot.Quote.UsesProviderUsage() {
			return goalImageBlocked("该渠道未提供可核验的费用上限，本次不会执行。"), nil
		}
		return gin.H{"state": "quote", "requestKey": prepare.RequestKey, "quote": gin.H{"runId": p.Run.ID, "planRevision": p.Plan.Revision, "planDigest": q.PlanDigest, "quoteDigest": q.QuoteDigest, "maxPoints": q.Points, "unit": "ai-micropoint-v1", "providerLabel": strings.TrimSpace(slot.Quote.Provider + " " + slot.Quote.Model), "images": 1}}, nil
	case imageagent.RunStatusAwaitingFinalApproval:
		if !hasConfirm {
			return nil, aiworkbench.ErrProposalStale
		}
		proof, _, url, e := r.preview(ctx, img, p)
		if e != nil {
			return nil, e
		}
		return gin.H{"state": "review", "review": struct {
			goalImageApproval
			URL string `json:"url"`
		}{proof, url}}, nil
	case imageagent.RunStatusFailed, imageagent.RunStatusCancelled, imageagent.RunStatusBlocked:
		return goalImageBlocked("原图片任务已停止，未采用主图，不会重新扣费。"), nil
	case imageagent.RunStatusCompleted:
		return goalImageBlocked("图片任务已结束，但当前商品仍没有已采用的主图。"), nil
	default:
		return gin.H{"state": "processing"}, nil
	}
}
