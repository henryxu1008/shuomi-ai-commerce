package httpapi

import (
	"context"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
)

// Read-only selection preview delegates identity and current effective version
// to the original subject owner. The browser cannot choose a product key.
func (a *aiWorkbenchApplication) readTaskSubject(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	if a.agent == nil || !a.agent.workbenchKind(aiworkbench.ContentTaskKind) {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	kind, id := c.Param("context_kind"), c.Param("context_id")
	q, queryErr := url.ParseQuery(c.Request.URL.RawQuery)
	conversation := q.Get("conversationId")
	if queryErr != nil || !acquisitionHTTPUUID(id) || (kind != "own_product" && kind != "acquisition") || c.Request.URL.RawQuery != "" &&
		(kind != "own_product" || len(q) != 1 || len(q["conversationId"]) != 1 || !acquisitionHTTPUUID(conversation)) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	i, err := a.agent.freshIdentity(ctx)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	var b agent.Binding
	reply := gin.H{}
	if kind == "own_product" {
		source, e := a.agent.ownSource(ctx, i, id, nil)
		b, err = source.Binding, e
		if e == nil {
			reply["contentFacts"] = ownSubjectContentFacts(source.Effective.Snapshot)
		}
	} else {
		b, err = a.agent.currentAcquisitionBinding(ctx, i, id, "product")
	}
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if conversation != "" {
		state, _, err := a.currentProductGapWork(ctx, scope, conversation, i.EffectiveMemberID, b)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		reply["gapWorkState"] = state
	}
	current, err := a.agent.freshIdentity(ctx)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if kind == "own_product" && current.EffectiveMemberID != i.EffectiveMemberID {
		writeAIWorkbenchError(c, agentconfig.ErrForbidden)
		return
	}
	reply["subject"] = aiworkbench.Subject{Kind: b.ContextKind, ID: b.ContextID, CatalogVersion: b.CatalogVersion, PublicationID: b.PublicationID}
	reply["productKey"] = b.ProductKey
	workbenchReply(c, 200, reply)
}

// Only existence and count cross the subject boundary; this does not certify
// locale, review status, listing eligibility, or even require any model.
type subjectContentFacts struct {
	TitlePresent       bool `json:"titlePresent"`
	DescriptionPresent bool `json:"descriptionPresent"`
	SellingPointCount  int  `json:"sellingPointCount"`
}

func ownSubjectContentFacts(s catalog.ProductSnapshot) subjectContentFacts {
	points := 0
	for _, text := range s.SellingPoints {
		if strings.TrimSpace(text) != "" {
			points++
		}
	}
	return subjectContentFacts{TitlePresent: strings.TrimSpace(s.Title) != "", DescriptionPresent: strings.TrimSpace(s.PlainDescription()) != "", SellingPointCount: points}
}

func (a *productAgentApplication) workbenchKind(kind string) bool {
	if a == nil {
		return false
	}
	if kind == aiworkbench.ContentTaskKind {
		return a.definition.ID == agentconfig.ContentAgentID && !a.config.ContentTitleOnly
	}
	return kind == aiworkbench.TitleTaskKind && a.definition.ID == "product.title.agent"
}

// New intent always selects the current effective head. Reading a receipt uses
// the original owner's historical authorization instead of this selector.
func (a *productAgentApplication) workbenchSelectionBinding(ctx context.Context, i authidentity.AuthenticatedIdentity, w aiworkbench.WorkScope) (agent.Binding, error) {
	if w.TaskSelection == nil {
		if !a.workbenchKind(aiworkbench.TitleTaskKind) {
			return agent.Binding{}, aiworkbench.ErrUnavailable
		}
		return a.bindingForIdentity(ctx, i, w.OperationID, w.TargetPlatform)
	}
	s := w.TaskSelection
	if w.OperationID != "" || w.TargetPlatform != "" || !s.Valid() || !a.workbenchKind(s.Capability) {
		return agent.Binding{}, aiworkbench.ErrInvalid
	}
	var b agent.Binding
	var err error
	switch s.Subject.Kind {
	case "own_product":
		source, e := a.ownSource(ctx, i, s.Subject.ID, nil)
		b, err = source.Binding, e
	case "acquisition":
		b, err = a.currentAcquisitionBinding(ctx, i, s.Subject.ID, "product")
	default:
		return b, aiworkbench.ErrInvalid
	}
	if err != nil {
		return b, err
	}
	if b.ContextKind != s.Subject.Kind || b.ContextID != s.Subject.ID || b.CatalogVersion != s.Subject.CatalogVersion || b.PublicationID != s.Subject.PublicationID {
		return agent.Binding{}, aiworkbench.ErrProposalStale
	}
	return b, nil
}
func (a *productAgentApplication) workbenchProposalBinding(ctx context.Context, i authidentity.AuthenticatedIdentity, p aiworkbench.ExecutionProposal) (agent.Binding, error) {
	w := aiworkbench.WorkScope{OperationID: p.OperationID, TargetPlatform: p.TargetPlatform}
	if p.Kind == aiworkbench.ContentTaskKind {
		w = aiworkbench.WorkScope{TaskSelection: p.Selection()}
	}
	return a.workbenchSelectionBinding(ctx, i, w)
}
func (a *productAgentApplication) workbenchCurrentBinding(ctx context.Context, i authidentity.AuthenticatedIdentity, b agent.Binding) (agent.Binding, error) {
	if a.definition.ID != agentconfig.ContentAgentID {
		return a.bindingForIdentity(ctx, i, b.ContextID, b.TargetPlatform)
	}
	var current agent.Binding
	var err error
	if b.ContextKind == "own_product" {
		source, e := a.ownSource(ctx, i, b.ContextID, nil)
		current, err = source.Binding, e
	} else if b.ContextKind == "acquisition" {
		current, err = a.currentAcquisitionBinding(ctx, i, b.ContextID, b.TargetPlatform)
	} else {
		return current, agent.ErrInvalid
	}
	return current, err
}
func (a *productAgentApplication) workbenchAuthorizeBinding(ctx context.Context, i authidentity.AuthenticatedIdentity, b agent.Binding) error {
	if b.ContextKind == "own_product" {
		return a.authorizeOwnBinding(ctx, i, b)
	}
	if b.ContextKind == "acquisition" {
		return a.authorizeAcquisitionBinding(ctx, i, b)
	}
	return agent.ErrInvalid
}
