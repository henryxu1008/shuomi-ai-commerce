package testrates

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"golang.org/x/net/html"
)

// SiliconFlow labels even editing-only models as text-to-image in pricing.
// Only the operation reference can authorize sending a customer's input image.
// An unknown locale or schema must not make all models eligible for edits.
func siliconOperations(doc []byte) (map[string]bool, map[string]bool) {
	root, e := html.Parse(bytes.NewReader(doc))
	if e != nil {
		return nil, nil
	}
	var excluded, accepted string
	for node := range root.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		switch node.Data {
		case "strong":
			if text, ok := strings.CutSuffix(textCell(node), " 不支持此字段，其他模型为必填项。"); ok {
				if excluded != "" {
					return nil, nil
				}
				excluded = text
			}
		case "p":
			text := textCell(node)
			if !strings.HasPrefix(text, "输入图片列表，用于图生图或图片编辑场景。") {
				continue
			}
			if _, ids, ok := strings.Cut(text, "不同模型支持的图片张数不同："); ok {
				if accepted != "" {
					return nil, nil
				}
				accepted = strings.TrimSuffix(ids, "。")
			}
		}
	}
	noSize, edits := map[string]bool{}, map[string]bool{}
	for _, id := range strings.Split(strings.ReplaceAll(excluded, " 和 ", "、"), "、") {
		if !validPublicID(id) || noSize[id] {
			return nil, nil
		}
		noSize[id] = true
	}
	for _, part := range strings.Split(accepted, "，") {
		list, n, ok := strings.Cut(part, " 最多 ")
		limit, err := strconv.Atoi(strings.TrimSuffix(n, " 张"))
		if !ok || !strings.HasSuffix(n, " 张") || limit < 1 || err != nil {
			return nil, nil
		}
		for _, id := range strings.Split(list, "、") {
			if !validPublicID(id) || edits[id] {
				return nil, nil
			}
			edits[id] = true
		}
	}
	return noSize, edits
}

func siliconImages(doc, companion []byte) []ai.PresetImage {
	noSize, edits := siliconOperations(companion)
	if len(noSize) == 0 || len(edits) == 0 {
		return nil
	}
	var rows []struct {
		Type      string `json:"type"`
		Status    string `json:"status"`
		SubType   string `json:"subType"`
		Model     string `json:"modelName"`
		Target    string `json:"targetModelName"`
		Price     string `json:"price"`
		PriceUnit string `json:"priceUnit"`
		Currency  string `json:"currency"`
		Pricing   []struct {
			Unit  string `json:"unitOfGood"`
			Price string `json:"price"`
			Kind  string `json:"specification"`
		} `json:"pricing"`
	}
	const src = "siliconflow"
	raw := consoleData(doc)
	if !validDocumentJSON(consoleModelsPart(src, raw), &rows) {
		return nil
	}
	live := siliconRealTime(doc, raw)
	var out []ai.PresetImage
	for _, r := range rows {
		if r.Type != "image" || r.SubType != "text-to-image" && r.SubType != "image-to-image" || r.Status != "normal" || r.Model != r.Target || r.Currency != "¥" || len(r.Pricing) != 1 {
			continue
		}
		charge := r.Pricing[0]
		if r.PriceUnit != "/ Image" || charge.Unit != r.PriceUnit || charge.Kind != "image_cnt" || amount(charge.Price) != amount(r.Price) {
			continue
		}
		price := live[r.Model]
		if price <= 0 || price != amount(charge.Price) && (charge.Price != "0" || r.Price != "0") {
			continue
		}
		if noSize[r.Model] && edits[r.Model] {
			out = append(out, domesticItem("siliconflow", r.Model, "editing", "siliconflow-image-v1", price))
		} else if !noSize[r.Model] && !edits[r.Model] && r.SubType == "text-to-image" {
			out = append(out, domesticItem("siliconflow", r.Model, "generation", "siliconflow-image-v1", price))
		}
	}
	return out
}

// The commercial page can publish zero as a catalog placeholder. Its live
// component must then agree with the exact per-image price rendered for the ID.
func siliconRealTime(doc []byte, raw string) map[string]int64 {
	const key = `"pricingApiItems":`
	_, tail, ok := strings.Cut(raw, key)
	if !ok {
		return nil
	}
	offers := map[string]int64{}
	var parsed json.RawMessage
	var rows []struct {
		ID        string `json:"playgroundName"`
		Code      string `json:"componentCode"`
		Name      string `json:"componentZhCnName"`
		Condition string `json:"coordinateDesc"`
		Amount    string `json:"realTimePriceCnyUnit"`
		Unit      string `json:"unitZhCnName"`
	}
	if strings.Contains(tail, key) || json.NewDecoder(strings.NewReader(tail)).Decode(&parsed) != nil || !validDocumentJSON(parsed, &rows) {
		return offers
	}
	rates := map[string]int64{}
	for _, r := range rows {
		if _, seen := rates[r.ID]; seen || r.Code != "image-cnt" || r.Name != "生成图片" || r.Condition != "" || r.Unit != "图片" {
			rates[r.ID] = 0
			continue
		}
		rates[r.ID] = amount(r.Amount)
	}
	root, e := html.Parse(bytes.NewReader(doc))
	if e != nil {
		return offers
	}
	for row := range root.Descendants() {
		if row.Type != html.ElementNode || row.Data != "div" {
			continue
		}
		for _, attr := range row.Attr {
			if attr.Key != "id" || !strings.HasPrefix(attr.Val, "pricing-row-image-") {
				continue
			}
			model := row.FirstChild
			if model == nil || model.LastChild == nil || model.NextSibling == nil || model.NextSibling != row.LastChild {
				continue
			}
			id := textCell(model.LastChild)
			price, valid := strings.CutPrefix(textCell(row.LastChild), "生成图片每图片¥ ")
			if _, seen := offers[id]; !seen && valid && amount(price) == rates[id] {
				offers[id] = rates[id]
			} else {
				offers[id] = 0
			}
		}
	}
	return offers
}
