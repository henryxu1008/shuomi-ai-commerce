package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

type confirmedChatVerificationKey struct{}

func (a *productAgentApplication) confirmedChatVerification() *qualified.BailianConfirmedChatVerification {
	if a == nil || a.config.PlatformChannels == nil {
		return nil
	}
	return a.config.PlatformChannels.ConfirmedChatVerification
}

func confirmedChatVerificationFrom(ctx context.Context) (qualified.BailianConfirmedChatVerification, bool) {
	grant, ok := ctx.Value(confirmedChatVerificationKey{}).(qualified.BailianConfirmedChatVerification)
	return grant, ok
}

func (a *productAgentApplication) confirmedChatVerificationReserved(conversationID, confirmationKey string) bool {
	grant := a.confirmedChatVerification()
	return grant != nil && (conversationID == grant.ConversationID || confirmationKey == grant.ConfirmationKey)
}

func (a *aiWorkbenchApplication) confirmedChatVerificationMessage(ctx context.Context, owner aiworkbench.Scope, id, key string, input aiworkbench.MessageInput) (context.Context, error) {
	grant := a.agent.confirmedChatVerification()
	if grant == nil || id != grant.ConversationID && key != grant.MessageKey {
		return ctx, nil
	}
	identity, err := a.agent.currentModeIdentity(ctx)
	selection, direct := input.WorkScope().DirectSelection()
	if err != nil || grant.Validate() != nil || !time.Now().Before(grant.ExpiresAt) || identity != grant.Identity ||
		owner.OrganizationID != identity.OrganizationID || owner.ActorID != identity.ActorID ||
		id != grant.ConversationID || key != grant.MessageKey || !input.WantsDirectContent() ||
		!input.ValidSelection() || !direct || !selection.SellingPointsOnly() || input.StoreChoice != nil {
		return ctx, aiworkbench.ErrProposalStale
	}
	// An existing command with this key may be replayed only if it was
	// frozen by this verification. Never hand an older command to Decide.
	command, err := a.store.GetCommand(ctx, owner, key)
	if err == nil {
		proposal, err := a.store.GetProposal(ctx, owner, command.ProposalID)
		if err != nil || !command.MatchesDirectContentProposal(proposal) {
			return ctx, aiworkbench.ErrProposalStale
		}
		snapshot, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
		if err != nil || !snapshot.Profile.IsConfirmedChatVerification() || proposal.ConversationID != id ||
			proposal.SourceSequence != 1 || aicapability.WorkbenchDirectEvidenceDigest(snapshot.Version) != grant.EvidenceDigest {
			return ctx, aiworkbench.ErrProposalStale
		}
	} else if !errors.Is(err, aiworkbench.ErrNotFound) {
		return ctx, err
	}
	return context.WithValue(ctx, confirmedChatVerificationKey{}, *grant), nil
}

func (a *productAgentApplication) authorizeConfirmedChatVerification(ctx context.Context, identity agent.ExecutionIdentity,
	p aiworkbench.ExecutionProposal, key string, snapshot aicapability.TextProfileSnapshot) (context.Context, error) {
	grant := a.confirmedChatVerification()
	if !snapshot.Profile.IsConfirmedChatVerification() {
		if a.confirmedChatVerificationReserved(p.ConversationID, key) {
			return ctx, aiworkbench.ErrProposalStale
		}
		return ctx, nil
	}
	if grant == nil || grant.Validate() != nil || !time.Now().Before(grant.ExpiresAt) || identity != grant.Identity ||
		p.Kind != aiworkbench.ContentTaskKind || p.SourceSequence != 1 || p.ConversationID != grant.ConversationID ||
		p.WorkbenchContextRef.ConversationID != grant.ConversationID || p.WorkbenchContextRef.CommandKey != grant.MessageKey ||
		p.WorkbenchContextRef.Contract != agent.WorkbenchProductTaskContextContract || key != grant.ConfirmationKey ||
		!p.ContentSelection.SellingPointsOnly() || aicapability.WorkbenchDirectEvidenceDigest(snapshot.Version) != grant.EvidenceDigest ||
		snapshot.EstimateApproval == "" || snapshot.MaximumMicropoints <= 0 ||
		snapshot.MaximumMicropoints > grant.MaximumMicropoints || snapshot.FrozenExecutionBudget.PointsRemaining > grant.MaximumMicropoints {
		return ctx, aiworkbench.ErrProposalStale
	}
	return context.WithValue(ctx, confirmedChatVerificationKey{}, *grant), nil
}

func (a *productAgentApplication) confirmedChatVerificationTaskContext(ctx context.Context, scope agent.Scope, request agent.Request, profile aicapability.ModelProfile) (context.Context, error) {
	proposal, snapshot, err := a.frozenContentVerificationProposal(ctx, scope, request, profile)
	if err != nil {
		return ctx, err
	}
	identity, err := a.currentModeIdentity(ctx)
	if err != nil {
		return ctx, err
	}
	return a.authorizeConfirmedChatVerification(ctx, identity, proposal, request.Key, snapshot)
}
