package httpapi

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
)

func proposalTransient(c proposalContext, group [][]byte) (ownIntakeTransient, error) {
	images, err := inspectChatImages(group)
	hashes := append(slices.Clone(c.Materials.Photos), c.Materials.References...)
	if err != nil || len(hashes) != len(images) || len(c.Materials.Photos) == 0 {
		return ownIntakeTransient{}, agent.ErrInvalid
	}
	in := ownIntakeTransient{binding: c.binding(), proposal: &c, contents: group}
	for i, img := range images {
		if img.SHA256 != hashes[i] {
			return ownIntakeTransient{}, agent.ErrConflict
		}
		in.images = append(in.images, img.ModelInput(in.binding.OwnProductIntake.InputSHA256))
	}
	return in, nil
}

type proposalRejection struct {
	error
	hint string
}

func (r proposalRejection) Unwrap() error { return r.error }

type confirmedFailure struct{ run, invocation string }

func (confirmedFailure) Error() string { return errNoProposal.Error() }
func (confirmedFailure) Unwrap() error { return errNoProposal }

// An invalid status alone is not proof that another paid analysis is safe.
// Rebuild the original input with its frozen output schema and all
// immutable media descriptors, before checking its terminal usage receipt.
func (a *ownIntakeApplication) proposalFailure(ctx context.Context, c proposalContext, s agentconfig.Snapshot, st agent.State) error {
	if c.Analysis == nil {
		if s.Request.PromptVersion != aicapability.IntakeProposalPrompt {
			return errNoProposal
		}
	} else if c.Analysis.ManualRetry || c.Hash != aiworkbench.OwnAnalysisHash(c.Analysis.Material) || s.Request.PromptVersion != aicapability.IntakeProposalPromptV2 {
		return errNoProposal
	}
	if st.PendingInvocationID != "" || st.DomainProposal != nil || len(st.Candidate.Changes) != 0 || st.Validation != nil || st.Repairs != 0 || st.RunID == "" || st.RejectedPayload != nil {
		return errNoProposal
	}
	call := st.History[0]
	if !call.ObservedUsage.UsageOnly || call.InvocationID == "" || len(call.Output) > 0 {
		return errNoProposal
	}
	claim, err := a.proposals.store.OwnDraftByKey(ctx, c.Card, c.Request)
	if err != nil || claim.Kind != "claim" || (claim.Analysis == nil) != (c.Analysis == nil) || claim.Analysis != nil && *claim.Analysis != *c.Analysis || claim.Request != c.Request || claim.ModelHash != c.Hash || claim.ModelRevision != c.Revision {
		return errNoProposal
	}
	w, err := draftCopy(claim)
	if err != nil {
		return errNoProposal
	}
	group, err := a.proposals.proposalBytes(ctx, c.Card, w)
	if err != nil {
		return errNoProposal
	}
	in, err := proposalTransient(c, group)
	if err != nil {
		return errNoProposal
	}
	_, q, err := ownIntakeQuote(s, in, st.RunID)
	if err != nil || q.InputHash == "" {
		return errNoProposal
	}
	f, found, err := a.receipts.FindInvocation(ctx, s.Scope.OrganizationID, s.MemberID, call.InvocationID, q.InputHash)
	p := s.ExecutionModelProfile
	if err != nil || !found || f.InputHash != q.InputHash || f.TenantID != s.Scope.OrganizationID || f.MemberID != s.MemberID || f.UserID != s.Scope.ActorID || f.AgentRunID != st.RunID || f.InvocationID != call.InvocationID ||
		f.Operation != aicapability.OperationOwnProductIntake || f.Outcome != aicapability.InvocationUsageObservedFailed || f.ErrorCategory != aicapability.ErrorStructuredOutputInvalid ||
		!f.UsageKnown || f.BillingMode != aicapability.ModelUsageOnly || f.FinishedAt.IsZero() || f.NotSent() || f.Attempt != 1 || f.FallbackIndex != 0 || int64(f.TotalTokens) != call.ObservedUsage.Tokens ||
		f.ConfigurationVersion != p.RoutingPolicyVersion || f.CredentialReference != p.CredentialVersion || f.RoutingKey != p.ClientName || f.ProviderID != p.ProviderID || f.ModelID != p.ModelID || f.PromptVersion != s.Request.PromptVersion || f.PromptKey != p.OutputSchemaVersion {
		return errNoProposal
	}
	return confirmedFailure{st.RunID, call.InvocationID}
}

func (p proposalContext) forAnalysis(previous confirmedFailure) proposalContext {
	if p.Analysis != nil {
		p.Analysis = &aiworkbench.OwnAnalysis{Protocol: aiworkbench.OwnProposalV2, Material: p.Analysis.Material, Previous: p.Request, Confirmed: true, ManualRetry: true}
	} else {
		p.Analysis = &aiworkbench.OwnAnalysis{Protocol: aiworkbench.OwnProposalV2, Material: p.Hash, Previous: p.Request, Run: previous.run, Invocation: previous.invocation, Confirmed: true}
	}
	p.Hash = p.Analysis.Hash()
	return p
}

func (w proposalWorkingCopy) matches(d workstore.OwnDraft) bool {
	m := w.modelHash()
	if d.Analysis == nil {
		return d.ModelHash == m
	}
	return d.Request != "" && d.Analysis.Material == m && d.ModelHash == d.Analysis.Hash()
}

func (a *aiWorkbenchApplication) authorizeProposal(ctx context.Context, cmd proposalCommand, p proposalContext) (proposalContext, error) {
	if !a.proposals.structured {
		if p.Request != "" || cmd.Protocol != "" || cmd.Previous != "" || cmd.RetryOnce {
			return p, aiworkbench.ErrIdempotencyConflict
		}
	} else {
		if cmd.Protocol != aiworkbench.OwnProposalV2 || cmd.Previous != p.Request || cmd.RetryOnce != (p.Analysis != nil) || p.Analysis != nil && (p.Analysis.ManualRetry || p.Request == "") {
			return p, aiworkbench.ErrIdempotencyConflict
		}
		var failure confirmedFailure
		if p.Request != "" {
			result, err := a.proposals.runner.ReadProposal(ctx, p)
			if result != nil || !errors.As(err, &failure) {
				return p, aiworkbench.ErrIdempotencyConflict
			}
		}
		p = p.forAnalysis(failure)
	}
	if !a.proposals.ready(ctx, p.Card) || !a.proposals.allowSend(ctx, p) {
		return p, aiworkbench.ErrUnavailable
	}
	return p, nil
}

// Only closed categories are projected, never the provider response.
func proposalIssueHint(st agent.State) string {
	if len(st.Unresolved) != 1 {
		return ""
	}
	issue := intake.IssueFromToken(st.Unresolved[0])
	if issue == nil {
		return ""
	}
	switch issue.Code {
	case "image_reference":
		return "图片与上传的商品照片无法一一对应。"
	case "stock_evidence":
		return "库存建议或对应的文字依据无法核实。"
	case "price_evidence":
		return "价格建议或对应的文字依据无法核实。"
	case "duplicate_sku", "duplicate_variant":
		return "建议里有重复的商品编码或规格。"
	case "source_evidence":
		switch issue.Field {
		case "title":
			return "无法从原资料核实建议的商品名称。"
		case "description":
			return "无法从原资料核实建议的商品描述。"
		case "brand":
			return "无法从原资料核实建议的品牌，请核对商品标识。"
		case "attributes":
			return "商品属性建议缺少可核实的依据。"
		case "questions":
			return "部分待确认问题无法对应到原资料。"
		case "gaps":
			return "补拍建议缺少可核实的依据。"
		}
		if rest, ok := strings.CutPrefix(issue.Field, "rows["); ok {
			index, _, _ := strings.Cut(rest, "]")
			if i, err := strconv.Atoi(index); err == nil {
				return "第 " + strconv.Itoa(i+1) + " 个规格的建议无法对应到原资料。"
			}
		}
		return "部分建议无法对应到你提供的资料。"
	case "invalid_json", "invalid_schema", "provider_response":
		return "模型返回的内容格式不完整。"
	}
	return ""
}
