package goalread

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
)

// The second closed root intent. It never grants permission, changes the
// source tool contract, or licenses another external model invocation.
const LocalInspectIntent = `{"kind":"local-inspect-request-v1","tool":{"ID":"product.research.goal_inspect","Version":"v1.0.0"}}`

func LocalInspectRootRead() (commercetool.ToolRef, string) {
	return InspectRef(), "Compare saved local displayed prices and saved business assessment availability. Use from:null only for this requested comparison. The server first finds exactly one complete eligible project, then inspects one complete page of two to five Amazon samples. Otherwise it shows available local choices. No ranking, sales or profit conclusion; local results cannot leave the system."
}

// LocalInspectInput derives the complete set of exact original refs. A valid
// but unsuitable sample page is not an error; stop at that truthful local
// list. Malformed proof is rejected instead of selecting any subset.
func LocalInspectInput(samples agent.Observation) (*agent.ObservationInput, error) {
	if samples.Tool != SamplesRef() {
		return nil, agent.ErrInvalid
	}
	o, err := parse(samples)
	if err != nil {
		return nil, err
	}
	if o.Status != "READY" || o.Incomplete || o.NextAvailable || len(o.Rows) < 2 || len(o.Rows) > 5 {
		return nil, nil
	}
	if !collection.ValidID(o.Proof.Project) {
		return nil, agent.ErrInvalid
	}
	candidates, items := map[string]bool{}, map[string]bool{}
	allAmazon := true
	for i, p := range o.Proof.Pins {
		c := p.Choice
		if p.Project != o.Proof.Project || p.Source != o.Rows[i].SourceKind || c == nil ||
			!collection.ValidID(c.CandidateID) || !collection.ValidID(c.LinkID) || c.ExpectedRevision < 1 ||
			len(c.EvidenceDigest) != 64 || !research.ValidSelection(c.Selection) || candidates[c.CandidateID] || items[c.Selection.ItemID] {
			return nil, agent.ErrInvalid
		}
		candidates[c.CandidateID], items[c.Selection.ItemID] = true, true
		allAmazon = allAmazon && p.Source == "amazon_data"
	}
	if !allAmazon {
		return nil, nil
	}
	refs, err := LocalRefs(samples)
	if err != nil {
		return nil, err
	}
	return &agent.ObservationInput{CallID: samples.CallID, Refs: refs}, nil
}

func sameLocalInput(expected, actual *agent.ObservationInput) bool {
	return expected != nil && actual != nil && expected.CallID == actual.CallID && slices.Equal(expected.Refs, actual.Refs)
}

// Present the owner's actual missing basis fields. These are the same
// declared fields the existing inspection checks, not an alternative price
// calculation, rank or market-evidence rule.
func missingQuoteFields(r row) []string {
	var gaps []string
	if r.Title == "" {
		gaps = append(gaps, "样本名称未记录或无法核实")
	}
	if r.Site == "" {
		gaps = append(gaps, "站点未记录")
	}
	if _, err := time.Parse(time.RFC3339, r.CapturedAt); err != nil {
		gaps = append(gaps, "采集时间无法核实")
	}
	if r.Price == nil {
		gaps = append(gaps, "展示报价未记录")
	}
	if r.Currency == "" {
		gaps = append(gaps, "币种未记录")
	}
	if r.PriceBasis != "displayed_listing_offer" && r.PriceBasis != "synthetic_listing_offer" {
		gaps = append(gaps, "报价口径无法核实")
	}
	if !declaredPackCount.MatchString(r.Pack) {
		gaps = append(gaps, "包装数量未记录或无法核实")
	}
	if !knownSalesUnit(r.Unit) {
		gaps = append(gaps, "销售单位未记录或无法核实")
	}
	// Preserve only the owner's known, business-readable gaps. Do not expose
	// arbitrary internal fact paths or infer missing values from its list.
	for _, field := range r.Gaps {
		label := map[string]string{
			"sales": "无销量证据", "market_demand": "无市场需求证据",
			"shipping": "无运费证据", "commission": "无佣金证据",
			"tax": "无税费证据", "landed_cost": "无到岸成本证据",
			"rating": "缺评分证据", "reviewCount": "缺评价数量证据",
			"variants": "缺规格变体资料", "availability": "缺可售状态证据",
		}[strings.TrimPrefix(field, "observation.")]
		if label != "" && !slices.Contains(gaps, label) {
			gaps = append(gaps, label)
		}
	}
	return gaps
}

// The original bounded assessment inventory distinguishes a supported lookup
// from a verified saved scenario. Never turn a missing/partial inventory into
// a negative business decision, or a CURRENT scenario into a valid quote.
func localAssessmentInventory(r row) string {
	current := func() string {
		return "已找到 " + strconv.Itoa(r.CurrentSaved) + " 份适用于当前候选的经营评估"
	}
	switch r.AssessmentState {
	case "CURRENT_AVAILABLE":
		if r.CurrentSaved > 0 {
			return current()
		}
	case "HISTORICAL_ONLY":
		return "仅找到历史经营评估，不作当前依据"
	case "NO_VISIBLE_SAVED_ASSESSMENT":
		return "未找到可见的已保存经营评估"
	case "LOOKUP_INCOMPLETE":
		if r.CurrentSaved > 0 {
			return current() + "，但存档未查全"
		}
		return "经营评估存档未查全，不能判断是否已有当前评估"
	}
	return "本次无法核验经营评估"
}

// DescribeLocalInspection is called only after the complete original owner
// lineage is reauthorized. Use the existing inspect labels, never serialize a
// private row, proof, assessment conditions/amounts, or invent missing facts.
func DescribeLocalInspection(discovery, samples, inspected agent.Observation) (string, error) {
	sampleInput, err := LocalSamplesInput(discovery)
	if err != nil || !sameLocalInput(sampleInput, samples.ObservationInput) {
		return "", agent.ErrInvalid
	}
	inspectInput, err := LocalInspectInput(samples)
	if err != nil || inspected.Tool != InspectRef() || !sameLocalInput(inspectInput, inspected.ObservationInput) {
		return "", agent.ErrInvalid
	}
	o, err := parse(inspected)
	if err != nil || len(o.Rows) != len(inspectInput.Refs) ||
		o.Status != "READY" && o.Status != "COMPARISON_BASIS_DIFFERS" && o.Status != "PRICE_BASIS_INCOMPLETE" {
		return "", agent.ErrInvalid
	}
	title, err := DescribeSource(discovery, "s1")
	if err != nil {
		return "", err
	}
	refs, err := LocalRefs(inspected)
	if err != nil {
		return "", err
	}
	parts := make([]string, 0, len(refs))
	for i, ref := range refs {
		label, err := DescribeSource(inspected, ref)
		if err != nil {
			return "", err
		}
		r := o.Rows[i]
		if r.SourceKind != "amazon_data" {
			return "", agent.ErrInvalid
		}
		if r.Price == nil {
			if r.Currency != "" {
				label += "（币种 " + r.Currency + "）"
			}
			switch r.PriceBasis {
			case "synthetic_listing_offer":
				label += "（合成样例展示价口径）"
			case "displayed_listing_offer":
				label += "（采集时展示价口径）"
			}
		}
		if gaps := missingQuoteFields(r); len(gaps) > 0 {
			label += "（" + strings.Join(gaps, "、") + "）"
		}
		label += "；经营评估：" + localAssessmentInventory(r)
		parts = append(parts, label)
	}
	status := ""
	if o.Status == "COMPARISON_BASIS_DIFFERS" || slices.Contains(o.Warnings, "COMPARISON_BASIS_DIFFERS") {
		status += "样本的报价比较口径不同，只能分别列出原展示价。"
	}
	if o.Status == "PRICE_BASIS_INCOMPLETE" || slices.Contains(o.Warnings, "PRICE_BASIS_INCOMPLETE") {
		status += "部分报价口径字段不完整或无法核实。"
	}
	if o.Status == "READY" {
		status = "所保存的展示价在站点、币种、报价口径、采集日、包装数量和销售单位这些已知字段上口径一致。"
	}
	return title + "。本地保存的报价观察：" + strings.Join(parts, "；") + "。" + status +
		" 未将本地查询结果发送给模型。不代表相同商品、运费或优惠一致，也不是实际成交价、销售量、需求、成本、盈利或市场整体情况；不据此排名或给出选品推荐。" +
		" 本次未核实市场需求变化、竞争程度和实际采购报价。验证市场机会仍需获准的同范围多时点观察及竞争样本，评分和评价数量也不代表销量。即使已有当前经营评估，也只是已保存的情景假设，不代表条件齐全或真正盈利。" +
		" 下一步：在市场调研的同一项目中进入智能选品，打开对应候选的「经营评估」。有相应操作权限时，核对已有当前记录后可「查看并使用此记录中的条件」，历史或不完整记录需重新核实；无有效条件则「填写经营假设」。补齐指定 SKU、数量、有效采购报价及运费、平台费、税费、广告、汇率和退款等适用条件，不能把起价或缺项当作采购成本或零值来计算利润及保本价。由本人复核理由，再选择批准测试或放弃商品；不自动生成自有商品、采购或刊登。", nil
}
