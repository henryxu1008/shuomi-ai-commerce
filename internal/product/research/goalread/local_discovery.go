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
	return summary + " 本轮只核对了项目，未将本地查询结果发送给模型，也未检查商品、报价、销量或成本，尚不能给出选品建议。可在市场调研中查看项目下的样本。", nil
}

// LocalDiscoveryResult admits only the known first-slice shape: one settled
// current-text decision and one audited local project discovery. The stop
// reason comes from the text-only owner guard, never from the model. An old
// generic unauthorized stop, pending model, incomplete audit, or other
// local read failure cannot be converted into a reference.
func LocalDiscoveryResult(run agent.Record) (string, bool) {
	s := run.State
	if s.Phase != agent.Stopped || s.StopReason != agent.StopMessageGoalLocalOnly ||
		s.Request.Binding.ContextKind != agent.MessageGoalContextKind || s.PendingInvocationID != "" || s.RejectedPayload != nil ||
		s.DomainProposal != nil || s.Validation != nil || len(run.Checkpoint) != 0 || len(s.History) != 2 ||
		s.Usage.Steps != 2 || s.Usage.ModelCalls != 1 {
		return "", false
	}
	model, read := s.History[0], s.History[1]
	first, second := agent.StepCallID(s.RunID, 1), agent.StepCallID(s.RunID, 2)
	if model.Step != 1 || model.CallID != first || model.InvocationID != first || model.Tool != (commercetool.ToolRef{}) ||
		model.NotDispatched || model.ObservedUsage == nil || !model.ObservedUsage.Known || !model.ObservedUsage.UsageOnly ||
		read.Step != 2 || read.CallID != second || read.Tool != DiscoverRef() || read.ObservationInput != nil ||
		read.AuditStatus != commercetool.AuditStatusRecorded || read.InvocationID != "" || read.NotDispatched || read.ObservedUsage != nil {
		return "", false
	}
	text, err := DescribeLocalDiscovery(read)
	return text, err == nil
}
