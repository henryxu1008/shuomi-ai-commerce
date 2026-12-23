package httpapi

import (
	"context"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type messageListingAdopted struct {
	messageListingChoice
	Field          string `json:"field"`
	ReviewID       string `json:"reviewId"`
	ProductVersion uint64 `json:"productVersion,string"`
	PublicationID  string `json:"publicationId"`
}

type messageListingOrigin struct {
	proposal aiworkbench.ExecutionProposal
	choice   *messageListingChoice
	adopted  *messageListingAdopted
}

// Read the same origin for the message projection and the first binding. A
// bound receipt is resolved separately; losing candidate eligibility does not
// remove it. No model or listing action occurs in this resolver.
func (a *aiWorkbenchApplication) messageListingOrigins(ctx context.Context, scope aiworkbench.Scope, chat aiworkbench.Conversation, ids []string) (map[string]messageListingOrigin, error) {
	id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || !messageListingConversation(chat) {
		return nil, aiworkbench.ErrNotFound
	}
	proposals, err := a.store.MessageListingProposals(ctx, scope, chat.ID, ids)
	if err != nil {
		return nil, err
	}
	result := make(map[string]messageListingOrigin)
	var replies []string
	var descriptions []aiworkbench.ExecutionProposal
	for _, p := range proposals {
		switch {
		case p.ContentSelection.TitleOnly():
			if title := a.messageListingTitleHint(ctx, scope, id, p); title != nil {
				result[p.SourceUserMessageID] = messageListingOrigin{proposal: p, choice: title}
			}
		case p.ContentSelection.DescriptionOnly() && p.ContextKind == "own_product" && p.Kind == aiworkbench.ContentTaskKind:
			descriptions = append(descriptions, p)
			replies = append(replies, p.AssistantMessageID)
		}
	}
	if len(replies) == 0 || chat.Archived || chat.BusinessScope.StoreID != "" || chat.BusinessScope.ProjectID != "" || chat.BusinessScope.TrialQuoteOnly ||
		a.agent == nil {
		return result, nil
	}
	if grant := a.agent.confirmedChatVerification(); grant != nil && grant.ConversationID == chat.ID {
		return result, nil
	}
	if _, project, err := a.store.ProjectStepForConversation(ctx, scope, chat.ID); err != nil || project {
		return result, nil
	}
	links := a.chatReviewLinksForAssistantIDs(ctx, scope, chat.ID, replies)
	owner := collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: id.EffectiveMemberID}
	for _, p := range descriptions {
		candidates := links[p.AssistantMessageID]
		if len(candidates) != 1 {
			continue
		}
		if adopted := a.currentMessageListingDescription(ctx, owner, p, candidates[0]); adopted != nil {
			result[p.SourceUserMessageID] = messageListingOrigin{proposal: p, choice: &adopted.messageListingChoice, adopted: adopted}
		}
	}
	return result, nil
}

// chatReviewedSummary already proves the parent command, task binding, member,
// typed review and Apply. Match that proof to Listing's replay of the exact
// current Catalog patch chain; item ID and version alone are not provenance.
func (a *aiWorkbenchApplication) currentMessageListingDescription(ctx context.Context, owner collection.Scope, p aiworkbench.ExecutionProposal, link chatContentResult) *messageListingAdopted {
	s := link.Summary
	if !link.Ordinary || s == nil || s.VersionChange == nil || s.ReviewState != "applied" || !s.Parameters.DescriptionOnly() ||
		link.AssistantMessageID != p.AssistantMessageID || link.ProposalID != p.ID || link.ReviewID == "" || link.TaskID == "" {
		return nil
	}
	v := s.VersionChange
	subject := p.Selection()
	if subject == nil || v.Before != subject.Subject || v.After.Kind != "own_product" || v.After.ID != p.OperationID {
		return nil
	}
	item, err := a.messageListings.items.ReadItem(ctx, p.OperationID)
	reader, ok := a.messageListings.supply.Products.(listingapp.EffectiveProductReader)
	if !ok || err != nil || item.Item.ID != p.OperationID || item.Item.ArchivedAt != nil || item.Item.Source.Kind != "own" || item.Item.Source.ProductKey != p.ProductKey {
		return nil
	}
	original := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: owner.OrganizationID, ProductKey: p.ProductKey}, Version: item.Item.Source.Version, PublicationID: item.Item.Source.PublicationID, Snapshot: item.Product}
	adopted, err := reader.AdoptedContent(ctx, owner, original)
	if err != nil || !matchesMessageListingApply(adopted, link.ReviewID, v.After) {
		return nil
	}
	return &messageListingAdopted{messageListingChoice: messageListingChoice{ItemID: item.Item.ID, ProposalID: p.ID, TaskID: link.TaskID}, Field: "description", ReviewID: link.ReviewID, ProductVersion: adopted.Version, PublicationID: adopted.PublicationID}
}

// A second Review for the same item and numeric version is not this Review.
func matchesMessageListingApply(head *listingapp.AdoptedSourceContent, reviewID string, after aiworkbench.Subject) bool {
	return head != nil && head.ApplyReceiptID != "" && head.ApplyReceiptID == reviewID &&
		head.PublicationID != "" && head.PublicationID == after.PublicationID &&
		head.Version != 0 && strconv.FormatUint(head.Version, 10) == after.CatalogVersion
}
