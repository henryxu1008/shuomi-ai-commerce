package httpapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	wb "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// A receipt is not a task card. Do not inherit actions, deep links, raw
// output, model input, or permission to reopen a historical conversation.
type shopTitleReceipt struct {
	TaskID    string    `json:"taskId"`
	CreatedAt time.Time `json:"createdAt"`
	Status    string    `json:"status"`
}

func shopTitleStatus(view wb.TaskProjection) string {
	switch view.Reason {
	case "START_NOT_CLAIMED":
		return "not_started"
	case "AGENT_RESULT_NOT_REVIEWABLE":
		return "not_reviewable"
	case "AGENT_INTERRUPTED":
		return "paused"
	case "AGENT_INTERRUPTED_DEADLINE_EXPIRED":
		return "expired"
	case "EXECUTION_OUTCOME_UNKNOWN":
		return "unknown"
	case "HUMAN_REVIEW_REQUIRED", "pending":
		return "pending_review"
	case "accepted", "applied", "rejected":
		return view.Reason
	}
	if view.State == wb.TaskRunning {
		return "running"
	}
	return "stopped"
}

func shopTitleChoice(raw string) (*wb.StoreChoiceInput, error) {
	q, err := url.ParseQuery(raw)
	if err != nil || len(q) != 3 || len(q["storeId"]) != 1 || len(q["scopeConfirmation"]) != 1 || len(q["connectionVersion"]) != 1 {
		return nil, wb.ErrInvalid
	}
	v, err := strconv.ParseUint(q.Get("connectionVersion"), 10, 53)
	if err != nil || v == 0 || strconv.FormatUint(v, 10) != q.Get("connectionVersion") {
		return nil, wb.ErrInvalid
	}
	choice := &wb.StoreChoiceInput{Kind: "store", StoreID: q.Get("storeId"), ScopeConfirmation: q.Get("scopeConfirmation"), ConnectionVersion: v}
	if _, err := hex.DecodeString(choice.ScopeConfirmation); err != nil || !acquisitionHTTPUUID(choice.StoreID) || strings.ToLower(choice.ScopeConfirmation) != choice.ScopeConfirmation || !choice.Valid() {
		return nil, wb.ErrInvalid
	}
	return choice, nil
}

func shopReadError(err error) error {
	if errors.Is(err, wb.ErrNotFound) || errors.Is(err, wb.ErrProposalStale) || errors.Is(err, wb.ErrInvalid) ||
		errors.Is(err, collection.ErrForbidden) || errors.Is(err, collection.ErrNotFound) || errors.Is(err, agent.ErrConflict) || errors.Is(err, agent.ErrInvalid) {
		return wb.ErrNotFound
	}
	return wb.ErrUnavailable
}

func (a *aiWorkbenchApplication) checkReceiptChat(ctx context.Context, owner wb.Scope, member, id string) (context.Context, error) {
	fresh, c, current, err := a.checkGeneralConversation(ctx, owner, id, authz.PermissionWorkbenchChatRead, false)
	if err != nil {
		return nil, shopReadError(err)
	}
	grant := a.agent.confirmedChatVerification()
	if current != member || c.BusinessScope.TrialQuoteOnly || grant != nil && grant.ConversationID == id {
		return nil, wb.ErrNotFound
	}
	controlled, err := a.isContentVerificationSuccessor(fresh, owner, id)
	if err != nil {
		return nil, shopReadError(err)
	}
	if controlled {
		return nil, wb.ErrNotFound
	}
	return fresh, nil
}

func (a *aiWorkbenchApplication) receiptShop(ctx context.Context, owner wb.Scope, member, anchor string, choice *wb.StoreChoiceInput) (wb.SelectedStoreScope, error) {
	var none wb.SelectedStoreScope
	fresh, err := a.scopeIdentity(ctx, owner, authz.PermissionWorkbenchTaskRead)
	if err != nil {
		return none, shopReadError(err)
	}
	fresh, err = a.checkReceiptChat(fresh, owner, member, anchor)
	if err != nil {
		return none, err
	}
	fresh, err = a.scopeIdentity(fresh, owner, authz.PermissionWorkbenchCollectionRead)
	if err != nil {
		return none, shopReadError(err)
	}
	fresh, err = a.scopeIdentity(fresh, owner, authz.PermissionWorkbenchStoreRead)
	if err != nil {
		return none, shopReadError(err)
	}
	selected, err := a.scopes.reader.FreezeStoreChoice(fresh, owner, choice)
	if err != nil {
		return none, shopReadError(err)
	}
	if selected == nil || selected.Store == nil || selected.Store.Platform != "shopify" {
		return none, wb.ErrNotFound
	}
	return *selected.Store, nil
}

// ObservedAt is a read time, not an identity. The store owner advances
// StoreVersion on replacement even where the underlying service does not.
func sameTitleShop(a, b wb.SelectedStoreScope) bool {
	return a.StoreID == b.StoreID && a.Platform == b.Platform && a.StoreVersion == b.StoreVersion && a.ConnectionVersion == b.ConnectionVersion
}

func directShopTitleOrigin(task wb.BusinessTask, p wb.ExecutionProposal, cmd wb.PlanningCommand, req agent.Request, member string) bool {
	return task.Kind == wb.ContentTaskKind && task.ScheduledOccurrenceID == "" && taskChatOrigin(task, p) != nil &&
		task.WorkbenchContextRef.Valid() && task.WorkbenchContextRef == p.WorkbenchContextRef &&
		req.WorkbenchContextRef == p.WorkbenchContextRef && task.ConfigurationSnapshotRef == req.ConfigurationSnapshotRef &&
		req.Binding.ContextKind == p.ContextKind && req.Binding.ContextID == p.OperationID && req.Binding.ProductKey == p.ProductKey &&
		req.Binding.CatalogVersion == p.CatalogVersion && req.Binding.PublicationID == p.PublicationID && req.Binding.TargetPlatform == p.TargetPlatform &&
		req.GoalSummary == p.GoalSummary && p.AgentID == task.AgentID && p.AgentVersion == task.AgentVersion &&
		task.ContextSnapshotRef == req.ContextSnapshotRef && req.ContextSnapshotRef.Absent() &&
		task.ExecutionRequestKey == req.Key && req.ManualReviewOnly && req.ScheduledSource.Absent() &&
		p.Kind == wb.ContentTaskKind && p.ContextKind == "own_product" && p.ContentSelection.TitleOnly() &&
		p.MatchesRequest(req) && cmd.DirectContentAccepted() && cmd.MatchesDirectContentProposal(p) &&
		cmd.MemberID == member && cmd.FrozenScope != nil && cmd.FrozenScope.Scope.Kind == "general" && !cmd.FrozenScope.Scope.TrialQuoteOnly &&
		cmd.FrozenScope.StoreChoice != nil && cmd.FrozenScope.StoreChoice.Kind == "store" && cmd.FrozenScope.StoreChoice.Store != nil && cmd.WorkScope.RevisionTaskID == "" &&
		cmd.WorkScope.PlainReply == "" && cmd.WorkScope.DirectContentVersion == wb.DirectContentVersion &&
		cmd.WorkScope.HistoryStartSequence == cmd.SourceSequence &&
		cmd.FrozenScope.StoreChoice.Matches(cmd.WorkScope.StoreChoice)
}

type shopReceiptProof struct {
	receipt shopTitleReceipt
	source  agent.WorkbenchContextRef
	binding agent.Binding
}

// Reauthorize the exact historical product revision, never today's head.
// These receipts only admit the direct, single-turn title contract: the
// qualifying command's frozen shop and product binding are its dependencies,
// not products or stores from preceding turns. The original send, confirm and
// ordinary Chat history retain their existing broader authorization.
func (a *aiWorkbenchApplication) checkReceiptSource(ctx context.Context, owner wb.Scope, member string, shop wb.SelectedStoreScope, proof shopReceiptProof) error {
	fresh, err := a.checkReceiptChat(ctx, owner, member, proof.source.ConversationID)
	if err != nil {
		return err
	}
	i, ok := authidentity.AuthenticatedIdentityFromContext(fresh)
	if !ok || i.EffectiveMemberID != member {
		return wb.ErrNotFound
	}
	frozen, err := a.authorizedFrozenScope(fresh, owner, proof.source, true)
	if err != nil {
		return shopReadError(err)
	}
	if frozen.StoreChoice == nil || frozen.StoreChoice.Store == nil || !sameTitleShop(shop, *frozen.StoreChoice.Store) {
		return wb.ErrNotFound
	}
	if err := a.agent.workbenchAuthorizeBinding(fresh, i, proof.binding); err != nil {
		return shopReadError(err)
	}
	return nil
}

func (a *aiWorkbenchApplication) originalShopTitle(ctx context.Context, owner wb.Scope, member string, shop wb.SelectedStoreScope, id string) (shopReceiptProof, error) {
	var none shopReceiptProof
	task, err := a.store.ReadTask(ctx, owner, id)
	if err != nil {
		return none, shopReadError(err)
	}
	if task.Scope != owner || task.ID != id || !task.WorkbenchContextRef.Valid() || task.WorkbenchContextRef.ConversationID != task.ConversationID {
		return none, wb.ErrNotFound
	}
	orig, err := a.store.ReadTaskByExecution(ctx, owner, task.ExecutionRequestKey)
	if err != nil {
		return none, shopReadError(err)
	}
	if orig.ID != id || orig.WorkbenchContextRef != task.WorkbenchContextRef ||
		orig.ExecutionRequestDigest != task.ExecutionRequestDigest || orig.ConversationID != task.ConversationID ||
		orig.ProposalID != task.ProposalID || orig.ProposalDigest != task.ProposalDigest || orig.SourceMessageID != task.SourceMessageID {
		return none, wb.ErrNotFound
	}
	p, err := a.store.GetProposal(ctx, owner, orig.ProposalID)
	if err != nil {
		return none, shopReadError(err)
	}
	// VisitShopTitleCandidates joins the exact source and following TEXT
	// assistant message. Read the checked command, not the Chat prefix.
	cmd, err := a.store.GetCommand(ctx, owner, orig.WorkbenchContextRef.CommandKey)
	if err != nil {
		return none, shopReadError(err)
	}
	var req agent.Request
	if json.Unmarshal(orig.ExecutionRequest, &req) != nil || !directShopTitleOrigin(orig, p, cmd, req, member) ||
		cmd.FrozenScope.Digest() != orig.WorkbenchContextRef.Digest || !sameTitleShop(shop, *cmd.FrozenScope.StoreChoice.Store) {
		return none, wb.ErrNotFound
	}
	seq, err := a.store.AssistantSequence(ctx, owner, p.ConversationID, p.AssistantMessageID)
	if err != nil {
		return none, shopReadError(err)
	}
	if seq != p.SourceSequence+1 {
		return none, wb.ErrNotFound
	}
	field, err := a.store.ClaimedListingCopyProposal(ctx, owner, orig.WorkbenchContextRef, p.ID, p.Digest, req.Key)
	if err != nil {
		return none, shopReadError(err)
	}
	if field != nil {
		return none, wb.ErrNotFound
	}
	proof := shopReceiptProof{source: orig.WorkbenchContextRef, binding: req.Binding}
	if err = a.checkReceiptSource(ctx, owner, member, shop, proof); err != nil {
		return none, err
	}
	scope := agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}
	cfg, err := a.agent.configuration.LoadSnapshot(ctx, scope, req.ConfigurationSnapshotRef)
	if err != nil {
		return none, shopReadError(err)
	}
	model, err := aicapability.DecodeTextProfileSnapshot(p.ExecutionModelProfile)
	if err != nil || model.Profile != cfg.ExecutionModelProfile || model.Budget != (aicapability.TextBudgetRequest{}) ||
		cfg.Scope != scope || cfg.ID != req.ConfigurationSnapshotRef.ID ||
		cfg.Digest != req.ConfigurationSnapshotRef.Digest || cfg.MemberID != member ||
		cfg.AgentID != orig.AgentID || cfg.AgentVersion != orig.AgentVersion ||
		cfg.ExecutionModelProfile.IsConfirmedChatVerification() || governed.IsBailianContentVerificationPolicy(cfg.ExecutionModelProfile.AdapterPolicyVersion) || cfg.KnowledgeBaseID != "" ||
		!req.ModeSnapshotRef.Valid() || cfg.Request.ModeSnapshotRef != req.ModeSnapshotRef ||
		cfg.Request.Key != req.Key || cfg.Request.Binding != req.Binding ||
		cfg.Request.PromptVersion != req.PromptVersion || cfg.Request.PolicyVersion != req.PolicyVersion ||
		cfg.Request.WorkbenchContextRef != req.WorkbenchContextRef || cfg.Request.ContentSelection != req.ContentSelection ||
		cfg.Request.SkillVersionRef != req.SkillVersionRef || cfg.Request.GoalSummary != req.GoalSummary {
		return none, wb.ErrNotFound
	}
	mode, err := a.agent.configuration.LoadModeSnapshot(ctx, agent.ExecutionIdentity{
		OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member,
	}, req.ModeSnapshotRef)
	if err != nil {
		return none, shopReadError(err)
	}
	if mode.Ref() != req.ModeSnapshotRef {
		return none, wb.ErrNotFound
	}
	view, err := a.taskProjectionReader().Read(ctx, owner, orig)
	if err != nil {
		return none, wb.ErrUnavailable
	}
	proof.receipt = shopTitleReceipt{TaskID: id, CreatedAt: orig.CreatedAt, Status: shopTitleStatus(view.TaskProjection)}
	return proof, nil
}

func (a *aiWorkbenchApplication) readShopTitleReceipts(c *gin.Context, ctx context.Context, owner wb.Scope) {
	c.Header("Cache-Control", "private, no-store")
	anchor, id := c.Param("conversation_id"), c.Param("task_id")
	headers := c.Request.Header.Values("X-Expected-Member-ID")
	if !a.shopTitleReceipts || !acquisitionHTTPUUID(anchor) || id != "" && !acquisitionHTTPUUID(id) || len(headers) != 1 || headers[0] == "" {
		writeAIWorkbenchError(c, wb.ErrNotFound)
		return
	}
	if len(c.Request.Header.Values("Idempotency-Key")) != 0 || len(c.Request.Header.Values("Content-Encoding")) != 0 || workbenchEmptyBody(c) != nil {
		writeAIWorkbenchError(c, wb.ErrInvalid)
		return
	}
	choice, err := shopTitleChoice(c.Request.URL.RawQuery)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	receipts, err := a.shopTitlePage(ctx, owner, headers[0], anchor, id, choice)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if id != "" {
		if len(receipts) != 1 || receipts[0].TaskID != id {
			writeAIWorkbenchError(c, wb.ErrNotFound)
			return
		}
		workbenchReply(c, http.StatusOK, gin.H{"receipt": receipts[0]})
		return
	}
	workbenchReply(c, http.StatusOK, gin.H{"receipts": receipts})
}

func (a *aiWorkbenchApplication) shopTitlePage(ctx context.Context, owner wb.Scope, member, anchor, id string, choice *wb.StoreChoiceInput) ([]shopTitleReceipt, error) {
	shop, err := a.receiptShop(ctx, owner, member, anchor, choice)
	if err != nil {
		return nil, err
	}
	var proofs []shopReceiptProof
	err = a.store.VisitShopTitleCandidates(ctx, owner, member, shop, id, func(candidate string) (bool, error) {
		proof, err := a.originalShopTitle(ctx, owner, member, shop, candidate)
		if errors.Is(err, wb.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		proofs = append(proofs, proof)
		return len(proofs) == 6, nil
	})
	if err != nil {
		return nil, err
	}

	// These owners are separate. Check the entire visible set again as
	// late as possible; do not claim a cross-database authorization lock.
	result := make([]shopTitleReceipt, 0, len(proofs))
	for _, proof := range proofs {
		if err = a.checkReceiptSource(ctx, owner, member, shop, proof); err != nil {
			return nil, err
		}
		result = append(result, proof.receipt)
	}
	current, err := a.receiptShop(ctx, owner, member, anchor, choice)
	if err != nil {
		return nil, err
	}
	if !sameTitleShop(shop, current) {
		return nil, wb.ErrNotFound
	}
	if ctx.Err() != nil {
		return nil, wb.ErrUnavailable
	}
	return result, nil
}
