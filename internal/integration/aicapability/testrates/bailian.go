package testrates

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

func (r *priceScope) bailianPrice(doc []byte, model string) (Price, bool) {
	if model == "" {
		return Price{}, false
	}
	return r.bailianRow(bailianSheet(doc), model)
}

// Split the regional text tables once when previewing a whole directory.
// Lazily parse only tables actually mentioned by a requested model ID.
type bailianTab struct {
	text   string
	valid  bool
	parsed bool
	tables []*html.Node
}

func bailianSheet(doc []byte) []bailianTab {
	return bailianTokenTables(doc, false)
}

func bailianVisionSheet(doc []byte) []bailianTab {
	return bailianTokenTables(doc, true)
}

func bailianTokenTables(doc []byte, vision bool) []bailianTab {
	var tabs []bailianTab
	for _, section := range strings.Split("\n"+string(doc), "\n## ")[1:] {
		switch headingTitle(section) {
		case "文本生成-千问", "文本生成-千问-开源版", "文本生成-第三方模型":
		default:
			continue
		}
		for _, family := range strings.Split(section, "\n### ")[1:] {
			// These dedicated sections share the text category and sometimes
			// identical per-token columns. No model ID or series allowlist.
			title := headingTitle(family)
			if (title == "千问VL") != vision || vision && headingTitle(section) != "文本生成-千问" {
				continue
			}
			switch title {
			case "", "千问Omni", "千问Omni-Realtime", "千问OCR", "千问Audio", "Qwen-Audio",
				"Qwen-MT-Uni", "千问翻译模型", "千问数据挖掘模型", "千问深入研究模型", "通义晓蜜对话分析模型":
				continue
			}
			parts := strings.Split(family, `<Tab title="华北2（北京）">`)
			for _, part := range parts[1:] {
				tab, _, closed := strings.Cut(part, "</Tab>")
				valid := closed && len(parts) == 2 && strings.HasSuffix(strings.TrimSpace(parts[0]), "<Tabs>") && !strings.Contains(parts[0], "####")
				tabs = append(tabs, bailianTab{text: tab, valid: valid})
			}
		}
	}
	return tabs
}

func (r *priceScope) bailianRow(tabs []bailianTab, model string) (Price, bool) {
	var price Price
	for i := range tabs {
		tab := &tabs[i]
		if !strings.Contains(tab.text, model) {
			continue
		}
		if tab.valid && !tab.parsed {
			tab.tables, tab.valid = bailianTables(tab.text)
			tab.parsed = true
		}
		if !tab.valid {
			return Price{}, false
		}
		p, ok := r.bailianTabPrice(tab.tables, model)
		if !ok || price.Model != "" && p.Model != "" {
			return Price{}, false
		}
		if p.Model != "" {
			price = p
		}
	}
	return price, price.Model != ""
}

var (
	bailianAnchor       = regexp.MustCompile(` <span id="[A-Za-z0-9_-]+" />$`)
	bailianMore         = regexp.MustCompile(`^##### 更多模型 <span id="[A-Za-z0-9_-]+" />$`)
	bailianDiscountNote = regexp.MustCompile(`^<Note>\s*表中标注的限时折扣仅供参考，实际折扣以账单为准。\s*</Note>`)
)

// Outside the price cells even a plain Markdown heading can change the
// applicable tariff. Accept only direct tables and known document markers.
func bailianTables(tab string) ([]*html.Node, bool) {
	tab = strings.TrimSpace(bailianDiscountNote.ReplaceAllString(strings.TrimSpace(tab), ""))
	var tables []*html.Node
	for {
		raw, rest, closed := strings.Cut(tab, "</table>")
		if !closed || !strings.HasPrefix(raw, "<table>") && !strings.HasPrefix(raw, "<table ") || strings.Count(raw, "<table") != 1 {
			return nil, false
		}
		root, err := html.Parse(strings.NewReader(strings.ReplaceAll(raw, `\<`, "&lt;") + "</table>"))
		if err != nil {
			return nil, false
		}
		var table *html.Node
		for n := range root.Descendants() {
			if n.Parent == nil || n.Parent.Data != "body" || n.Type == html.TextNode && strings.TrimSpace(n.Data) == "" {
				continue
			}
			if n.Type != html.ElementNode || n.Data != "table" || table != nil {
				return nil, false
			}
			table = n
		}
		if table == nil {
			return nil, false
		}
		tables = append(tables, table)
		rest = strings.TrimSpace(rest)
		if rest == "" {
			return tables, true
		}
		heading, next, _ := strings.Cut(rest, "\n")
		if !bailianMore.MatchString(strings.TrimSpace(heading)) {
			return nil, false
		}
		tab = strings.TrimSpace(next)
	}
}

// A tab may mention a snapshot in an alias note without listing its price.
// Return an empty price for those, and fail the whole lookup on conflicts.
func (r *priceScope) bailianTabPrice(tables []*html.Node, model string) (Price, bool) {
	var price Price
	for _, table := range tables {
		rows := bailianRows(table)
		if rows == nil {
			return Price{}, false
		}
		for i, row := range rows {
			id, _, _ := strings.Cut(bailianCell(row[0]), ">")
			if strings.TrimSpace(id) != model || i > 0 && row[0] == rows[i-1][0] {
				continue
			}
			if price.Model != "" {
				return Price{}, false
			}
			var ok bool
			price, ok = r.bailianRowPrice(rows, i, model)
			if !ok {
				return Price{}, false
			}
		}
	}
	return price, true
}

func headingTitle(section string) string {
	line, _, _ := strings.Cut(section, "\n")
	return bailianAnchor.ReplaceAllString(strings.TrimSpace(line), "")
}

func bailianCell(n *html.Node) string {
	var b strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.ElementNode {
			switch child.Data {
			case "del", "s", "strike", "br", "script", "style":
				return ""
			}
		}
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return strings.TrimSpace(b.String())
}

// Expand MDX rowSpan={N} and colSpan={N}. Keep cell identity so a second
// model row cannot be mistaken for a continuation of the first price tier.
func bailianRows(table *html.Node) [][]*html.Node {
	return bailianGrid(table, 8)
}

func bailianGrid(table *html.Node, maxColumns int) [][]*html.Node {
	var trs []*html.Node
	for node := range table.Descendants() {
		if node.Type != html.ElementNode {
			continue
		}
		switch node.Data {
		case "table", "caption":
			return nil
		case "tr":
			trs = append(trs, node)
		}
	}
	rows := make([][]*html.Node, len(trs))
	for i, tr := range trs {
		for c := range tr.ChildNodes() {
			if c.Type != html.ElementNode {
				continue
			}
			if c.Data != "td" && c.Data != "th" {
				return nil
			}
			height, width := 1, 1
			for _, a := range c.Attr {
				if a.Key != "rowspan" && a.Key != "colspan" {
					continue
				}
				text := a.Val
				if strings.HasPrefix(text, "{") && strings.HasSuffix(text, "}") {
					text = text[1 : len(text)-1]
				}
				n, err := strconv.Atoi(text)
				if err != nil || n < 1 || n > 8 {
					return nil
				}
				if a.Key == "rowspan" {
					height = n
				} else {
					width = n
				}
			}
			col := 0
			for col < len(rows[i]) && rows[i][col] != nil {
				col++
			}
			if col+width > maxColumns || i+height > len(rows) || width > 1 && c.Data != "th" {
				return nil
			}
			for j := i; j < i+height; j++ {
				for len(rows[j]) < col+width {
					rows[j] = append(rows[j], nil)
				}
				for k := col; k < col+width; k++ {
					if rows[j][k] != nil {
						return nil
					}
					rows[j][k] = c
				}
			}
		}
		if len(rows[i]) < 3 || len(rows[i]) != len(rows[0]) {
			return nil
		}
		for _, c := range rows[i] {
			if c == nil || c.Data == "th" && (i > 1 || i == 1 && rows[0][0] != rows[1][0]) {
				return nil
			}
		}
	}
	return rows
}

func (r *priceScope) bailianRowPrice(rows [][]*html.Node, i int, model string) (Price, bool) {
	headers := rows[0]
	row := rows[i]
	if i == 0 || row[0].Data != "td" {
		return Price{}, false
	}
	labels := make([]string, len(headers))
	for j, h := range headers {
		if h.Data != "th" || row[j].Data != "td" {
			return Price{}, false
		}
		labels[j] = strings.Join(strings.Fields(bailianCell(h)), "")
	}
	if labels[0] != "模型ID（ModelID）" {
		return Price{}, false
	}
	end := len(labels)
	if strings.HasPrefix(labels[end-1], "免费额度") {
		end--
	}
	input := 1
	shared := false
	mode := labels[input] == "模式"
	if mode {
		switch bailianCell(row[input]) {
		case "非思考和思考模式", "思考与非思考（默认开启思考）":
			shared = true
		case "仅非思考模式":
		default:
			return Price{}, false
		}
		input++
	}
	limit := untieredInputLimit
	if labels[input] == "单次请求的输入Token范围" || labels[input] == "单次请求的输入Token数" {
		limit = bailianTiers(rows, i, input)
		if limit == 0 {
			return Price{}, false
		}
		input++
	} else if i+1 < len(rows) && rows[i+1][0] == row[0] {
		return Price{}, false
	}
	output := input + 1
	if output >= end || labels[input] != "输入单价（每百万Token）" {
		return Price{}, false
	}
	switch labels[output] {
	case "输出单价（每百万Token）":
	case "输出单价（每百万Token）>思维链+回答", "输出单价（每百万Token）>思维链和回答":
		if !mode {
			return Price{}, false
		}
	default:
		return Price{}, false
	}
	thinking := 0
	if headers[0] == rows[1][0] {
		if i < 2 || output+2 != end || headers[output] != headers[output+1] {
			return Price{}, false
		}
		for j, h := range rows[1] {
			if h.Data != "th" || j != output && j != output+1 && h != headers[j] {
				return Price{}, false
			}
		}
		a, b := bailianCell(rows[1][output]), bailianCell(rows[1][output+1])
		thinking = output + 1
		if b == "非思考模式" {
			thinking = output
			output++
			a, b = b, a
		}
		if a != "非思考模式" || b != "思考模式（思维链+回答）" {
			return Price{}, false
		}
	} else if output+1 != end {
		return Price{}, false
	}
	in, ok := bailianYuan(bailianCell(row[input]))
	out, okOut := bailianYuan(bailianCell(row[output]))
	if thinking != 0 {
		other, known := bailianYuan(bailianCell(row[thinking]))
		shared = known && other == out && (!mode || shared)
	}
	if ok && okOut && limit <= untieredInputLimit {
		r.maxInput = limit
		r.sharedMode = shared
	}
	return Price{Provider: "bailian", Model: model, Input: in, Output: out}, ok && okOut
}

var originalYuan = regexp.MustCompile(`^原价([0-9.]+)元(（限时[0-9]+(\.[0-9]+)?折）)?$`)

func bailianYuan(text string) (int64, bool) {
	if m := originalYuan.FindStringSubmatch(text); m != nil {
		return micros(m[1])
	}
	amount, ok := strings.CutSuffix(text, "元")
	if !ok {
		return 0, false
	}
	return micros(amount)
}

func bailianTiers(rows [][]*html.Node, i, col int) int64 {
	first := rows[i][0]
	var previous, limit int64
	for j := i; j < len(rows) && rows[j][0] == first; j++ {
		tier := bailianCell(rows[j][col])
		if tier == "无阶梯计价" || tier == "不区分阶梯" {
			if j == i && (j+1 == len(rows) || rows[j+1][0] != first) {
				return untieredInputLimit
			}
			return 0
		}
		low, high, ok := strings.Cut(tier, "<Token≤")
		if !ok || bailianTokenCount(low) != previous {
			return 0
		}
		upper := bailianTokenCount(high)
		if upper < 4096 || upper <= previous {
			return 0
		}
		if j == i {
			limit = upper
		}
		previous = upper
	}
	return limit
}

func bailianTokenCount(s string) int64 {
	factor := int64(1)
	if strings.HasSuffix(s, "K") {
		factor = 1000
		s = strings.TrimSuffix(s, "K")
	} else if strings.HasSuffix(s, "M") {
		factor = 1000000
		s = strings.TrimSuffix(s, "M")
	}
	n, err := strconv.ParseUint(s, 10, 30)
	if err != nil {
		return -1
	}
	return int64(n) * factor
}
