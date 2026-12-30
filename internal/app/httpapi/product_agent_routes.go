package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	confighttp "github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	skill "github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const productAgentBase = productAcquisitionBase + "/:operation_id/product-agent/runs"
const productContentAgentBase = productAcquisitionBase + "/:operation_id/content-agent/runs"

func isProductAgentHTTPPath(path string) bool {
	const ownPrefix = "/api/v1/workbench/collections/items/"
	if strings.HasPrefix(path, ownPrefix) {
		parts := strings.Split(strings.TrimPrefix(path, ownPrefix), "/")
		return len(parts) >= 3 && acquisitionHTTPUUID(parts[0]) && parts[1] == "content-agent" && parts[2] == "runs" && (len(parts) == 3 || len(parts) == 4 && acquisitionHTTPUUID(parts[3]) || len(parts) == 5 && acquisitionHTTPUUID(parts[3]) && (parts[4] == "resume" || parts[4] == "review"))
	}
	if !strings.HasPrefix(path, productAcquisitionBase+"/") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, productAcquisitionBase+"/"), "/")
	if len(parts) < 3 || !acquisitionHTTPUUID(parts[0]) || parts[1] != "product-agent" && parts[1] != "content-agent" || parts[2] != "runs" {
		return false
	}
	return len(parts) == 3 || len(parts) == 4 && acquisitionHTTPUUID(parts[3]) || len(parts) == 5 && acquisitionHTTPUUID(parts[3]) && (parts[4] == "resume" || parts[4] == "review")
}

type productAgentModule struct {
	application   *productAgentApplication
	routes        []httproute.Descriptor
	recoverPoints func(context.Context) (int, error)
}

func (productAgentModule) Name() string                { return "product-agent" }
func (productAgentModule) Enabled(*config.Config) bool { return true }
func (m productAgentModule) Register(reg *modulecontract.Registry) error {
	reg.AddRoutes(m.routes...)
	return nil
}

func WithProductAgent(deps ProductAgentDependencies) CurrentApplicationOption {
	return func(options *currentApplicationOptions) {
		options.productAgent = &deps
		options.productAgents++
		options.agentConfigurationDB = deps.RunDB
	}
}

func buildProductAgentModule(ctx context.Context, productDB *gorm.DB, deps routeAuthDependencies, auth *authz.ListingKitAuthorizer, agentCfg ProductAgentDependencies, appCfg *config.Config) (modulecontract.Module, error) {
	receipts, err := buildPublishedAcquisitionReader(ctx, productDB, appCfg, deps, auth)
	if err != nil {
		return nil, err
	}
	a, err := buildProductAgentApplication(ctx, agentCfg.ReviewDB, receipts, deps.organizationResolver, auth, agentCfg)
	if err != nil {
		return nil, err
	}
	a.originExecution = productAgentOriginAuthorization(appCfg, auth)
	a.originRoles = productAgentOriginRoles(appCfg, auth)
	if current, ok := deps.organizationResolver.(interface {
		BusinessStatusChecker() workbenchcontext.OrganizationBusinessStatusChecker
	}); ok {
		a.organizationStatus = current.BusinessStatusChecker()
	}
	if a.content != nil {
		a.content.originExecution = a.originExecution
		a.content.originRoles = a.originRoles
		a.content.organizationStatus = a.organizationStatus
	}
	routes := productAgentProfileRoutes(a, agentCfg.contentRoutesOnly())
	// Candidate intake returns an ID understood by the existing review UI.
	// Its original decision/Apply handlers retain their current permission checks.
	binder := productReviewCapabilityBinder{now: time.Now}
	for _, route := range productAgentReviewRoutes(a.reviews, binder.Bind, a.projectKnowledge) {
		previous := route.Handler
		route.Handler = func(c *gin.Context) {
			c.Set(productReviewModeProjectorKey, productReviewModeProjector(a.projectReviewMode))
			previous(c)
		}
		routes = append(routes, route)
	}
	return productAgentModule{application: a, routes: routes, recoverPoints: a.points.RecoverDue}, nil
}

type productAgentStepDTO struct {
	Step         int    `json:"step"`
	Tool         string `json:"tool,omitempty"`
	CallID       string `json:"callId,omitempty"`
	InvocationID string `json:"invocationId,omitempty"`
	AuditStatus  string `json:"auditStatus,omitempty"`
}

func productAgentUsagePending(state agent.State) bool {
	return state.PendingInvocationID != "" || state.Phase == agent.Running ||
		state.StopReason == agent.StopUsageUnknown || state.StopReason == agent.StopModelUnknown ||
		state.StopReason == agent.StopExecutionOutcomeUnknown
}

type productAgentResultDTO struct {
	ScriptReceipt         *agent.ScriptReceipt            `json:"scriptReceipt,omitempty"`
	ScriptOriginalTitle   string                          `json:"scriptOriginalTitle,omitempty"`
	SkillVersionRef       agent.SkillVersionRef           `json:"skillVersionRef,omitzero"`
	ContentSelection      reviewproposal.ContentSelection `json:"contentSelection,omitzero"`
	ExecutionMode         agent.ExecutionMode             `json:"executionMode,omitempty"`
	ModeRevision          string                          `json:"modeRevision,omitempty"`
	ModeSnapshotRef       *agent.ModeSnapshotRef          `json:"modeSnapshotRef,omitempty"`
	ModeUnavailableReason string                          `json:"modeUnavailableReason,omitempty"`
	PolicyAdoption        *review.PolicyProvenance        `json:"policyAdoption,omitempty"`
	ReviewID              string                          `json:"reviewId,omitempty"`
	TemplateSelection     *agentconfig.TemplateRef        `json:"templateSelection,omitempty"`
	Knowledge             *productKnowledgeDTO            `json:"knowledge,omitempty"`
	RunID                 string                          `json:"runId"`
	RequestKey            string                          `json:"requestKey"`
	OperationID           string                          `json:"operationId"`
	ContextKind           string                          `json:"contextKind,omitempty"`
	ProductKey            string                          `json:"productKey"`
	CatalogVersion        string                          `json:"catalogVersion"`
	PublicationID         string                          `json:"publicationId"`
	TargetPlatform        string                          `json:"targetPlatform"`
	Phase                 agent.Phase                     `json:"phase"`
	Revision              string                          `json:"revision"`
	StopReason            agent.StopReason                `json:"stopReason,omitempty"`
	HumanReviewRequired   bool                            `json:"humanReviewRequired"`
	Candidate             reviewproposal.Candidate        `json:"candidate"`
	Confidence            []agent.FieldConfidence         `json:"confidence"`
	Unresolved            []string                        `json:"unresolved"`
	Steps                 []productAgentStepDTO           `json:"steps"`
	Tokens                int64                           `json:"tokens"`
	EstimatedCostMicros   int64                           `json:"estimatedCostMicros"`
	Currency              string                          `json:"currency"`
	UsageStatus           string                          `json:"usageStatus"`
	CanSubmitReview       bool                            `json:"canSubmitReview"`
	CanResume             bool                            `json:"canResume"`
	ImageAdvice           *asset.ImageAdvice              `json:"imageAdvice,omitempty"`
}

func productAgentRoutes(a *productAgentApplication) []httproute.Descriptor {
	return registeredProductAgentRoutes(a, false)
}

// Mounting and global admission share the trusted profile's exact inventory.
func (cfg ProductAgentDependencies) contentRoutesOnly() bool {
	return cfg.ContentTitleOnly || cfg.ContentOnly && !cfg.OwnedTitleOptimization
}

func productAgentProfileRoutes(a *productAgentApplication, titleOnly bool) []httproute.Descriptor {
	var routes []httproute.Descriptor
	if !titleOnly {
		routes = productAgentRoutes(a)
	}
	var content *productAgentApplication
	if a != nil {
		content = a.content
	}
	return append(routes, registeredProductAgentRoutes(content, true)...)
}

func registeredProductAgentRoutes(a *productAgentApplication, content bool) []httproute.Descriptor {
	return productAgentRoutesForSource(a, content, false)
}

func productAgentRoutesForSource(a *productAgentApplication, content, own bool) []httproute.Descriptor {
	base := productAgentBase
	if content {
		base = productContentAgentBase
	}
	if own {
		base = ownContentAgentBase
	}
	specs := []struct{ method, path, action string }{{"POST", base + productModelPreviewPath, "preview"}, {"POST", base, "start"}, {"GET", base + "/:request_key", "read"}, {"POST", base + "/:request_key/resume", "resume"}, {"POST", base + "/:request_key/review", "review"}}
	var routes []httproute.Descriptor
	for _, spec := range specs {
		spec := spec
		routes = append(routes, httproute.Descriptor{Method: spec.method, Path: spec.path, Module: "product-agent", Permission: authz.PermissionLocalAgentWrite, AuthPolicy: httproute.AuthPolicyVerifiedIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, RequestTimeout: productAgentRequestTimeout(spec.path), Handler: func(c *gin.Context) {
			if a == nil {
				writeProductAgentError(c, agent.ErrUnavailable)
				return
			}
			operationID := c.Param("operation_id")
			if own {
				operationID = c.Param("item_id")
			}
			key := c.Param("request_key")
			if spec.action == "start" {
				values := c.Request.Header.Values("Idempotency-Key")
				if len(values) != 1 {
					writeProductAgentError(c, agent.ErrInvalid)
					return
				}
				key = values[0]
			}
			if !acquisitionHTTPUUID(operationID) || spec.action != "preview" && !acquisitionHTTPUUID(key) || c.Request.URL.RawQuery != "" {
				writeProductAgentError(c, agent.ErrInvalid)
				return
			}
			ctx, err := (productReviewCapabilityBinder{now: time.Now}).Bind(c.Request.Context(), c.GetHeader("Authorization"))
			if err != nil {
				writeProductAgentError(c, err)
				return
			}
			i, err := a.freshIdentity(ctx)
			if err != nil {
				writeProductAgentError(c, err)
				return
			}
			ctx = authidentity.WithAuthenticatedIdentity(ctx, i)
			allowed, checkErr := authz.AuthorizeOrganization(ctx, a.authorizer, i.UserID, i.EffectiveOrganizationID, i.Roles, authz.PermissionWorkbenchAgentUse)
			if checkErr != nil && (spec.action == "read" || spec.action == "review") {
				writeProductAgentError(c, reviewAccessError(ctx, checkErr))
				return
			}
			if checkErr != nil || !allowed {
				writeProductAgentError(c, agentconfig.ErrForbidden)
				return
			}
			if spec.action == "preview" {
				var input productModelInput
				if len(c.Request.Header.Values("Idempotency-Key")) != 0 || readAcquisitionImageJSON(c.Request, &input) != nil || !input.valid(content, own) {
					writeProductAgentError(c, agent.ErrInvalid)
					return
				}
				preview, err := a.previewModel(ctx, i, operationID, input)
				if err != nil {
					writeProductAgentError(c, err)
					return
				}
				c.Header("Cache-Control", "no-store")
				c.JSON(http.StatusOK, preview)
				return
			}
			ctx, err = knowledgeRequestContext(ctx)
			if err != nil {
				writeProductAgentError(c, err)
				return
			}
			var body productAgentRequestBody
			if spec.action == "read" {
				if err = readProductReviewGETBody(c); err != nil {
					writeProductAgentError(c, err)
					return
				}
			} else {
				if err = readAcquisitionImageJSON(c.Request, &body); err != nil || (spec.action != "resume" && (body.Revision != "" || body.Feedback != "")) || (spec.action != "start" && (body.productModelInput != (productModelInput{}) || body.ExpectedModelDigest != "")) {
					writeProductAgentError(c, agent.ErrInvalid)
					return
				}
			}
			if body.ManualReviewOnly && (!content || spec.action != "start") || spec.action == "start" && !body.valid(content, own) {
				writeProductAgentError(c, agent.ErrInvalid)
				return
			}
			selection, selectionErr := body.knowledgeSelection(spec.action)
			if selectionErr != nil {
				writeProductAgentError(c, selectionErr)
				return
			}
			template, templateErr := body.templateSelection(spec.action)
			if templateErr != nil {
				writeProductAgentError(c, templateErr)
				return
			}
			method, methodErr := body.skillSelection(spec.action)
			if methodErr != nil || method != nil && (!content || body.ContentSelection == nil || !body.ContentSelection.TitleOnly()) {
				writeProductAgentError(c, agent.ErrInvalid)
				return
			}
			var record agent.Record
			var binding agent.Binding
			runMayExist := false
			if spec.action == "start" {
				if own {
					binding, runMayExist, err = a.ownStartBinding(ctx, i, operationID, key, body)
				} else {
					binding, err = a.binding(ctx, operationID, body.TargetPlatform)
				}
				if err == nil && !own {
					var existing agent.Record
					var found bool
					existing, found, err = a.store.Lookup(ctx, agent.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}, binding, key)
					if err == nil && found {
						runMayExist = true
						record = existing
						binding = existing.State.Request.Binding
						if binding.TargetPlatform != body.TargetPlatform {
							err = agent.ErrConflict
						}
					} else if err == nil {
						binding, err = a.currentAcquisitionBinding(ctx, i, operationID, body.TargetPlatform)
					}
				}
				if err == nil {
					approval := textExecutionApproval{ModeRevision: body.ExpectedModeRevision, ExpectedModelDigest: &body.ExpectedModelDigest}
					var request agent.Request
					request, err = a.prepareTextRequest(ctx, binding, key, selection, "", template, approval, "", body.selection(), agent.WorkbenchContextRef{}, method, body.ManualReviewOnly)
					if err == nil && !content && !agentconfig.CurrentTitleRequest(request.PolicyVersion, request.PromptVersion) {
						// D2 permits original receipt replay only. Never hand an old
						// request to the current runtime or reconstruct its result.
						if !runMayExist || record.State.Request != request {
							err = agent.ErrConflict
						}
					} else if err == nil {
						var attempted bool
						runtime := a.runtime
						if request.RuntimeVersion.UsesFixedReadADK() {
							runtime = a.directOwnTitle
						}
						record, attempted, err = runtime.StartWithClaimAttempt(ctx, request)
						runMayExist = runMayExist || attempted
					}
				}
			} else {
				if own || spec.action == "read" {
					kind := "acquisition"
					if own {
						kind = contentagent.OwnProductContext
					}
					var found bool
					record, found, err = a.store.LookupContext(ctx, agent.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}, kind, operationID, key)
					if err == nil && !found {
						if spec.action == "read" {
							// Only a successful scoped lookup can distinguish a missing
							// start receipt from a failed read or disabled route.
							c.Header("Cache-Control", "no-store")
							c.JSON(http.StatusNotFound, gin.H{"code": "AGENT_RUN_NOT_FOUND"})
							return
						}
						err = agent.ErrConflict
					}
				} else {
					record, err = a.store.Read(ctx, agent.Scope{OrganizationID: i.TenantID, ActorID: i.UserID}, operationID, key)
				}
				if err == nil {
					runMayExist = true
					binding = record.State.Request.Binding
					_, err = a.Authorize(ctx, binding)
				}
				if err == nil && content != (record.State.Request.PolicyVersion == reviewproposal.ContentPolicyVersion) {
					err = agent.ErrConflict
				}
				if err == nil && !record.State.Request.WorkbenchContextRef.Absent() {
					err = agent.ErrUnavailable // Scoped results and actions use their original Task and Review.
				}
				if err == nil && spec.action == "resume" {
					if !currentAgentRequest(record.State) || record.State.Request.RuntimeVersion.UsesFixedReadADK() {
						writeProductAgentRunError(c, agent.ErrConflict, true)
						return
					}
					if err = a.checkContentTitleSelection(record.State.Request.ContentSelection); err != nil {
						writeProductAgentRunError(c, err, true)
						return
					}
					revision, parseErr := strconv.ParseUint(body.Revision, 10, 64)
					if parseErr != nil || revision == 0 || strconv.FormatUint(revision, 10) != body.Revision {
						err = agent.ErrInvalid
					} else {
						record, err = a.runtime.Resume(ctx, record.State.Request, revision, body.Feedback)
					}
				}
			}
			if err != nil {
				writeProductAgentRunError(c, err, runMayExist)
				return
			}
			if spec.action == "review" {
				if !content && !agentconfig.CurrentTitleRequest(record.State.Request.PolicyVersion, record.State.Request.PromptVersion) {
					if !agentRunHistoricallyReviewable(record.State) {
						writeProductAgentError(c, agent.ErrConflict)
						return
					}
					view, found, lookupErr := a.reviews.FindAgentReview(ctx, record.State.RunID)
					if lookupErr != nil {
						writeProductAgentError(c, lookupErr)
						return
					}
					if !found {
						writeProductAgentError(c, agent.ErrConflict)
						return
					}
					c.Header("Cache-Control", "no-store")
					c.JSON(http.StatusOK, gin.H{"proposalId": view.ID, "requestKey": key, "operationId": operationID})
					return
				}
				if !agentRunReviewable(record.State) {
					writeProductAgentError(c, agent.ErrConflict)
					return
				}
				if selectionErr := a.checkContentTitleSelection(record.State.Request.ContentSelection); selectionErr != nil {
					// Existing receipts remain owned by Review. Delegate an exact
					// replay to its normal fingerprint/auth preflight; never use
					// the current View as a replacement for the saved receipt.
					_, found, lookupErr := a.reviews.FindAgentReview(ctx, record.State.RunID)
					if lookupErr != nil {
						writeProductAgentError(c, lookupErr)
						return
					}
					if !found {
						writeProductAgentError(c, selectionErr)
						return
					}
				}
				input := agentReviewInput(binding, record.State.Request.PolicyVersion, record.State.Candidate)
				input.Execution = agentExecutionProvenance(record.State)
				input.ContentSelection = record.State.Request.ContentSelection
				input.ContextProvenance, err = agentContextProvenance(record.State)
				if err != nil {
					writeProductAgentError(c, err)
					return
				}
				view, attempted, e := a.reviews.CreateFromCandidateWithTransactionAttempt(ctx, "agent:"+record.State.RunID, input)
				if e != nil {
					writeProductAgentReviewError(c, e, attempted)
					return
				}
				c.Header("Cache-Control", "no-store")
				c.JSON(http.StatusOK, gin.H{"proposalId": view.ID, "requestKey": key, "operationId": operationID})
				return
			}
			if spec.action == "start" || spec.action == "resume" {
				if _, err := a.finishTitleCandidate(ctx, record); err != nil {
					writeProductAgentRunError(c, err, true)
					return
				}
			}
			state := record.State
			imageAdvice, adviceErr := recordedImageAdvice(state, false)
			if adviceErr != nil {
				writeProductAgentError(c, adviceErr)
				return
			}
			provenance, provenanceErr := agentContextProvenance(state)
			if provenanceErr != nil {
				writeProductAgentError(c, provenanceErr)
				return
			}
			result := productAgentResultDTO{RunID: state.RunID, RequestKey: key, OperationID: operationID, ProductKey: binding.ProductKey, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID, TargetPlatform: binding.TargetPlatform, Phase: state.Phase, Revision: strconv.FormatUint(state.Revision, 10), StopReason: state.StopReason, HumanReviewRequired: true, Candidate: state.Candidate, Confidence: state.Confidence, Unresolved: state.Unresolved, Steps: []productAgentStepDTO{}, Tokens: state.Usage.Tokens, EstimatedCostMicros: state.Usage.CostMicros, Currency: state.Request.Limits.Currency, UsageStatus: "observed", CanSubmitReview: agentRunReviewable(state) && a.checkContentTitleSelection(state.Request.ContentSelection) == nil}
			result.ContentSelection = state.Request.ContentSelection.WithoutExecutionConstraints()
			result.ImageAdvice = imageAdvice
			result.CanResume = state.Request.RuntimeVersion != "" && state.Phase == agent.Interrupted && currentAgentRequest(state)
			if own {
				result.ContextKind = contentagent.OwnProductContext
			}
			result.SkillVersionRef = state.Request.SkillVersionRef
			result.ScriptReceipt, result.ScriptOriginalTitle = state.ScriptReceipt, state.ScriptOriginalTitle
			if state.Request.ScriptSelected() && (a.script == nil || a.scriptDescriptor != state.Request.ScriptDescriptor) {
				result.CanSubmitReview = false
			}
			if content {
				result.Unresolved = contentRunDiagnostics(state)
			}
			if productAgentUsagePending(state) {
				result.UsageStatus = "unknown_reserved"
			}
			result.Knowledge = a.projectKnowledge(ctx, provenance)
			if a.configuration == nil {
				writeProductAgentError(c, agentconfig.ErrUnavailable)
				return
			}
			frozen, frozenErr := a.configuration.LoadSnapshot(ctx, state.Scope, state.Request.ConfigurationSnapshotRef)
			if frozenErr != nil {
				writeProductAgentError(c, frozenErr)
				return
			}
			result.TemplateSelection = frozen.Template
			if state.Request.ModeSnapshotRef.Absent() {
				result.ModeUnavailableReason = "EXECUTION_MODE_NOT_FROZEN"
				result.CanSubmitReview = false
			} else {
				mode, modeErr := a.configuration.LoadModeSnapshot(ctx, agent.ExecutionIdentity{OrganizationID: state.Scope.OrganizationID, ActorID: state.Scope.ActorID, MemberID: frozen.MemberID}, state.Request.ModeSnapshotRef)
				if modeErr != nil {
					writeProductAgentError(c, modeErr)
					return
				}
				ref := mode.Ref()
				result.ExecutionMode, result.ModeRevision, result.ModeSnapshotRef = mode.Mode, mode.Revision, &ref
				if state.Request.ScriptSelected() && mode.Mode == agent.ModeReadOnly {
					result.CanSubmitReview = false
				}
			}
			if view, found, err := a.reviews.FindAgentReview(ctx, state.RunID); err != nil {
				writeProductAgentError(c, err)
				return
			} else if found {
				result.ReviewID = view.ID
				result.PolicyAdoption = publicReviewPolicy(view.PolicyAdoption)
				if view.PolicyAdoption != nil && view.State == "applied" {
					result.HumanReviewRequired = false
					result.CanSubmitReview = false
				}
			}
			for _, step := range state.History {
				result.Steps = append(result.Steps, productAgentStepDTO{Step: step.Step, Tool: step.Tool.ID, CallID: step.CallID, InvocationID: step.InvocationID, AuditStatus: string(step.AuditStatus)})
			}
			wire, e := json.Marshal(result)
			if e != nil || len(wire) > 128<<10 {
				writeProductAgentError(c, agent.ErrUnavailable)
				return
			}
			c.Header("Cache-Control", "no-store")
			c.Data(http.StatusOK, "application/json; charset=utf-8", wire)
		}})
	}
	return routes
}

func agentRunReviewable(s agent.State) bool {
	if s.Request.PolicyVersion != reviewproposal.ContentPolicyVersion && !agentconfig.CurrentTitleRequest(s.Request.PolicyVersion, s.Request.PromptVersion) {
		return false
	}
	return agentRunHistoricallyReviewable(s)
}

func agentRunHistoricallyReviewable(s agent.State) bool {
	if s.Request.ScriptSelected() {
		candidate := s.Candidate
		if s.ScriptReceipt == nil || s.ScriptReceipt.Outcome != "succeeded" || len(candidate.Changes) != 1 || s.ScriptOriginalTitle == "" {
			return false
		}
		candidate.Changes = append([]reviewproposal.FieldChange(nil), candidate.Changes...)
		candidate.Changes[0].Value = s.ScriptOriginalTitle
		input, err := agent.ScriptInputBytes(s.Request, candidate)
		if err != nil || !(agent.ScriptResult{Title: s.Candidate.Changes[0].Value, Receipt: *s.ScriptReceipt}).ValidFor(s.Request.ScriptDescriptor, input) {
			return false
		}
	}
	if s.Request.PolicyVersion != reviewproposal.ContentPolicyVersion &&
		!agentconfig.StoredTitleVersion("v1.0.0", s.Request.PolicyVersion, s.Request.PromptVersion) &&
		!agentconfig.StoredTitleVersion(agentconfig.TitleAgentVersion, s.Request.PolicyVersion, s.Request.PromptVersion) {
		return false
	}
	if !agent.ValidContextCitations(s.Request.ContextSnapshotRef, s.ContextCitationRefs) || s.Phase != agent.HumanReviewRequired || s.Validation == nil || !s.Validation.Valid || s.StopReason != "" {
		return false
	}
	if s.Request.PolicyVersion == reviewproposal.ContentPolicyVersion {
		return len(s.Unresolved) == 0 && len(s.Candidate.Warnings) == 0 && len(s.Candidate.Rejections) == 0 && s.Request.ContentSelection.Valid() && len(s.Candidate.Changes) == len(s.Request.ContentSelection.Fields()) && contentCandidateEvidenceObserved(s.Request, s.Candidate, s.History)
	}
	return s.Request.ContentSelection.Absent() && len(s.Candidate.Changes) == 1 && agentCandidateEvidenceObserved(s.Request.Binding, s.Candidate, s.History)
}

func contentRunDiagnostics(s agent.State) []string {
	items := append([]string(nil), s.Unresolved...)
	for _, warning := range s.Candidate.Warnings {
		items = append(items, warning.Code+": "+warning.Message)
	}
	for _, rejection := range s.Candidate.Rejections {
		items = append(items, rejection.Code+": "+rejection.Message)
	}
	return items
}

func writeProductAgentRunError(c *gin.Context, err error, runMayExist bool) {
	// Preserve the original request key once an execution may have been claimed.
	if runMayExist && (errors.Is(err, agentconfig.ErrPrecondition) || errors.Is(err, agentconfig.ErrChanged) || errors.Is(err, agentconfig.ErrNotEnabled) || errors.Is(err, agentconfig.ErrArchived) || errors.Is(err, agentconfig.ErrDefinition)) {
		err = agent.ErrConflict
	}
	writeProductAgentError(c, err)
}

// A deadline after the Review transaction began is not evidence of a
// rejected submission. Keep the existing run key for the receipt lookup.
func writeProductAgentReviewError(c *gin.Context, err error, attempted bool) {
	if attempted && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusServiceUnavailable, gin.H{"code": "OUTCOME_UNKNOWN"})
		return
	}
	writeProductAgentError(c, err)
}

func writeProductAgentError(c *gin.Context, err error) {
	for _, e := range []error{agentconfig.ErrInvalid, agentconfig.ErrForbidden, agentconfig.ErrNotFound, agentconfig.ErrConflict, agentconfig.ErrChanged, agentconfig.ErrNotEnabled, agentconfig.ErrArchived, agentconfig.ErrDefault, agentconfig.ErrDefinition, agentconfig.ErrRevision, agentconfig.ErrPrecondition, agentconfig.ErrUnavailable} {
		if errors.Is(err, e) {
			confighttp.Failure(c, err)
			return
		}
	}
	status, code := http.StatusServiceUnavailable, "PRODUCT_AGENT_UNAVAILABLE"
	switch {
	case errors.Is(err, errIntakeImageRequired):
		status, code = http.StatusConflict, "OWN_INTAKE_IMAGE_REQUIRED"
	case errors.Is(err, agent.ErrManualReviewRequired):
		status, code = 409, "MANUAL_REVIEW_REQUIRED"
	case errors.Is(err, skill.ErrInvalid), errors.Is(err, skill.ErrUnsupported):
		status, code = 400, err.Error()
	case errors.Is(err, skill.ErrForbidden):
		status, code = 403, skill.ErrForbidden.Error()
	case errors.Is(err, skill.ErrConflict), errors.Is(err, skill.ErrNotEnabled), errors.Is(err, skill.ErrNotFound), errors.Is(err, skill.ErrRevision):
		status, code = 409, err.Error()
	case errors.Is(err, skill.ErrUnavailable):
		status, code = 503, skill.ErrUnavailable.Error()
	case errors.Is(err, agent.ErrContentInputLimit):
		status, code = http.StatusConflict, "CONTENT_INPUT_TOO_LARGE"
	case errors.Is(err, agent.ErrContentQuoteLimit):
		status, code = http.StatusConflict, "CONTENT_QUOTE_LIMIT"
	case errors.Is(err, knowledge.ErrContextTooLarge):
		status, code = 409, knowledge.ErrContextTooLarge.Error()
	case errors.Is(err, knowledge.ErrForbidden):
		status, code = 403, knowledge.ErrForbidden.Error()
	case errors.Is(err, knowledge.ErrInactive), errors.Is(err, knowledge.ErrNotReadable), errors.Is(err, knowledge.ErrNotFound):
		status, code = 409, err.Error()
	case errors.Is(err, knowledge.ErrConflict), errors.Is(err, knowledge.ErrIntegrity):
		status, code = 409, "AGENT_CONFLICT"
	case errors.Is(err, agent.ErrInvalid), errors.Is(err, review.ErrInvalid):
		status, code = 400, "INVALID_AGENT_REQUEST"
	case errors.Is(err, collection.ErrForbidden), errors.Is(err, review.ErrForbidden):
		status, code = 403, "FORBIDDEN"
	case errors.Is(err, collection.ErrNotFound), errors.Is(err, collection.ErrConflict), errors.Is(err, agent.ErrConflict), errors.Is(err, review.ErrConflict):
		status, code = 409, "AGENT_CONFLICT"
	default:
		switch c.FullPath() {
		case productAgentBase + "/:request_key", productAgentBase + "/:request_key/review",
			productContentAgentBase + "/:request_key", productContentAgentBase + "/:request_key/review",
			ownContentAgentBase + "/:request_key", ownContentAgentBase + "/:request_key/review":
			switch reviewHistoryError(err, nil) {
			case context.Canceled, context.DeadlineExceeded:
				status, code = http.StatusGatewayTimeout, "DEADLINE_EXCEEDED"
			case review.ErrAccessUnavailable, review.ErrAccessCheckFailed:
				code = "DEPENDENCY_UNAVAILABLE"
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(status, gin.H{"code": code})
}
