package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
)

// localGoalDiscovery admits only the known first-slice shape: one settled
// current-text decision and one audited local project discovery. The stop
// reason comes from the text-only owner guard, never from the model. An old
// generic unauthorized stop, pending model, incomplete audit, or other
// local read failure cannot be converted into a reference.
func localGoalDiscovery(p CommerceGoalProfile, run agent.Record) (string, bool) {
	s := run.State
	if !configuredCommerceProfile(p) || s.Phase != agent.Stopped || s.StopReason != agent.StopMessageGoalLocalOnly ||
		s.Request.Binding.ContextKind != agent.MessageGoalContextKind || s.PendingInvocationID != "" || s.RejectedPayload != nil ||
		s.DomainProposal != nil || s.Validation != nil || len(run.Checkpoint) != 0 || len(s.History) != 2 ||
		s.Usage.Steps != 2 || s.Usage.ModelCalls != 1 {
		return "", false
	}
	model, read := s.History[0], s.History[1]
	first, second := agent.StepCallID(s.RunID, 1), agent.StepCallID(s.RunID, 2)
	if model.Step != 1 || model.CallID != first || model.InvocationID != first || model.Tool != (commercetool.ToolRef{}) ||
		model.NotDispatched || model.ObservedUsage == nil || !model.ObservedUsage.Known || !model.ObservedUsage.UsageOnly ||
		read.Step != 2 || read.CallID != second || read.Tool != goalread.DiscoverRef() || read.ObservationInput != nil ||
		read.AuditStatus != commercetool.AuditStatusRecorded || read.InvocationID != "" || read.NotDispatched || read.ObservedUsage != nil {
		return "", false
	}
	text, err := goalread.DescribeLocalDiscovery(read)
	return text, err == nil
}
