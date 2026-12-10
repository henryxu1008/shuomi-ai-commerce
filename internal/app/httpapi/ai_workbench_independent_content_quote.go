package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

type independentContentQuoteContext struct{}

func (a *aiWorkbenchApplication) independentContentQuote() *qualified.BailianIndependentContentQuote {
	if a.agent == nil || a.agent.config.PlatformChannels == nil {
		return nil
	}
	return a.agent.config.PlatformChannels.IndependentContentQuote
}

func (a *aiWorkbenchApplication) independentQuoteIdentity(ctx context.Context, owner aiworkbench.Scope) (*qualified.BailianIndependentContentQuote, error) {
	quote := a.independentContentQuote()
	if !quote.CurrentAt(time.Now()) || quote.OrganizationID != owner.OrganizationID || quote.ActorID != owner.ActorID {
		return nil, aiworkbench.ErrProposalStale
	}
	identity, err := a.agent.freshChatIdentity(ctx)
	if err != nil || identity.TenantID != owner.OrganizationID || identity.UserID != owner.ActorID ||
		identity.EffectiveMemberID != quote.MemberID {
		return nil, aiworkbench.ErrProposalStale
	}
	if err := a.agent.checkWorkbenchDefaultContentMode(ctx, owner, quote.MemberID); err != nil {
		return nil, aiworkbench.ErrProposalStale
	}
	return quote, nil
}

func (a *aiWorkbenchApplication) markIndependentQuoteCreation(ctx context.Context, owner aiworkbench.Scope, key string, input aiworkbench.CreateInput, scope *aiworkbench.BusinessScope) error {
	quote := a.independentContentQuote()
	if quote == nil || key != quote.CreateKey {
		return nil
	}
	if _, err := a.independentQuoteIdentity(ctx, owner); err != nil {
		return err
	}
	if scope.Kind != "general" || input.Favorite || input.MemberID != quote.MemberID {
		return aiworkbench.ErrProposalStale
	}
	scope.TrialQuoteOnly = true
	return nil
}

func (a *aiWorkbenchApplication) independentQuoteConversation(ctx context.Context, owner aiworkbench.Scope, id string) (bool, error) {
	c, err := a.store.Get(ctx, owner, id)
	if err != nil {
		return false, err
	}
	return c.BusinessScope != nil && c.BusinessScope.TrialQuoteOnly, nil
}

func (a *aiWorkbenchApplication) admitIndependentQuoteMessage(ctx context.Context, owner aiworkbench.Scope, conversation, key string, input aiworkbench.MessageInput) (context.Context, error) {
	quote, err := a.independentQuoteIdentity(ctx, owner)
	if err != nil || key != quote.MessageKey || !independentQuoteMessageMatches(quote, input) {
		return ctx, aiworkbench.ErrProposalStale
	}
	general := aiworkbench.ScopeSelection{Kind: "general"}
	_, confirmation, err := a.scopes.reader.Preview(ctx, owner, general)
	if err != nil {
		return ctx, err
	}
	original, found, err := a.store.ReplayCreate(ctx, owner, quote.CreateKey, aiworkbench.CreateInput{
		Selection: &general, ScopeConfirmation: confirmation, MemberID: quote.MemberID,
	})
	if err != nil || !found || original.ID != conversation || original.BusinessScope == nil ||
		!original.BusinessScope.TrialQuoteOnly || original.Archived {
		return ctx, aiworkbench.ErrProposalStale
	}
	return context.WithValue(ctx, independentContentQuoteContext{}, quote), nil
}

func independentQuoteMessageMatches(quote *qualified.BailianIndependentContentQuote, in aiworkbench.MessageInput) bool {
	selection, selected := in.WorkScope().DirectSelection()
	if !selected || !in.WantsDirectContent() || !in.ValidSelection() || selection != quote.Selection || in.StoreChoice != nil ||
		in.RecentProductHistory != nil || in.UseRecentProjectHistory || in.BudgetVersion != "" {
		return false
	}
	subject := in.TaskSelection.Subject
	digest := sha256.Sum256([]byte(in.Content))
	return hex.EncodeToString(digest[:]) == quote.MessageDigest && subject.Kind == "own_product" &&
		subject.ID == quote.ItemID && subject.CatalogVersion == quote.ProductVersion && subject.PublicationID == quote.PublicationID
}

func independentQuoteBindingMatches(quote *qualified.BailianIndependentContentQuote, identity authidentity.AuthenticatedIdentity, binding agent.Binding) bool {
	return quote.OrganizationID == identity.TenantID && quote.ActorID == identity.UserID &&
		quote.MemberID == identity.EffectiveMemberID && binding.ContextKind == "own_product" &&
		binding.ContextID == quote.ItemID && binding.ProductKey == quote.ProductKey && binding.CatalogVersion == quote.ProductVersion &&
		binding.PublicationID == quote.PublicationID && binding.TargetPlatform == "product"
}

type independentSendRouteKey struct{}

type independentSendRoute struct {
	organization string
	confirmation qualified.BailianIndependentContentConfirmation
	base         aicapability.ModelProfile
	capacity     aicapability.TextCapacityEvidence
}

func (a *aiWorkbenchApplication) independentContentQuoteReady(ctx context.Context, p aiworkbench.ExecutionProposal, frozen aicapability.TextProfileSnapshot) bool {
	_, _, err := a.independentContentQuoteRoute(ctx, p, frozen)
	return err == nil
}

func (a *aiWorkbenchApplication) independentContentQuoteRoute(ctx context.Context, p aiworkbench.ExecutionProposal, frozen aicapability.TextProfileSnapshot) (aicapability.ModelProfile, aicapability.TextCapacityEvidence, error) {
	var emptyProfile aicapability.ModelProfile
	var emptyCapacity aicapability.TextCapacityEvidence
	quote, err := a.independentQuoteIdentity(ctx, p.Scope)
	if err != nil || p.SourceSequence != 1 || p.WorkbenchContextRef.CommandKey != quote.MessageKey ||
		p.CatalogVersion != quote.ProductVersion || p.ProductKey != quote.ProductKey || p.OperationID != quote.ItemID ||
		p.PublicationID != quote.PublicationID || p.ContentSelection != quote.Selection || frozen.MaximumMicropoints <= 0 {
		return emptyProfile, emptyCapacity, aiworkbench.ErrProposalStale
	}
	history, command, err := a.store.HistoryForCommand(ctx, p.Scope, quote.MessageKey)
	if err != nil || !command.MatchesDirectContentProposal(p) || command.MemberID != quote.MemberID ||
		len(history) != 1 || history[0].Author != aiworkbench.AuthorUser || history[0].Sequence != 1 {
		return emptyProfile, emptyCapacity, aiworkbench.ErrProposalStale
	}
	digest := sha256.Sum256([]byte(history[0].Content))
	if hex.EncodeToString(digest[:]) != quote.MessageDigest {
		return emptyProfile, emptyCapacity, aiworkbench.ErrProposalStale
	}
	profile, capacity, err := a.agent.directContentRoute(context.WithValue(ctx, independentSendRouteKey{}, false), p.Scope.OrganizationID)
	if err != nil {
		return emptyProfile, emptyCapacity, aiworkbench.ErrProposalStale
	}
	current, err := a.agent.config.PlatformChannels.PreviewIndependentBailianContent(ctx, profile, capacity)
	if err != nil || current.Profile != frozen.Profile || current.Capacity != frozen.Capacity {
		return emptyProfile, emptyCapacity, aiworkbench.ErrProposalStale
	}
	return profile, capacity, nil
}

func (a *aiWorkbenchApplication) independentConfirmation(ctx context.Context, p aiworkbench.ExecutionProposal, model aicapability.TextProfileSnapshot) (independentSendRoute, error) {
	quote := a.independentContentQuote()
	if quote == nil {
		return independentSendRoute{}, aiworkbench.ErrProposalStale
	}
	grant := a.agent.config.PlatformChannels.IndependentContentConfirmation
	if grant == nil || grant.Validate(quote) != nil || grant.ConversationID != p.ConversationID ||
		grant.ProposalID != p.ID || grant.ProposalDigest != p.Digest || grant.ApprovalDigest != model.EstimateApproval ||
		grant.MaximumMicropoints != model.MaximumMicropoints || model.FrozenExecutionBudget.ModelCallsRemaining != 1 {
		return independentSendRoute{}, aiworkbench.ErrProposalStale
	}
	conversation, err := a.store.Get(ctx, p.Scope, p.ConversationID)
	if err != nil || conversation.Archived || conversation.BusinessScope == nil || !conversation.BusinessScope.TrialQuoteOnly {
		return independentSendRoute{}, aiworkbench.ErrProposalStale
	}
	base, capacity, err := a.independentContentQuoteRoute(ctx, p, model)
	if err != nil {
		return independentSendRoute{}, err
	}
	return independentSendRoute{organization: p.Scope.OrganizationID, confirmation: *grant, base: base, capacity: capacity}, nil
}

func (a *aiWorkbenchApplication) authorizeIndependentSend(ctx context.Context, p aiworkbench.ExecutionProposal, key string, model aicapability.TextProfileSnapshot) (context.Context, error) {
	admitted, ok := ctx.Value(independentSendRouteKey{}).(independentSendRoute)
	if !ok || key != admitted.confirmation.ConfirmationKey {
		return ctx, aiworkbench.ErrProposalStale
	}
	current, err := a.independentConfirmation(ctx, p, model)
	if err != nil || current != admitted {
		return ctx, aiworkbench.ErrProposalStale
	}
	return ctx, nil
}

// The browser can start or reopen the one configured quote without receiving
// its internal command keys. Both facts use the normal Workbench commands.
func (a *aiWorkbenchApplication) prepareIndependentQuote(ctx context.Context, owner aiworkbench.Scope) (aiworkbench.Conversation, bool, error) {
	quote, err := a.independentQuoteIdentity(ctx, owner)
	if err != nil {
		return aiworkbench.Conversation{}, false, err
	}
	general := aiworkbench.ScopeSelection{Kind: "general"}
	view, confirmation, err := a.scopes.reader.Preview(ctx, owner, general)
	if err != nil {
		return aiworkbench.Conversation{}, false, err
	}
	create := aiworkbench.CreateInput{Selection: &general, ScopeConfirmation: confirmation, MemberID: quote.MemberID}
	if err = a.markIndependentQuoteCreation(ctx, owner, quote.CreateKey, create, &view.Scope); err != nil {
		return aiworkbench.Conversation{}, false, err
	}
	count := quote.Selection.SellingPointsCount
	input := aiworkbench.MessageInput{
		Content: quote.Message, PrepareProductContent: true,
		TaskSelection: &aiworkbench.TaskSelection{
			Capability: aiworkbench.ContentTaskKind, Parameters: quote.Selection.WithoutExecutionConstraints(),
			Subject: aiworkbench.Subject{Kind: "own_product", ID: quote.ItemID, CatalogVersion: quote.ProductVersion, PublicationID: quote.PublicationID},
		},
	}
	if count > 0 {
		input.RequestedSellingPointsCount = &count
	}
	if quote.ConfirmedSellingPointEvidence != nil {
		if original, found, err := a.store.ReplayCreate(ctx, owner, quote.CreateKey, create); err != nil {
			return aiworkbench.Conversation{}, false, err
		} else if found {
			if original.BusinessScope == nil || !original.BusinessScope.TrialQuoteOnly || original.Archived ||
				a.store.ConversationMember(ctx, owner, original.ID, quote.MemberID) != nil {
				return aiworkbench.Conversation{}, false, aiworkbench.ErrProposalStale
			}
			command, exists, err := a.store.ReplayCommand(ctx, owner, original.ID, quote.MessageKey, input)
			if err != nil {
				return aiworkbench.Conversation{}, false, err
			}
			if exists {
				if !command.DirectContentAccepted() || command.SourceSequence != 1 || command.MemberID != quote.MemberID {
					return aiworkbench.Conversation{}, false, aiworkbench.ErrProposalStale
				}
				return original, true, nil
			}
		}
		if err := a.checkIndependentSellingPointEvidence(ctx, quote, input); err != nil {
			return aiworkbench.Conversation{}, false, err
		}
	}
	c, replay, err := a.store.CreateScoped(ctx, owner, quote.CreateKey, create, &view.Scope, nil)
	if err != nil {
		return c, replay, err
	}
	if c.BusinessScope == nil || !c.BusinessScope.TrialQuoteOnly || c.Archived {
		return aiworkbench.Conversation{}, false, aiworkbench.ErrProposalStale
	}
	ctx, err = a.admitIndependentQuoteMessage(ctx, owner, c.ID, quote.MessageKey, input)
	if err != nil {
		return aiworkbench.Conversation{}, false, err
	}
	command, err := a.service.Message(ctx, owner, c.ID, quote.MessageKey, input)
	if err != nil {
		return aiworkbench.Conversation{}, false, err
	}
	if !command.DirectContentAccepted() || command.SourceSequence != 1 || command.MemberID != quote.MemberID {
		return aiworkbench.Conversation{}, false, aiworkbench.ErrProposalStale
	}
	current, err := a.store.Get(ctx, owner, c.ID)
	return current, replay, err
}

func (a *aiWorkbenchApplication) checkIndependentSellingPointEvidence(ctx context.Context, quote *qualified.BailianIndependentContentQuote, input aiworkbench.MessageInput) error {
	identity, err := a.agent.freshChatIdentity(ctx)
	if err != nil {
		return err
	}
	binding, err := a.agent.workbenchSelectionBinding(ctx, identity, input.WorkScope())
	if err != nil {
		return err
	}
	if !independentQuoteBindingMatches(quote, identity, binding) {
		return aiworkbench.ErrProposalStale
	}
	actor := agent.ExecutionIdentity{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}
	evidence, err := a.agent.workbenchCanonicalText(ctx, actor, binding)
	if err != nil {
		return err
	}
	_, err = quote.ConfirmedSellingPointEvidence.Project(evidence, binding, quote.ConfirmedAttributes, quote.Selection.SellingPointsCount)
	return err
}
