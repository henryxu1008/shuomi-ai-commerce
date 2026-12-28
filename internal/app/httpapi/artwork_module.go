package httpapi

import (
	"context"
	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"net/http"
	"slices"
	"strconv"
	"time"
)

const artworkAgentBase = "/api/v1/workbench/pod-artwork"

func (m fullImageModule) artworkRoutes() []httproute.Descriptor {
	result := []httproute.Descriptor{}
	for _, a := range []struct{ method, path, action string }{
		{http.MethodGet, "/model-options", "model-options"}, {http.MethodPost, "/start", "start"}, {http.MethodGet, "/by-key/:context_id/:request_id", "by-key"}, {http.MethodGet, "/runs/:run_id", "read"},
		{http.MethodPost, "/runs/:run_id/save", "save"},
		{http.MethodPost, "/runs/:run_id/recover", "recover"}, {http.MethodPost, "/runs/:run_id/resume", "resume"},
		{http.MethodPost, "/runs/:run_id/cancel", "cancel"},
	} {
		a := a
		permission := authz.PermissionImageAgentWrite
		if a.method == http.MethodGet {
			permission = authz.PermissionImageAgentRead
		}
		result = append(result, httproute.Descriptor{Method: a.method, Path: artworkAgentBase + a.path, Module: m.Name(), Permission: permission, AuthPolicy: httproute.AuthPolicyVerifiedIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, RequestTimeout: 30 * time.Second, Handler: func(c *gin.Context) { m.handleArtwork(c, a.action) }})
	}
	return result
}

type artworkPrepareBody struct {
	Route                *imageagent.ImageRouteSelection `json:"route,omitempty"`
	Theme                string                          `json:"theme"`
	Requirements         string                          `json:"requirements"`
	ContextID            string                          `json:"contextId"`
	ExpectedModeRevision string                          `json:"expectedModeRevision"`
	Template             *agentconfig.TemplateRef        `json:"template,omitempty"`
}
type artworkCommandBody struct {
	PlanRevision int64  `json:"planRevision"`
	ResultDigest string `json:"resultDigest,omitempty"`
	SlotID       string `json:"slotId,omitempty"`
	Attempt      int    `json:"attempt,omitempty"`
}

func validateArtworkHTTPRun(org, actor, member, runID string, p imageagent.RunProjection) error {
	if org == "" || actor == "" || member == "" || p.Run.ID != runID || p.Run.TenantID != org || p.Run.UserID != actor || p.Run.MemberID != member || p.Run.ScopeProtocol != imageagent.OrganizationScopeProtocol || imageagent.ValidateArtworkPlan(p.Plan) != nil {
		return imageagent.ErrRunNotFound
	}
	return nil
}
func (a *fullImageApplication) artworkAllowed(org string) bool {
	return a != nil && org != "" && (a.restrictedOrganization == "" && a.artworkOrganization == "" ||
		a.restrictedOrganization == org && a.artworkOrganization == org)
}
func (a *fullImageApplication) restrictedArtworkReady(allowed []string) bool {
	return a != nil && a.restrictedOrganization != "" && slices.Contains(allowed, a.restrictedOrganization) && a.artworkAllowed(a.restrictedOrganization) &&
		a.artwork != nil && !a.executionDisabled && a.service != nil && a.quotes != nil
}

// Return only references already visible to this actor. Never send provider
// configuration to the client, and never replace an unavailable override.
func (a *fullImageApplication) artworkModelView(ctx context.Context, org string, rows []imageagent.ImageGenerationOption, defaultAvailable bool) (gin.H, error) {
	out := gin.H{"options": rows, "defaultAvailable": defaultAvailable}
	if a.artworkModels == nil {
		return out, nil
	}
	var eligible []d.ModelOption
	for _, o := range rows {
		if o.Route == nil || !o.Route.Valid() || o.Ability != "generation" {
			continue
		}
		source := "platform"
		if o.UnitVersion == agentconfig.ProviderImageUsageUnit && o.Points == 0 {
			source = "enterprise"
		}
		eligible = append(eligible, d.ModelOption{Reference: d.ModelBindingReference{ID: o.Route.BindingID, Version: o.Route.RevisionID}, Source: source, Model: o.Model, Ready: true})
	}
	row, err := a.artworkModels.GenerationChoice(ctx, org, eligible)
	if err != nil {
		return nil, err
	}
	out["defaultAvailable"] = false
	if row.ArtworkNeedsConfirmation {
		out["selectionSource"] = "unavailable"
		return out, nil
	}
	if row.Current == nil {
		return out, nil
	}
	if !row.Current.Ready {
		out["selectionSource"] = "unavailable"
	} else {
		out["selected"] = imageagent.ImageRouteSelection{BindingID: row.Current.Reference.ID, RevisionID: row.Current.Reference.Version}
		out["selectionSource"] = "enterprise"
	}
	return out, nil
}

func (m fullImageModule) handleArtwork(c *gin.Context, action string) {
	a := m.application
	id, ok := authidentity.AuthenticatedIdentityFromContext(c.Request.Context())
	if !ok || id.TenantID != id.EffectiveOrganizationID || id.EffectiveMemberID == "" {
		writeFullImageError(c, imageagent.ErrIdentityRequired, false)
		return
	}
	if a != nil && !a.artworkAllowed(id.TenantID) {
		writeFullImageError(c, imageagent.ErrIdentityRequired, false)
		return
	}
	if a == nil || a.runs() == nil || !a.executionDisabled && a.artwork == nil || m.bind == nil {
		writeFullImageError(c, imageagent.ErrCommandBlocked, false)
		return
	}
	if a.executionDisabled && c.Request.Method != http.MethodGet {
		writeFullImageError(c, imageagent.ErrCommandBlocked, false)
		return
	}
	if c.Request.URL.RawQuery != "" {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	ctx, err := m.bind(c.Request.Context(), c.GetHeader("Authorization"))
	if err != nil {
		writeFullImageError(c, err, false)
		return
	}
	if action == "model-options" {
		if !emptyAcquisitionImageBody(c) {
			return
		}
		reader, ok := a.quotes.(imageagent.ImageGenerationOptionsReader)
		if !ok || a.executionDisabled || !a.gate.AllowTenantStart(ctx, id.TenantID) {
			writeFullImageError(c, imageagent.ErrCommandBlocked, false)
			return
		}
		exec := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: id.TenantID, UserID: id.UserID, MemberID: id.EffectiveMemberID}
		options, e := reader.ReadImageGenerationOptions(ctx, exec)
		if e != nil {
			writeFullImageError(c, e, false)
			return
		}
		rows := []imageagent.ImageGenerationOption{}
		defaultAvailable := false
		for _, o := range options {
			if o.Route == nil && o.Ability == "" {
				defaultAvailable = true
			}
			if o.Ability == "generation" && o.Route != nil && o.Route.Valid() {
				rows = append(rows, o)
			}
		}
		c.Header("Cache-Control", "no-store")
		view, e := a.artworkModelView(ctx, id.TenantID, rows, defaultAvailable)
		if e != nil {
			writeFullImageError(c, imageagent.ErrCommandBlocked, false)
			return
		}
		c.JSON(http.StatusOK, view)
		return
	}
	var p imageagent.RunProjection
	mutation := c.Request.Method != http.MethodGet
	key := c.GetHeader("Idempotency-Key")
	if mutation && !acquisitionHTTPUUID(key) {
		writeFullImageError(c, imageagent.ErrValidation, false)
		return
	}
	if action == "by-key" {
		if !emptyAcquisitionImageBody(c) {
			return
		}
		var prepared imageagent.PreparedArtwork
		prepared, err = a.runs().GetPreparedArtworkByKey(ctx, c.Param("context_id"), c.Param("request_id"))
		p = prepared.Projection
	} else if action == "start" {
		var body artworkPrepareBody
		err = readFullImageJSON(c.Request, &body)
		if err == nil && !acquisitionHTTPUUID(body.ContextID) {
			err = imageagent.ErrValidation
		}
		if err == nil {
			p, err = a.service.StartArtwork(ctx, imageagent.PrepareArtworkInput{Route: body.Route, RequestID: key, ContextID: body.ContextID, Theme: body.Theme, Requirements: body.Requirements, ExpectedModeRevision: body.ExpectedModeRevision, Template: body.Template})
		}
	} else {
		runID := c.Param("run_id")
		if !acquisitionHTTPUUID(runID) {
			writeFullImageError(c, imageagent.ErrValidation, false)
			return
		}
		var prepared imageagent.PreparedArtwork
		prepared, err = a.runs().GetPreparedArtwork(ctx, runID)
		p = prepared.Projection
		if err == nil {
			err = validateArtworkHTTPRun(id.TenantID, id.UserID, id.EffectiveMemberID, runID, p)
		}
		if err == nil {
			if !mutation {
				if !emptyAcquisitionImageBody(c) {
					return
				}
			} else {
				var body artworkCommandBody
				err = readFullImageJSON(c.Request, &body)
				if err == nil {
					err = validateArtworkCommandBody(action, body)
				}
				if err == nil && body.PlanRevision != p.Plan.Revision {
					err = imageagent.ErrRevisionConflict
				}
				if err == nil {
					switch action {
					case "save":
						if body.SlotID != "" || body.Attempt != 0 {
							err = imageagent.ErrValidation
							break
						}
						err = a.service.AdoptArtwork(ctx, runID, body.PlanRevision, body.ResultDigest, key)
					case "recover":
						err = a.service.RecoverEffect(ctx, runID, body.SlotID, body.Attempt, body.PlanRevision, key)
					case "resume":
						err = resumeArtworkSave(ctx, p, key, a.service.Resume)
					case "cancel":
						err = a.service.Cancel(ctx, runID, body.PlanRevision, key)
					default:
						err = imageagent.ErrValidation
					}
				}
				if err == nil {
					prepared, err = a.runs().GetPreparedArtwork(ctx, runID)
					p = prepared.Projection
				}
			}
		}
	}
	if err != nil {
		writeFullImageError(c, err, mutation)
		return
	}
	response, err := a.artworkResponse(ctx, p)
	if err != nil {
		writeFullImageError(c, err, mutation)
		return
	}
	c.JSON(http.StatusOK, response)
}

func resumeArtworkSave(ctx context.Context, p imageagent.RunProjection, key string, resume func(context.Context, string, string) (imageagent.CommandAcknowledgement, error)) error {
	pending := p.PendingCommand
	if pending == nil || pending.Kind != "approve_results" || pending.PlanRevision != p.Plan.Revision ||
		pending.ActionID != key || imageagent.ValidateActionID(key) != nil {
		return imageagent.ErrCommandBlocked
	}
	_, err := resume(ctx, p.Run.ID, key)
	return err
}

func (a *fullImageApplication) artworkResponse(ctx context.Context, p imageagent.RunProjection) (gin.H, error) {
	digest, err := imageagent.ArtworkPlanDigest(p.Plan)
	if err != nil || a.configuration == nil {
		return nil, imageagent.ErrCommandBlocked
	}
	art := p.Plan.Artwork
	snapshot, err := a.configuration.LoadArtworkConfiguration(ctx, agent.Scope{OrganizationID: p.Run.TenantID, ActorID: p.Run.UserID}, art.Configuration)
	if err != nil {
		return nil, err
	}
	if snapshot.RunID != p.Run.ID || snapshot.MemberID != p.Run.MemberID || snapshot.ContextID != p.Run.BusinessTaskID || snapshot.ModeSnapshotRef != art.ModeSnapshotRef {
		return nil, imageagent.ErrRevisionConflict
	}
	frozen, err := a.configuration.LoadModeSnapshot(ctx, agent.ExecutionIdentity{OrganizationID: p.Run.TenantID, ActorID: p.Run.UserID, MemberID: p.Run.MemberID}, art.ModeSnapshotRef)
	if err != nil {
		return nil, err
	}
	mode, modeErr := a.configuration.CheckArtworkExecutionMode(ctx, agent.ExecutionIdentity{OrganizationID: p.Run.TenantID, ActorID: p.Run.UserID, MemberID: p.Run.MemberID}, art.Configuration, art.ModeSnapshotRef)
	allowed := !a.executionDisabled && modeErr == nil && mode.Mode != agent.ModeReadOnly
	candidates := []gin.H{}
	settled := int64(0)
	for _, slot := range p.Slots {
		if slot.Closure != nil {
			settled += slot.Closure.Points
		}
		for i, candidate := range slot.Candidates {
			if candidate.Artwork == nil {
				return nil, imageagent.ErrRevisionConflict
			}
			url, e := acquisitionImagePublishedURL(p, slot.Slot, slot.Attempt, candidate, i, a.publicURLs, a.trial)
			if e != nil {
				return nil, e
			}
			candidates = append(candidates, gin.H{"assetId": candidate.AssetID, "url": url, "width": candidate.Width, "height": candidate.Height, "hash": candidate.DurableAsset.SHA256})
		}
	}
	result, closedErr := imageagent.ArtworkResultDigest(p.Plan, p.Slots, p.RecoverableEffects)
	saved := any(nil)
	if p.Run.Status == imageagent.RunStatusCompleted {
		reader, ok := a.artwork.(imageagent.ArtworkReceiptReader)
		if !ok {
			return nil, imageagent.ErrCommandBlocked
		}
		receipt, e := reader.ReadArtworkReceipt(ctx, imageagent.ExecutionIdentity{ScopeProtocol: p.Run.ScopeProtocol, TenantID: p.Run.TenantID, UserID: p.Run.UserID, MemberID: p.Run.MemberID, RunID: p.Run.ID, BusinessTaskID: p.Run.BusinessTaskID})
		if e != nil {
			return nil, e
		}
		saved = gin.H{"operationId": receipt.OperationID, "batchId": receipt.BatchID, "itemId": receipt.ItemID, "productKey": receipt.ProductKey, "publicationId": receipt.PublicationID, "sourceVersion": strconv.FormatUint(receipt.SourceVersion, 10), "artifactHash": receipt.ArtifactHash}
	}
	var block, pending any
	if p.Run.Block != nil {
		block = gin.H{"Code": p.Run.Block.Code, "SlotID": p.Run.Block.SlotID}
	}
	if p.PendingCommand != nil {
		pending = gin.H{"ActionID": p.PendingCommand.ActionID, "Kind": p.PendingCommand.Kind, "Phase": p.PendingCommand.Phase, "PlanRevision": p.PendingCommand.PlanRevision}
	}
	confirmation := ""
	if p.Run.ImageAdmission != nil {
		confirmation = p.Run.ImageAdmission.Command.ConfirmActionID
	}
	unit := "ai-micropoint-v1"
	if art.Quote.UsesProviderUsage() {
		if settled != 0 || art.MaxPoints != 0 {
			return nil, imageagent.ErrCommandBlocked
		}
		unit = agentconfig.ProviderImageUsageUnit
	}
	return gin.H{"referencePriceVersion": art.Quote.Billing.OfficialTariff.ReferencePriceVersion(), "runId": p.Run.ID, "requestKey": p.Run.IdempotencyKey, "contextId": p.Run.BusinessTaskID, "theme": art.Theme, "requirements": art.Requirements, "status": p.Run.Status, "planRevision": p.Plan.Revision, "planDigest": digest, "quoteDigest": art.QuoteDigest, "unitVersion": unit, "points": strconv.FormatInt(art.MaxPoints, 10), "settledPoints": strconv.FormatInt(settled, 10), "candidates": candidates, "resultDigest": p.ResultDigest, "confirmationActionId": confirmation, "generationAdmitted": p.Run.ImageAdmission != nil, "generationAllowed": allowed, "saveAvailable": allowed && p.PendingCommand == nil && closedErr == nil && result == p.ResultDigest && p.Run.Status == imageagent.RunStatusAwaitingFinalApproval, "saved": saved, "mode": frozen.Mode, "modeRevision": frozen.Revision, "template": snapshot.Template, "block": block, "pendingCommand": pending, "recoverableEffects": p.RecoverableEffects}, nil
}

func validateArtworkCommandBody(action string, b artworkCommandBody) error {
	if b.PlanRevision <= 0 {
		return imageagent.ErrValidation
	}
	switch action {
	case "save":
		if !agentconfig.ImageDigest(b.ResultDigest) || b.SlotID != "" || b.Attempt != 0 {
			return imageagent.ErrValidation
		}
	case "recover":
		if b.SlotID != "artwork" || b.Attempt <= 0 || b.ResultDigest != "" {
			return imageagent.ErrValidation
		}
	case "resume", "cancel":
		if b.SlotID != "" || b.Attempt != 0 || b.ResultDigest != "" {
			return imageagent.ErrValidation
		}
	default:
		return imageagent.ErrValidation
	}
	return nil
}
