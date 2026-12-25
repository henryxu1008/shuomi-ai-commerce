package goalread

import (
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// A closed marker of the first model's typed tool choice; never proof of a
// read or a grant to use data. Kept in the existing model observation payload.
const LocalSamplesIntent = `{"kind":"local-samples-request-v1","tool":{"ID":"product.research.goal_samples","Version":"v1.0.0"}}`

// LocalSamplesRootRead describes the one existing tool pair in native local
// Chat. It does not register a tool or change the gateway's input contract.
func LocalSamplesRootRead() (intent, root commercetool.ToolRef, description string) {
	return SamplesRef(), DiscoverRef(), "Read one local page of saved research samples. In the initial decision use from:null to request this list; the server will first discover projects and read samples only when exactly one complete eligible project is found. Otherwise it will show the local project choices. The local result cannot leave the system."
}

// LocalSamplesInput uses only an exactly one-row, complete, audited discovery.
// The original gateway.resolve and read authority independently validate the
// binding, pin, reference, current owner and actual sample read.
func LocalSamplesInput(discovery agent.Observation) (*agent.ObservationInput, error) {
	if discovery.Tool != DiscoverRef() {
		return nil, agent.ErrInvalid
	}
	o, err := parse(discovery)
	if err != nil {
		return nil, err
	}
	if o.Status != "READY" || o.Incomplete || o.NextAvailable || len(o.Rows) != 1 {
		return nil, nil
	}
	if !collection.ValidID(o.Proof.Pins[0].Project) {
		return nil, agent.ErrInvalid
	}
	return &agent.ObservationInput{CallID: discovery.CallID, Refs: []string{"s1"}}, nil
}

// DescribeLocalSamples is a bounded human projection AFTER the caller
// verifies all original discovery/sample observations and owner permissions.
// This is a list, not a comparison of prices or market opportunity.
func DescribeLocalSamples(discovery, samples agent.Observation) (string, error) {
	input, err := LocalSamplesInput(discovery)
	if err != nil || input == nil || samples.Tool != SamplesRef() || samples.ObservationInput == nil ||
		samples.ObservationInput.CallID != input.CallID || len(samples.ObservationInput.Refs) != 1 || samples.ObservationInput.Refs[0] != "s1" {
		return "", agent.ErrInvalid
	}
	o, err := parse(samples)
	if err != nil {
		return "", err
	}
	title, err := DescribeSource(discovery, "s1")
	if err != nil {
		return "", err
	}
	var parts []string
	for _, r := range o.Rows {
		name := safe(r.Title, 512)
		switch r.SourceKind {
		case "amazon_data":
			name += "（Amazon 采集资料）"
		case collection.SourceSHEINUSData:
			name += "（SHEIN 采集资料）"
		default:
			return "", agent.ErrInvalid
		}
		parts = append(parts, name)
	}
	summary := title + "。"
	if len(parts) == 0 {
		status, err := DescribeSource(samples, "")
		if err != nil {
			return "", err
		}
		summary += status + "。"
	} else {
		summary += "已保存的样本：" + strings.Join(parts, "；") + "。"
		if o.Incomplete || o.NextAvailable {
			summary += "样本列表尚未查全。"
		}
	}
	return summary + " 本轮在本地查看了已保存的样本名称与来源，未将本地查询结果发送给模型，也未核对报价、销量或成本，尚不能给出选品建议。", nil
}
