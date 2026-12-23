package httpapi

import (
	"context"
	"fmt"
	"slices"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

type goalImageConfirm struct {
	ItemVersion  uint64 `json:"itemVersion"`
	RunID        string `json:"runId"`
	PlanRevision int64  `json:"planRevision"`
	PlanDigest   string `json:"planDigest"`
	QuoteDigest  string `json:"quoteDigest"`
}
type goalImageApproval struct {
	ItemVersion     uint64                   `json:"itemVersion"`
	RunID           string                   `json:"runId"`
	PlanRevision    int64                    `json:"planRevision"`
	ResultDigest    string                   `json:"resultDigest"`
	AssetID         string                   `json:"assetId"`
	SlotID          string                   `json:"slotId"`
	Attempt         int                      `json:"attempt"`
	ActionID        string                   `json:"actionId"`
	ExpectedHead    asset.ImageInventoryHead `json:"expectedHead"`
	SelectionDigest string                   `json:"selectionDigest"`
}

func goalImageChoices(inv asset.ImageSetInventory, pick asset.ImageSetChoice) ([]asset.ImageSetChoice, error) {
	picks := []asset.ImageSetChoice{pick}
	next := 2
	for _, v := range inv.Assets {
		if x := v.Presentation; x != nil && x.Group == "carousel" && x.Color == "" && x.VariantID == "" && x.Order+2 > next {
			next = x.Order + 2
		}
	}
	for _, prior := range inv.Assets {
		if prior.Role == asset.RoleMain || prior.ID == "" || inv.ApprovalActionID == "" || len(picks) >= asset.MaxApprovedImages {
			return nil, aiworkbench.ErrProposalStale
		}
		pos := asset.ImagePresentation{Group: "carousel", Order: next}
		if prior.Presentation != nil {
			pos = *prior.Presentation
			if pos.Group == "carousel" && pos.VariantID == "" && pos.Color == "" {
				pos.Order++
			}
		} else {
			next++
		}
		picks = append(picks, asset.ImageSetChoice{Kind: "approved", AssetID: prior.ID, ApprovalActionID: inv.ApprovalActionID, Presentation: pos, OfficialPlacement: prior.OfficialPlacement})
	}
	return picks, nil
}
func (r goalImageRoot) preview(ctx context.Context, img *fullImageApplication, p imageagent.RunProjection) (goalImageApproval, asset.ImageSetCommand, string, error) {
	var proof goalImageApproval
	var command asset.ImageSetCommand
	if p.Run.Status != imageagent.RunStatusAwaitingFinalApproval || len(p.Slots) != 1 || p.PendingCommand != nil || p.ResultDigest == "" || len(p.RecoverableEffects) > 0 {
		return proof, command, "", aiworkbench.ErrProposalStale
	}
	slot := p.Slots[0]
	if slot.Slot.ID != p.Plan.Slots[0].ID || slot.Attempt < 1 || len(slot.Candidates) != 1 || slot.Slot.Status != imageagent.SlotStatusAccepted {
		return proof, command, "", aiworkbench.ErrProposalStale
	}
	candidate := slot.Candidates[0]
	url, err := acquisitionImagePublishedURL(p, slot.Slot, slot.Attempt, candidate, 0, img.publicURLs, img.trial)
	if err != nil || url == "" {
		return proof, command, "", aiworkbench.ErrUnavailable
	}
	sc := asset.InventoryScope{TenantID: r.scope.OrganizationID, ProductKey: r.facts.item.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: r.facts.version}
	inv, err := img.inventories.ReadImageSetInventory(ctx, sc)
	if err != nil || inv.Scope != sc {
		return proof, command, "", aiworkbench.ErrUnavailable
	}
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("chat-goal-main-approval:%s:%s:%s:%d:%s:%s:%s", r.message, p.Run.ID, p.ResultDigest, slot.Attempt, candidate.AssetID, inv.Head.ActionID, inv.Head.PayloadHash))).String()
	pick := asset.ImageSetChoice{Kind: "generated", RunID: p.Run.ID, PlanRevision: p.Plan.Revision, ResultDigest: p.ResultDigest, SlotID: slot.Slot.ID, Attempt: slot.Attempt, AssetID: candidate.AssetID, Presentation: asset.ImagePresentation{Group: "carousel", Order: 1}}
	choices, err := goalImageChoices(inv, pick)
	if err != nil {
		return proof, command, "", err
	}
	command, err = fullImageSelection(p, fullImageSelectionBody{ActionID: id, PlanRevision: p.Plan.Revision, ResultDigest: p.ResultDigest, ExpectedHead: inv.Head, Choices: choices})
	if err != nil {
		return proof, command, "", err
	}
	preview, err := img.selections.Preview(ctx, command)
	if err != nil {
		return proof, command, "", err
	}
	// The human sees the publishable asset the business owner just verified, not an
	// unrelated preview thumbnail. The same digest binds all retained assets.
	matched := false
	for _, x := range preview.Assets {
		if x.Role == asset.RoleMain && x.PlanRevision == p.Plan.Revision && x.RunID == p.Run.ID && x.SlotID == slot.Slot.ID && x.Attempt == slot.Attempt && x.GenerationEvidence != nil && x.GenerationEvidence.ArtifactHash != "" && x.GenerationEvidence.ArtifactHash == candidate.DurableAsset.SHA256 && x.GenerationEvidence.SettlementProofDigest != "" && x.URL == url {
			matched = true
		}
	}
	if !matched || len(preview.Assets) != len(choices) || preview.Head != inv.Head || preview.Digest == "" {
		return proof, command, "", aiworkbench.ErrProposalStale
	}
	command.SelectionDigest = preview.Digest
	proof = goalImageApproval{r.facts.version, p.Run.ID, p.Plan.Revision, p.ResultDigest, candidate.AssetID, slot.Slot.ID, slot.Attempt, id, inv.Head, preview.Digest}
	return proof, command, url, nil
}

func (r goalImageRoot) approvedReply(ctx context.Context, img *fullImageApplication, in goalImageApproval) (gin.H, error) {
	// "That approval succeeded" is stronger than "some approved main now exists".
	if in.ItemVersion != r.facts.version {
		return nil, aiworkbench.ErrProposalStale
	}
	commit, e := img.approvals.ReadApprovalCommit(ctx, r.scope.OrganizationID, in.ActionID)
	if e != nil {
		return nil, e
	}
	if commit.TenantID != r.scope.OrganizationID || commit.ActionID != in.ActionID || commit.ProductKey != r.facts.item.Item.Source.ProductKey || commit.TargetPlatform != "product" || commit.SourceSnapshotVersion != in.ItemVersion || commit.ImageSet == nil || commit.ImageSet.ExpectedHead != in.ExpectedHead || commit.ImageSet.Digest != in.SelectionDigest ||
		!slices.Contains(commit.ImageSet.Results, asset.ImageSetResultBinding{RunID: in.RunID, PlanRevision: in.PlanRevision, ResultDigest: in.ResultDigest}) {
		return nil, aiworkbench.ErrProposalStale
	}
	inv, e := img.inventories.ReadImageSetInventory(ctx, asset.InventoryScope{TenantID: commit.TenantID, ProductKey: commit.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: in.ItemVersion})
	if e != nil {
		return nil, e
	}
	if inv.ApprovalActionID != in.ActionID {
		return nil, aiworkbench.ErrProposalStale
	}
	// The asset owner mints a fresh approved ID; do not compare it to the candidate ID.
	p, e := img.runs().Get(ctx, in.RunID)
	if e != nil {
		return nil, e
	}
	if len(p.Slots) != 1 || len(p.Slots[0].Candidates) != 1 || p.Slots[0].Slot.ID != in.SlotID || p.Slots[0].Attempt != in.Attempt || p.Plan.Revision != in.PlanRevision || p.Slots[0].Candidates[0].AssetID != in.AssetID || p.Run.TenantID != r.scope.OrganizationID || p.Run.UserID != r.scope.ActorID || p.Run.MemberID != r.owner.MemberID || p.Plan.Set == nil || p.Plan.Set.Source.OperationID != commit.ImageSet.Source.ItemID {
		return nil, aiworkbench.ErrProposalStale
	}
	candidate := p.Slots[0].Candidates[0]
	url, e := acquisitionImagePublishedURL(p, p.Slots[0].Slot, in.Attempt, candidate, 0, img.publicURLs, img.trial)
	if e != nil || url == "" {
		return nil, aiworkbench.ErrProposalStale
	}
	for _, im := range inv.Assets {
		if im.Role == asset.RoleMain && im.URL == url && im.RunID == in.RunID && im.PlanRevision == in.PlanRevision && im.SlotID == in.SlotID && im.Attempt == in.Attempt && im.GenerationEvidence != nil && im.GenerationEvidence.ArtifactHash != "" && im.GenerationEvidence.ArtifactHash == candidate.DurableAsset.SHA256 {
			return gin.H{"state": "approved"}, nil
		}
	}
	return nil, aiworkbench.ErrProposalStale
}
