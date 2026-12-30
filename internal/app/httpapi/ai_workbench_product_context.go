package httpapi

import (
	"context"
	"encoding/json"
	"strconv"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
)

func (p *workbenchPlanner) authorizeProductHistory(ctx context.Context, scope aiworkbench.Scope, conversation string, through uint64) error {
	if p == nil || p.workbench == nil || p.agent == nil {
		return aiworkbench.ErrUnavailable
	}
	i, err := p.agent.freshChatIdentity(ctx)
	if err != nil || i.TenantID != scope.OrganizationID || i.UserID != scope.ActorID {
		return aiworkbench.ErrUnavailable
	}
	return p.workbench.authorizeProductHistory(ctx, scope, conversation, through, i)
}

func (a *aiWorkbenchApplication) taskHistoryUnavailable(ctx context.Context, scope aiworkbench.Scope, task aiworkbench.BusinessTask, i authidentity.AuthenticatedIdentity) bool {
	return a.authorizeTaskHistory(ctx, scope, task, i) != nil
}

func (a *aiWorkbenchApplication) authorizeTaskHistory(ctx context.Context, scope aiworkbench.Scope, task aiworkbench.BusinessTask, i authidentity.AuthenticatedIdentity) error {
	if task.Kind != aiworkbench.ContentTaskKind {
		return nil
	}
	if a == nil || a.store == nil || task.Scope != scope || i.TenantID != scope.OrganizationID || i.UserID != scope.ActorID {
		return aiworkbench.ErrNotFound
	}
	var p aiworkbench.ExecutionProposal
	if task.ScheduledOccurrenceID == "" {
		if task.ProposalID == "" || a.store == nil {
			return aiworkbench.ErrNotFound
		}
		var err error
		p, err = a.store.GetProposal(ctx, scope, task.ProposalID)
		if err != nil || p.Digest != task.ProposalDigest || p.ConversationID != task.ConversationID {
			return aiworkbench.ErrNotFound
		}
	} else {
		var request agent.Request
		if json.Unmarshal(task.ExecutionRequest, &request) != nil || !request.ScheduledSource.Valid() ||
			!request.ManualReviewOnly || !request.ValidContentSelection() || request.Key != task.ExecutionRequestKey ||
			request.ScheduledSource.OccurrenceID != task.ScheduledOccurrenceID || request.GoalSummary != task.GoalSummary ||
			request.WorkbenchContextRef != task.WorkbenchContextRef || !request.WorkbenchContextRef.ValidOrAbsent() {
			return aiworkbench.ErrNotFound
		}
		// Future plan settings are mutable. A historical task keeps its original
		// request and (for Chat) command provenance; the existing context reader
		// rechecks that command's history and current permissions. Directly
		// authored schedules have no Chat history; taskView/taskAction still
		// authorize their frozen product binding through the original owner.
		if request.WorkbenchContextRef.Absent() {
			return nil
		}
		if a.agent == nil {
			return aiworkbench.ErrNotFound
		}
		_, err := a.agent.authorizedContentWorkbenchInput(ctx, agent.ExecutionIdentity{
			OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID,
		}, request.WorkbenchContextRef)
		if err != nil {
			return reviewHistoryError(err, aiworkbench.ErrNotFound)
		}
		return nil
	}
	return a.authorizeProposalHistory(ctx, scope, p, i)
}

func (a *aiWorkbenchApplication) authorizeProductHistory(ctx context.Context, scope aiworkbench.Scope, conversation string, through uint64, i authidentity.AuthenticatedIdentity) error {
	if a == nil || a.store == nil || i.TenantID != scope.OrganizationID || i.UserID != scope.ActorID {
		return aiworkbench.ErrUnavailable
	}
	selections, err := a.store.ProductDependencies(ctx, scope, conversation, through)
	if err != nil {
		return err
	}
	if len(selections) != 0 && (a.agent == nil || !a.agent.workbenchKind(aiworkbench.ContentTaskKind)) {
		return aiworkbench.ErrUnavailable
	}
	for _, selection := range selections {
		if _, err := a.agent.workbenchProductSnapshot(ctx, i, selection); err != nil {
			return err
		}
	}
	storeRefs, err := a.store.StoreDependencies(ctx, scope, conversation, through)
	if err != nil {
		return err
	}
	authorizationCtx := ctx
	if !scheduledExecutionContext(ctx) {
		authorizationCtx = authidentity.WithAuthenticatedIdentity(ctx, i)
	}
	for _, ref := range storeRefs {
		if _, err := a.authorizedFrozenScope(authorizationCtx, scope, ref, false); err != nil {
			return err
		}
	}
	return nil
}

// In metadata-only mode there is no product owner from which to obtain live
// authorization. Such a mode must not expose product-derived replies.
func (a *aiWorkbenchApplication) productHistoryUnavailable(ctx context.Context, scope aiworkbench.Scope, conversation string, through uint64) bool {
	if a == nil || a.store == nil {
		return true
	}
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	return !ok || a.authorizeProductHistory(ctx, scope, conversation, through, i) != nil
}

// A directly authored schedule has no originating Chat message. A persisted
// proposal must retain an exact scoped assistant-message association.
func (a *aiWorkbenchApplication) proposalHistoryUnavailable(ctx context.Context, scope aiworkbench.Scope, p aiworkbench.ExecutionProposal, i authidentity.AuthenticatedIdentity) bool {
	return a.authorizeProposalHistory(ctx, scope, p, i) != nil
}

func (a *aiWorkbenchApplication) authorizeProposalHistory(ctx context.Context, scope aiworkbench.Scope, p aiworkbench.ExecutionProposal, i authidentity.AuthenticatedIdentity) error {
	if p.Scope != scope || i.TenantID != scope.OrganizationID || i.UserID != scope.ActorID {
		return aiworkbench.ErrNotFound
	}
	if p.ID == "" && p.ConversationID == "" && p.AssistantMessageID == "" && p.WorkbenchContextRef.Absent() {
		return nil
	}
	if a == nil || a.store == nil || p.ConversationID == "" || p.AssistantMessageID == "" {
		return aiworkbench.ErrNotFound
	}
	seq, err := a.store.AssistantSequence(ctx, scope, p.ConversationID, p.AssistantMessageID)
	if err == nil {
		err = a.authorizeProductHistory(ctx, scope, p.ConversationID, seq, i)
	}
	if err != nil {
		return reviewHistoryError(err, aiworkbench.ErrNotFound)
	}
	return nil
}

func projectWorkbenchProduct(p catalog.ProductSnapshot, fullFacts bool) *einoplanner.ProductContext {
	if fullFacts {
		result := &einoplanner.ProductContext{Title: p.Title, Description: p.PlainDescription()}
		for _, variant := range p.Variants {
			row := einoplanner.ProductVariant{SKU: variant.SKU}
			for _, attribute := range variant.Attributes {
				row.Attributes = append(row.Attributes, einoplanner.ProductAttribute{Name: attribute.Name, Value: attribute.Value})
			}
			result.Variants = append(result.Variants, row)
		}
		return result
	}
	result := &einoplanner.ProductContext{}
	cut := func(s string, n int) string {
		if len(s) <= n {
			return s
		}
		result.Truncated = true
		s = s[:n]
		for !utf8.ValidString(s) && len(s) > 0 {
			s = s[:len(s)-1]
		}
		return s
	}
	result.Title = cut(p.Title, 512)
	result.Description = cut(p.PlainDescription(), 4096)
	for i, point := range p.SellingPoints {
		if i == 5 {
			result.Truncated = true
			break
		}
		result.SellingPoints = append(result.SellingPoints, cut(point, 512))
	}
	return result
}

// workbenchProductSnapshot resolves the exact historical selection through the
// original owner's authorization. It never substitutes the current version.
func (a *productAgentApplication) workbenchProductSnapshot(ctx context.Context, i authidentity.AuthenticatedIdentity, s *aiworkbench.TaskSelection) (catalog.ProductSnapshot, error) {
	if s == nil || !s.Valid() {
		return catalog.ProductSnapshot{}, aiworkbench.ErrInvalid
	}
	if s.Subject.Kind == "own_product" {
		source, err := a.ownSource(ctx, i, s.Subject.ID, &ownSourceSelection{CatalogVersion: s.Subject.CatalogVersion, PublicationID: s.Subject.PublicationID})
		if err != nil {
			return catalog.ProductSnapshot{}, err
		}
		return source.Effective.Snapshot, nil
	}
	original, err := a.acquisitionSnapshot(ctx, i, s.Subject.ID)
	if err != nil || a.snapshots == nil {
		return catalog.ProductSnapshot{}, reviewHistoryError(err, aiworkbench.ErrUnavailable)
	}
	v, err := strconv.ParseUint(s.Subject.CatalogVersion, 10, 63)
	if err != nil {
		return catalog.ProductSnapshot{}, aiworkbench.ErrInvalid
	}
	published, err := a.snapshots.GetSnapshot(ctx, original.Identity, v)
	if err != nil || published.PublicationID != s.Subject.PublicationID || published.Version != v || published.Identity != original.Identity {
		return catalog.ProductSnapshot{}, aiworkbench.ErrProposalStale
	}
	b := acquisitionBinding(s.Subject.ID, "product", published)
	if err = a.authorizeAcquisitionBinding(ctx, i, b); err != nil {
		return catalog.ProductSnapshot{}, err
	}
	return published.Snapshot, nil
}
