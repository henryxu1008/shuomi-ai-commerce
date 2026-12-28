package goalread

import (
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
)

// DescribeLocalDiscovery is a human-readable projection of an already audited
// discovery, after the caller reauthorizes every original owner pin. It does
// not run tools, infer conclusions, choose a project, or print private proof.
func DescribeLocalDiscovery(obs agent.Observation) (string, error) {
	if obs.Tool != DiscoverRef() {
		return "", agent.ErrInvalid
	}
	o, err := parse(obs)
	if err != nil {
		return "", err
	}
	refs, err := LocalRefs(obs)
	if err != nil {
		return "", err
	}
	var summary string
	if len(refs) == 0 {
		summary, err = DescribeSource(obs, "")
		if err != nil {
			return "", err
		}
	} else {
		labels := make([]string, 0, len(refs))
		for _, ref := range refs {
			label, err := DescribeSource(obs, ref)
			if err != nil {
				return "", err
			}
			labels = append(labels, label)
		}
		summary = "本地找到已保存的调研项目：" + strings.Join(labels, "；")
		if o.Incomplete || o.NextAvailable {
			summary += "。项目列表还未查完。"
		} else {
			summary += "。"
		}
	}
	if o.Proof.SavedQueries != nil {
		queries, err := describeSavedQueries(o)
		if err != nil {
			return "", err
		}
		return summary + "。" + queries + " 本地查询结果未发送给模型，尚未核对报价、需求、销量或成本，不据此给出选品建议。", nil
	}
	return summary + " 本轮只核对了项目，未将本地查询结果发送给模型，也未检查商品、报价、销量或成本，尚不能给出选品建议。可在市场调研中查看项目下的样本。", nil
}

// LocalDiscoveryResult accepts one settled current-text decision and its
// original audited project discovery, optionally followed by the one exact
// native local sample request's audited page and, for a distinct initial intent,
// its full bounded price observation inspection. The stop reason comes from the
// text-only owner guard, never from the model. The original typed marker is
// necessary but not sufficient for the more specific local result.
func LocalDiscoveryResult(run agent.Record) (string, bool) {
	s := run.State
	if s.Phase != agent.Stopped || s.StopReason != agent.StopMessageGoalLocalOnly ||
		s.Request.Binding.ContextKind != agent.MessageGoalContextKind || s.PendingInvocationID != "" || s.RejectedPayload != nil ||
		s.DomainProposal != nil || s.Validation != nil || len(run.Checkpoint) != 0 || len(s.History) < 2 || len(s.History) > 4 ||
		s.Usage.Steps != len(s.History) || s.Usage.ModelCalls != 1 {
		return "", false
	}
	model, read := s.History[0], s.History[1]
	first, second := agent.StepCallID(s.RunID, 1), agent.StepCallID(s.RunID, 2)
	if model.Step != 1 || model.CallID != first || model.InvocationID != first || model.Tool != (commercetool.ToolRef{}) ||
		model.NotDispatched || model.ObservedUsage == nil || !model.ObservedUsage.Known || !model.ObservedUsage.UsageOnly && (s.Request.PromptVersion != "commerce-chat-v2" || model.ObservedUsage.Currency != "USD" ||
		s.Request.Limits.Currency != model.ObservedUsage.Currency || model.ObservedUsage.CostMicros <= 0 || model.ObservedUsage.CostMicros != s.Usage.CostMicros || s.Usage.CostMicros > s.Request.Limits.CostMicros || model.ObservedUsage.Tokens != s.Usage.Tokens) ||
		read.Step != 2 || read.CallID != second || read.Tool != DiscoverRef() || read.ObservationInput != nil ||
		read.AuditStatus != commercetool.AuditStatusRecorded || read.InvocationID != "" || read.NotDispatched || read.ObservedUsage != nil {
		return "", false
	}
	requestedSamples := string(model.Output) == LocalSamplesIntent
	requestedInspect := string(model.Output) == LocalInspectIntent
	if len(model.Output) != 0 && !requestedSamples && !requestedInspect {
		return "", false
	}
	if len(s.History) == 2 {
		if requestedSamples || requestedInspect {
			input, err := LocalSamplesInput(read)
			if err != nil || input != nil && s.Usage.Steps < s.Request.Limits.Steps {
				return "", false
			}
		}
		text, err := DescribeLocalDiscovery(read)
		if requestedInspect {
			text += " 本轮尚未取得唯一完整项目下的样本清单，未执行报价对照。"
		}
		return text, err == nil
	}
	page := s.History[2]
	if !requestedSamples && !requestedInspect || page.Tool != SamplesRef() || page.Step != 3 || page.CallID != agent.StepCallID(s.RunID, 3) ||
		page.AuditStatus != commercetool.AuditStatusRecorded || page.InvocationID != "" || page.NotDispatched || page.ObservedUsage != nil {
		return "", false
	}
	if len(s.History) == 3 {
		text, err := DescribeLocalSamples(read, page)
		if err != nil {
			return "", false
		}
		if requestedInspect {
			input, e := LocalInspectInput(page)
			if e != nil || input != nil && s.Usage.Steps < s.Request.Limits.Steps {
				return "", false
			}
			if input == nil {
				text += " 当前样本数量、来源或完整性不满足自动报价对照条件（需同一项目的完整 2 至 5 条 Amazon 样本）。可在市场调研核对资料。"
			} else {
				text += " 本轮已完成样本清单，未继续报价对照。"
			}
		}
		return text, true
	}
	inspected := s.History[3]
	if !requestedInspect || inspected.Tool != InspectRef() || inspected.Step != 4 || inspected.CallID != agent.StepCallID(s.RunID, 4) ||
		inspected.AuditStatus != commercetool.AuditStatusRecorded || inspected.InvocationID != "" || inspected.NotDispatched || inspected.ObservedUsage != nil {
		return "", false
	}
	text, err := DescribeLocalInspection(read, page, inspected)
	return text, err == nil
}
