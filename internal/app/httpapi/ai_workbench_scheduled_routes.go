package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"net/http"
	"strconv"
	"time"
)

const workbenchScheduleBase = "/api/v1/workbench/schedules"

func aiWorkbenchScheduleRoutes(a *aiWorkbenchApplication) []httproute.Descriptor {
	var routes []httproute.Descriptor
	for _, spec := range []struct{ method, path, action, permission string }{
		{http.MethodGet, workbenchScheduleBase + "/availability", "availability", authz.PermissionWorkbenchTaskRead},
		{http.MethodGet, workbenchScheduleBase, "list", authz.PermissionWorkbenchTaskRead},
		{http.MethodPost, workbenchScheduleBase + "/receipt", "receipt", authz.PermissionWorkbenchTaskRead},
		{http.MethodPost, workbenchScheduleBase + "/quote", "quote", authz.PermissionWorkbenchAgentUse},
		{http.MethodPost, workbenchScheduleBase, "create", authz.PermissionWorkbenchAgentUse},
		{http.MethodGet, workbenchScheduleBase + "/:schedule_id", "read", authz.PermissionWorkbenchTaskRead},
		{http.MethodGet, workbenchScheduleBase + "/:schedule_id/occurrences", "history", authz.PermissionWorkbenchTaskRead},
		{http.MethodPatch, workbenchScheduleBase + "/:schedule_id", "edit", authz.PermissionWorkbenchAgentUse},
		{http.MethodPost, workbenchScheduleBase + "/:schedule_id/pause", "pause", authz.PermissionWorkbenchAgentUse},
		{http.MethodPost, workbenchScheduleBase + "/:schedule_id/resume", "resume", authz.PermissionWorkbenchAgentUse},
		{http.MethodPost, workbenchScheduleBase + "/:schedule_id/close", "close", authz.PermissionWorkbenchAgentUse},
		{http.MethodPost, workbenchScheduleBase + "/:schedule_id/delete", "delete", authz.PermissionWorkbenchAgentUse},
	} {
		spec := spec
		routes = append(routes, httproute.Descriptor{Method: spec.method, Path: spec.path, Module: "ai-workbench", Permission: spec.permission, AuthPolicy: httproute.AuthPolicyVerifiedIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, RequestTimeout: 30 * time.Second, Handler: func(c *gin.Context) {
			if a == nil {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			ctx, owner, err := a.bind(c, spec.permission)
			if err != nil {
				writeAIWorkbenchError(c, err)
				return
			}
			if c.Request.Method == http.MethodGet && workbenchEmptyBody(c) != nil {
				writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
				return
			}
			if spec.action == "availability" {
				if c.Request.URL.RawQuery != "" {
					writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
					return
				}
				content := a.schedules != nil && a.contentSchedulesEnabled()
				enabled := content || a.dailyReportReady()
				workbenchReply(c, 200, gin.H{"enabled": enabled, "ready": enabled && a.schedules.Ready(), "contentEnabled": content, "storeDailyReportEnabled": a.dailyReportReady()})
				return
			}
			if spec.action == "receipt" {
				a.readScheduledReceipt(c, ctx, owner)
				return
			}
			if a.schedules == nil {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			if spec.action == "list" {
				a.listScheduled(c, ctx, owner)
				return
			}
			if spec.action == "quote" || spec.action == "create" {
				if spec.action == "quote" && !a.schedules.Ready() {
					writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
					return
				}
				if c.Request.URL.RawQuery != "" {
					writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
					return
				}
				var input scheduledInput
				if err = workbenchJSON(c, &input); err != nil {
					writeAIWorkbenchError(c, err)
					return
				}
				if spec.action == "quote" {
					quote, _, _, err := a.quoteScheduled(ctx, owner, input)
					if err != nil {
						writeAIWorkbenchError(c, err)
						return
					}
					workbenchReply(c, 200, quote)
					return
				}
				a.createScheduled(c, ctx, owner, input)
				return
			}
			id := c.Param("schedule_id")
			if !acquisitionHTTPUUID(id) {
				writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
				return
			}
			plan, err := a.store.ReadScheduledPlan(ctx, owner, id)
			if err != nil {
				writeAIWorkbenchError(c, err)
				return
			}
			if spec.action == "history" {
				a.scheduledHistory(c, ctx, owner, id)
				return
			}
			if c.Request.URL.RawQuery != "" {
				writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
				return
			}
			if spec.action == "read" {
				workbenchReply(c, 200, gin.H{"plan": a.scheduledView(ctx, plan)})
				return
			}
			a.changeScheduled(c, ctx, owner, plan, spec.action)
		}})
	}
	return routes
}

type scheduledControlInput struct {
	Changes          *scheduledChanges         `json:"changes,omitempty"`
	ExpectedRevision string                    `json:"expectedRevision"`
	Rule             *aiworkbench.ScheduleRule `json:"rule,omitempty"`
	Confirmation     string                    `json:"confirmation,omitempty"`
}

func (body scheduledControlInput) receiptIdentity(action string) (int64, string, error) {
	revision, err := strconv.ParseInt(body.ExpectedRevision, 10, 63)
	if err != nil || revision < 1 || strconv.FormatInt(revision, 10) != body.ExpectedRevision || (action == "edit") != (body.Rule != nil) || action != "edit" && (body.Confirmation != "" || body.Changes != nil) {
		return 0, "", aiworkbench.ErrInvalid
	}
	commandConfirmation := body.Confirmation
	if body.Changes != nil {
		commandConfirmation = scheduledHash(body)
	}
	return revision, commandConfirmation, nil
}

func scheduledCreateID(owner aiworkbench.Scope, key string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("workbench-scheduled-plan\x1f"+owner.OrganizationID+"\x1f"+owner.ActorID+"\x1f"+key)).String()
}

// Read the exact immutable command receipt. Unlike a save replay this must not
// refresh registration, dispatch work or create a rejection for a missing key.
// As for a quote, send the private plan inputs in the body, never in the URL.
func (a *aiWorkbenchApplication) readScheduledReceipt(c *gin.Context, ctx context.Context, owner aiworkbench.Scope) {
	var query struct {
		Action  string                 `json:"action"`
		PlanID  string                 `json:"planId,omitempty"`
		Create  *scheduledInput        `json:"create,omitempty"`
		Control *scheduledControlInput `json:"control,omitempty"`
	}
	key, err := workbenchKey(c)
	if err != nil || c.Request.URL.RawQuery != "" || workbenchJSONLimit(c, &query, (16<<10)+256) != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	var plan aiworkbench.ScheduledPlan
	var found bool
	switch query.Action {
	case "create":
		if query.Create == nil || query.Control != nil || query.PlanID != "" || query.Create.ScheduleID != "" || query.Create.ExpectedRevision != "" {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
		plan, found, err = a.store.ReadScheduledCreateReceipt(ctx, owner, scheduledCreateID(owner, key), key, scheduledHash(*query.Create))
	case "edit", "pause", "resume", "close", "delete":
		if query.Control == nil || query.Create != nil || !acquisitionHTTPUUID(query.PlanID) {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
		revision, confirmation, e := query.Control.receiptIdentity(query.Action)
		if e != nil {
			writeAIWorkbenchError(c, e)
			return
		}
		plan, found, err = a.store.ReadScheduledControlReceipt(ctx, owner, query.PlanID, key, revision, query.Action, query.Control.Rule, confirmation)
	default:
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	reply := gin.H{"key": key, "action": query.Action, "found": found}
	if found {
		reply["planId"] = plan.ID
	}
	workbenchReply(c, http.StatusOK, reply)
}

func (a *aiWorkbenchApplication) createScheduled(c *gin.Context, ctx context.Context, owner aiworkbench.Scope, input scheduledInput) {
	key, err := workbenchKey(c)
	if err != nil || input.ScheduleID != "" || input.ExpectedRevision != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	id := scheduledCreateID(owner, key)
	fingerprint := scheduledHash(input)
	plan, err := a.store.ReadScheduledPlan(ctx, owner, id)
	if err == nil {
		if plan.CreationFingerprint != fingerprint {
			writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
			return
		}
		a.replyScheduledSave(c, ctx, plan)
		return
	}
	if !errors.Is(err, aiworkbench.ErrNotFound) {
		writeAIWorkbenchError(c, err)
		return
	}
	if saved, found, err := a.store.ReadScheduledCreateReceipt(ctx, owner, id, key, fingerprint); err != nil {
		writeAIWorkbenchError(c, err)
		return
	} else if found {
		a.replyScheduledSave(c, ctx, saved)
		return
	}
	quote, p, budget, err := a.quoteScheduled(ctx, owner, input)
	if err != nil {
		a.rejectScheduledCreate(c, ctx, owner, id, key, fingerprint, err)
		return
	}
	if input.Confirmation == "" || input.Confirmation != quote.Confirmation {
		a.rejectScheduledCreate(c, ctx, owner, id, key, fingerprint, aiworkbench.ErrRevisionMismatch)
		return
	}
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	spec, err := json.Marshal(p)
	if err != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	draft := aiworkbench.ScheduledPlanDraft{ID: id, Scope: owner, MemberID: i.EffectiveMemberID, GoalSummary: p.GoalSummary, Rule: input.Rule, Budget: budget, CreatedAt: now, RuleStartAt: now, ExecutionSpec: spec, CreationFingerprint: fingerprint}
	if input.Report != nil {
		draft.Report = input.Report
		draft.GoalSummary = "店铺经营日报"
		draft.ExecutionSpec = json.RawMessage(`{}`)
	} else if p.Selection() != nil {
		draft.Selection = *p.Selection()
	} else {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	if input.SourceScheduleID != "" {
		if quote.source == nil {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		draft.CopySource = &aiworkbench.ScheduledPlanCopySource{ID: quote.source.ID, Revision: quote.source.Revision, Digest: aiworkbench.ScheduledPlanSourceDigest(quote.source.ScheduledPlanDraft)}
	}
	createErr := a.store.CreateScheduledPlanForCommand(ctx, draft, key)
	plan, err = a.store.ReadScheduledPlan(ctx, owner, id)
	if err != nil {
		if createErr != nil && scheduledCommandDefinitivelyInvalid(createErr) {
			a.rejectScheduledCreate(c, ctx, owner, id, key, fingerprint, createErr)
		} else {
			writeAIWorkbenchError(c, errors.Join(createErr, err))
		}
		return
	}
	if plan.CreationFingerprint != fingerprint {
		writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
		return
	}
	a.replyScheduledSave(c, ctx, plan)
}

func (a *aiWorkbenchApplication) replyScheduledSave(c *gin.Context, ctx context.Context, plan aiworkbench.ScheduledPlan) {
	if plan.RegistrationState != "MATCHED" && (plan.Report != nil && a.dailyReportReady() || plan.Report == nil && a.contentSchedulesEnabled()) {
		_ = a.synchronizeScheduledPlan(ctx, plan)
	}
	current, err := a.store.ReadScheduledPlan(ctx, plan.Scope, plan.ID)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	workbenchReply(c, 200, gin.H{"plan": a.scheduledView(ctx, current), "planSaved": true})
}

func (a *aiWorkbenchApplication) changeScheduled(c *gin.Context, ctx context.Context, owner aiworkbench.Scope, plan aiworkbench.ScheduledPlan, action string) {
	key, err := workbenchKey(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	var body scheduledControlInput
	if err = workbenchJSON(c, &body); err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	revision, commandConfirmation, err := body.receiptIdentity(action)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if saved, found, err := a.store.ReadScheduledControlReceipt(ctx, owner, plan.ID, key, revision, action, body.Rule, commandConfirmation); err != nil {
		writeAIWorkbenchError(c, err)
		return
	} else if found {
		a.replyScheduledSave(c, ctx, saved)
		return
	}
	if action == "resume" {
		if plan.Report != nil {
			if !a.dailyReportReady() {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			if err = a.dailyReports.Authorize(ctx, reportOriginForPlan(plan), true); err != nil {
				writeAIWorkbenchError(c, err)
				return
			}
		} else {
			var p aiworkbench.ExecutionProposal
			if json.Unmarshal(plan.ExecutionSpec, &p) != nil {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			if _, err = a.validateScheduledProposal(ctx, p); err != nil {
				a.rejectScheduledControl(c, ctx, owner, plan.ID, key, revision, action, body.Rule, commandConfirmation, err)
				return
			}
		}
	}
	var replacements []aiworkbench.ScheduledPlanReplacement
	if action == "edit" {
		input := scheduledInput{ScheduleID: plan.ID, Rule: *body.Rule, MaxOccurrences: strconv.FormatUint(plan.Budget.MaxOccurrences, 10)}
		if changes := body.Changes; changes != nil {
			input.ExpectedRevision = body.ExpectedRevision
			input.Selection = changes.Selection
			input.Report = changes.Report
			input.GoalSummary = changes.GoalSummary
			input.MaxOccurrences = changes.MaxOccurrences
		}
		quote, p, budget, e := a.quoteScheduled(ctx, owner, input)
		if e != nil {
			a.rejectScheduledControl(c, ctx, owner, plan.ID, key, revision, action, body.Rule, commandConfirmation, e)
			return
		}
		if body.Confirmation != quote.Confirmation {
			a.rejectScheduledControl(c, ctx, owner, plan.ID, key, revision, action, body.Rule, commandConfirmation, aiworkbench.ErrRevisionMismatch)
			return
		}
		if body.Changes != nil {
			spec, e := json.Marshal(p)
			if e != nil || quote.source == nil {
				writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
				return
			}
			now := time.Now().UTC().Truncate(time.Microsecond)
			draft := aiworkbench.ScheduledPlanDraft{ID: plan.ID, Scope: owner, MemberID: plan.MemberID, Rule: *body.Rule, Budget: budget, GoalSummary: p.GoalSummary, ExecutionSpec: spec, CreatedAt: now}
			if quote.Report != nil {
				draft.Report = quote.Report
				draft.GoalSummary = "店铺经营日报"
				draft.ExecutionSpec = json.RawMessage(`{}`)
			} else if p.Selection() != nil {
				draft.Selection = *p.Selection()
			} else {
				writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
				return
			}
			replacements = []aiworkbench.ScheduledPlanReplacement{{Draft: draft, ConsumedOccurrences: quote.source.ConsumedOccurrences}}
		}
	}

	changed, err := a.store.ChangeScheduledPlan(ctx, owner, plan.ID, key, revision, action, body.Rule, commandConfirmation, time.Now().UTC(), replacements...)
	if err != nil {
		a.rejectScheduledControl(c, ctx, owner, plan.ID, key, revision, action, body.Rule, commandConfirmation, err)
		return
	}
	a.replyScheduledSave(c, ctx, changed)
}

func scheduledCommandDefinitivelyInvalid(err error) bool {
	return errors.Is(err, aiworkbench.ErrInvalid) || errors.Is(err, aiworkbench.ErrInvalidSchedule) || errors.Is(err, aiworkbench.ErrProposalStale) || errors.Is(err, aiworkbench.ErrRevisionMismatch) || errors.Is(err, aiworkbench.ErrConversationArchived) || errors.Is(err, agent.ErrManualReviewRequired)
}

func (a *aiWorkbenchApplication) rejectScheduledCreate(c *gin.Context, ctx context.Context, owner aiworkbench.Scope, id, key, fingerprint string, cause error) {
	if !scheduledCommandDefinitivelyInvalid(cause) {
		writeAIWorkbenchError(c, cause)
		return
	}
	plan, rejected, err := a.store.RejectScheduledCreate(ctx, owner, id, key, fingerprint)
	a.replyScheduledDecision(c, ctx, plan, rejected, err)
}
func (a *aiWorkbenchApplication) rejectScheduledControl(c *gin.Context, ctx context.Context, owner aiworkbench.Scope, id, key string, revision int64, action string, rule *aiworkbench.ScheduleRule, confirmation string, cause error) {
	if !scheduledCommandDefinitivelyInvalid(cause) {
		writeAIWorkbenchError(c, cause)
		return
	}
	plan, rejected, err := a.store.RejectScheduledControl(ctx, owner, id, key, revision, action, rule, confirmation)
	a.replyScheduledDecision(c, ctx, plan, rejected, err)
}
func (a *aiWorkbenchApplication) replyScheduledDecision(c *gin.Context, ctx context.Context, plan aiworkbench.ScheduledPlan, rejected bool, err error) {
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if rejected {
		writeAIWorkbenchError(c, aiworkbench.ErrScheduleCommandRejected)
		return
	}
	a.replyScheduledSave(c, ctx, plan)
}

func (a *aiWorkbenchApplication) listScheduled(c *gin.Context, ctx context.Context, owner aiworkbench.Scope) {
	for name, values := range c.Request.URL.Query() {
		if len(values) != 1 || (name != "limit" && name != "after" && name != "kind") {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
	}
	limit, err := workbenchSize(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	plans, next, err := a.store.ListScheduledPlans(ctx, owner, c.Query("after"), limit, c.Query("kind"))
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	views := make([]scheduledPlanView, 0, len(plans))
	for _, plan := range plans {
		views = append(views, a.scheduledView(ctx, plan))
	}
	workbenchReply(c, 200, gin.H{"plans": views, "next": next})
}

func (a *aiWorkbenchApplication) scheduledHistory(c *gin.Context, ctx context.Context, owner aiworkbench.Scope, id string) {
	for name, values := range c.Request.URL.Query() {
		if len(values) != 1 || (name != "limit" && name != "after") {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
	}
	limit, err := workbenchSize(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	items, next, err := a.store.ListScheduledOccurrences(ctx, owner, id, c.Query("after"), limit)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	type occurrenceView struct {
		ReportID       string    `json:"reportId,omitempty"`
		ID             string    `json:"id"`
		ScheduledAt    time.Time `json:"scheduledAt"`
		PlanRevision   string    `json:"planRevision"`
		State          string    `json:"state"`
		Reason         string    `json:"reason,omitempty"`
		BusinessTaskID string    `json:"businessTaskId,omitempty"`
	}
	views := make([]occurrenceView, 0, len(items))
	for _, item := range items {
		view := occurrenceView{ID: item.ID, ScheduledAt: item.ScheduledAtUTC, PlanRevision: strconv.FormatInt(item.PlanRevision, 10), State: item.State, Reason: item.Reason, BusinessTaskID: item.BusinessTaskID}
		if a.dailyReports != nil {
			if e, err := a.store.ReadReportExecution(ctx, owner, item.ID); err == nil && a.dailyReports.Authorize(ctx, e.Origin, false) == nil {
				view.ReportID = e.ReportID
			}
		}
		views = append(views, view)
	}
	workbenchReply(c, 200, gin.H{"occurrences": views, "next": next})
}
