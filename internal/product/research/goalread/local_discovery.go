package goalread

import (
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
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
