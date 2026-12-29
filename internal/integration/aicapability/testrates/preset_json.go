package testrates

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	strictjson "sigs.k8s.io/json"
)

var kimiTable = regexp.MustCompile("(?s)groups:\\[\\{title:\x60基础 tokens\x60,span:2\\},\\{title:\x60上下文缓存\x60,span:1\\}\\],columns:\\[\\{title:\x60模型\x60,width:\x60[0-9]+%\x60\\},\\{title:\x60输入\x60,width:\x60[0-9]+%\x60\\},\\{title:\x60输出\x60,width:\x60[0-9]+%\x60\\},\\{title:_jsx\\(Tooltip,\\{tip:\x60[^\x60]+\x60,children:\x60缓存命中\x60\\}\\),width:\x60[0-9]+%\x60\\}\\],rows:\\[\\[(.*?)\\]\\]\\}")
var kimiRow = regexp.MustCompile("^\x60([a-z0-9.-]+)\x60,\x60¥([0-9.]+) / MTok\x60,\x60¥([0-9.]+) / MTok\x60,\x60¥([0-9.]+) / MTok\x60$")

// Parse literal data only. A separate cache-write fee disqualifies a table.
func (s *schedule) kimi(doc string) {
	if !strings.Contains(doc, "1 MTok = 1,000,000 tokens") {
		return
	}
	for _, m := range kimiTable.FindAllStringSubmatch(doc, -1) {
		for _, row := range strings.Split(m[1], "],[") {
			if r := kimiRow.FindStringSubmatch(row); r != nil {
				s.put(r[1], amount(r[2]), amount(r[3]), amount(r[4]), untieredInputLimit)
			}
		}
	}
}

// Decode only the first-party console's literal RSC data. No script execution,
// calls to its private APIs, browser state or client credentials.
func consoleData(doc []byte) string {
	root, e := html.Parse(bytes.NewReader(doc))
	if e != nil {
		return ""
	}
	var data strings.Builder
	for n := range root.Descendants() {
		if n.Type != html.ElementNode || n.Data != "script" || n.FirstChild == nil {
			continue
		}
		val, ok := strings.CutPrefix(n.FirstChild.Data, "self.__next_f.push([1,")
		if !ok {
			continue
		}
		val, ok = strings.CutSuffix(val, "])")
		var chunk string
		if !ok || json.Unmarshal([]byte(val), &chunk) != nil {
			return ""
		}
		data.WriteString(chunk)
	}
	return data.String()
}

func consoleModels(provider string, doc []byte) json.RawMessage {
	return consoleModelsPart(provider, consoleData(doc))
}

func consoleModelsPart(provider, raw string) json.RawMessage {
	p := `"data":{"models":`
	if provider == "grsai" {
		p = `"models":`
	}

	if strings.Count(raw, p) != 1 {
		return nil
	}
	_, tail, _ := strings.Cut(raw, p)
	var models json.RawMessage
	if json.NewDecoder(strings.NewReader(tail)).Decode(&models) != nil {
		return nil
	}
	return models
}

func (s *schedule) console(provider string, doc []byte) {
	models := consoleModels(provider, doc)
	if models == nil {
		return
	}
	if provider == "grsai" {
		s.grsai(models)
		return
	}
	var rows []struct {
		Type            string `json:"type"`
		Status          string `json:"status"`
		SubType         string `json:"subType"`
		ModelName       string `json:"modelName"`
		TargetModelName string `json:"targetModelName"`
		ContextLen      int64  `json:"contextLen"`
		Currency        string `json:"currency"`
		Pricing         []struct {
			Specification string `json:"specification"`
			Price         string `json:"price"`
			UnitOfGood    string `json:"unitOfGood"`
		} `json:"pricing"`
	}
	if !validDocumentJSON(models, &rows) {
		return
	}
	for _, row := range rows {
		if row.Type != "text" || row.Status != "normal" || row.SubType != "chat" || row.Currency != "¥" || row.ModelName != row.TargetModelName || len(row.Pricing) != 2 {
			continue
		}
		var input, output int64
		for _, cell := range row.Pricing {
			if cell.UnitOfGood != "/ M Tokens" {
				continue
			}
			switch cell.Specification {
			case "prompt":
				input = amount(cell.Price)
			case "completion":
				output = amount(cell.Price)
			}
		}
		s.put(row.ModelName, input, output, 0, row.ContextLen)
	}
}

// GRSai publishes credit units and top-up packages, not a unique CNY
// token tariff. Its public list may supply candidate IDs only.
func (s *schedule) grsai(models json.RawMessage) {
	var rows []struct {
		Name        string  `json:"name"`
		Type        string  `json:"type"`
		Closed      *bool   `json:"closeModel"`
		Maintenance *string `json:"maintenance"`
	}
	if !validDocumentJSON(models, &rows) {
		return
	}
	for _, row := range rows {
		if row.Type != "text" || row.Closed == nil || *row.Closed || row.Maintenance == nil || *row.Maintenance != "" || !validPublicID(row.Name) || s.seen[row.Name] {
			continue
		}
		s.seen[row.Name] = true
		s.candidates = append(s.candidates, row.Name)
	}
}

type routerPricing map[string]json.RawMessage

var usdPerToken = regexp.MustCompile(`^"(0|[1-9][0-9]*)(?:\.([0-9]{1,12}))?"$`)

func tokenMicros(v json.RawMessage) int64 {
	pieces := usdPerToken.FindSubmatch(v)
	if pieces == nil || len(pieces[1]) > 1 {
		return -1
	}
	// USD/token => USD/million tokens => micro-USD/million tokens.
	text := string(pieces[2]) + strings.Repeat("0", 12-len(pieces[2]))
	value, err := strconv.ParseInt(string(pieces[1])+text, 10, 64)
	if err != nil {
		return -1
	}
	return value
}
func (p routerPricing) rates() (int64, int64, int64) {
	cached := int64(0)
	for k, v := range p {
		switch k {
		case "prompt", "completion":
		case "input_cache_read":
			cached = tokenMicros(v)
		case "web_search", "image", "audio", "video", "audio_output", "image_output": // excluded by the text-only request
		default:
			if string(v) != "0" && string(v) != `"0"` {
				return -1, -1, -1
			}
		}
	}
	return tokenMicros(p["prompt"]), tokenMicros(p["completion"]), cached
}

type routerCard struct {
	ID            string `json:"id"`
	ContextLength int64  `json:"context_length"`
	Architecture  struct {
		Input  []string `json:"input_modalities"`
		Output []string `json:"output_modalities"`
	} `json:"architecture"`
	Pricing routerPricing `json:"pricing"`
}

func validDocumentJSON(data []byte, value any) bool {
	problems, err := strictjson.UnmarshalStrict(data, value, strictjson.DisallowDuplicateFields)
	return err == nil && len(problems) == 0
}
func RouterDirectoryHint(in, out []string) DirectoryHint {
	textIn, imageIn := slices.Contains(in, "text"), slices.Contains(in, "image")
	textOut, imageOut := slices.Contains(out, "text"), slices.Contains(out, "image")
	return DirectoryHint{Text: textOut && (len(in) == 0 || textIn), Vision: imageIn && textOut, Generation: textIn && imageOut, Editing: imageIn && imageOut}
}

// Separate image charges are not covered by the aggregate token meter.
func (p routerPricing) unifiedImageInput() bool {
	v, present := p["image"]
	return !present || string(v) == "0" || tokenMicros(v) == 0
}

func (s *schedule) router(raw []byte) {
	var list struct {
		Data []routerCard `json:"data"`
	}
	if !validDocumentJSON(raw, &list) {
		return
	}
	for _, m := range list.Data {
		if routerSlug.MatchString(m.ID) && s.hints != nil {
			h := RouterDirectoryHint(m.Architecture.Input, m.Architecture.Output)
			if prev, ok := s.hints[m.ID]; ok && prev != h {
				h = DirectoryHint{}
			}
			s.hints[m.ID] = h
		}
		if !routerSlug.MatchString(m.ID) || !hasText(m.Architecture.Input) || len(m.Architecture.Output) != 1 || !hasText(m.Architecture.Output) {
			continue
		}
		in, out, cache := m.Pricing.rates()
		s.put(m.ID, in, out, cache, m.ContextLength)
		if s.hints[m.ID].Vision && m.Pricing.unifiedImageInput() {
			s.admitVision(m.ID)
		}
	}
}
func hasText(items []string) bool {
	for _, m := range items {
		if m == "text" {
			return true
		}
	}
	return false
}
func routerMatches(o *Observation, doc []byte) bool {
	var envelope struct {
		Data struct {
			ID        string `json:"id"`
			Endpoints []struct {
				Model         string          `json:"model_id"`
				Provider      string          `json:"provider_name"`
				Tag           string          `json:"tag"`
				Tier          json.RawMessage `json:"service_tier"`
				Status        *int            `json:"status"`
				ContextLength int64           `json:"context_length"`
				Parameters    []string        `json:"supported_parameters"`
				MaxPrompt     *int64          `json:"max_prompt_tokens"`
				Pricing       routerPricing   `json:"pricing"`
			} `json:"endpoints"`
		} `json:"data"`
	}
	if !validDocumentJSON(doc, &envelope) || envelope.Data.ID != o.Model {
		return false
	}
	author, _, _ := strings.Cut(o.Model, "/")
	matched := false
	for _, ep := range envelope.Data.Endpoints {
		if ep.Tag != author && !strings.HasPrefix(ep.Tag, author+"/") {
			continue
		}
		if !slices.Contains(ep.Parameters, "max_tokens") || matched || ep.Tag != author || !strings.EqualFold(ep.Provider, author) || ep.Model != o.Model || ep.Status == nil || *ep.Status != 0 || string(ep.Tier) != "null" {
			return false
		}
		in, out, cache := ep.Pricing.rates()
		if in != o.Input || out != o.Output || cache != o.Cached || o.VisionInput && !ep.Pricing.unifiedImageInput() {
			return false
		}
		o.EnterpriseMaxInput = min(o.EnterpriseMaxInput, ep.ContextLength)
		if ep.MaxPrompt != nil {
			o.EnterpriseMaxInput = min(o.EnterpriseMaxInput, *ep.MaxPrompt)
		}
		matched = true
	}
	return matched && o.EnterpriseMaxInput >= 4096
}
