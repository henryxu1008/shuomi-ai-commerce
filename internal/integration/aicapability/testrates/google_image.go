package testrates

import (
	"regexp"
	"strconv"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"golang.org/x/net/html"
)

// The Gemini standard table and its image-token footnote must agree. The
// approximate per-image figures in the table are not settlement prices.
var (
	googleImageIn       = regexp.MustCompile(`^\$([0-9.]+) \(text */ *image(?:/video)?\)(?:, equivalent to \$[0-9.]+ per image\*)?$`)
	googleImageOut      = regexp.MustCompile(`^\$([0-9.]+) \(text and thinking\) \$([0-9.]+) \(images\) Equivalent to (?:\$[0-9.]+ per [0-9.K/]+ (?:resolution )?image\*?[,\.]? *(?:and )?)+$`)
	googleSinglePrice   = regexp.MustCompile(`^\$([0-9.]+) per image\*$`)
	googleSeparateText  = regexp.MustCompile(`Text output is priced at \$([0-9.]+) per 1M tokens `)
	googleImageFootnote = regexp.MustCompile(`Image output is priced at \$([0-9.]+) per 1,000,000 tokens(?:\.| \(Standard\))`)
	googleImageCount    = regexp.MustCompile(`Output images (?:at 1K \(1024x1024px\)|up to 1024x1024px|from 1024x1024px \(1K\) and up to 2048x2048px \(2K\)) consume ([1-9][0-9]{0,5}|[1-9][0-9]?,[0-9]{3}) tokens `)
)

func googleImages(doc []byte) []ai.PresetImage {
	source := string(doc)
	if strings.Count(source, "\n# Gemini Developer API pricing\n") != 1 {
		return nil
	}
	var result []ai.PresetImage
	seen := map[string]int{}
	for _, section := range strings.Split(source, "\n## ")[1:] {
		ids := geminiModel.FindAllStringSubmatch(section, -1)
		if len(ids) != 1 || ids[0][1] != ids[0][2] || !ai.ValidRegisteredPlatformTextModel(ids[0][1]) {
			continue
		}
		model := ids[0][1]
		seen[model]++
		if !strings.HasSuffix(strings.SplitN(section, "\n", 2)[0], "{#"+model+"}") {
			continue
		}
		r, n, ok := googleImageRate(section)
		if !ok {
			continue
		}
		for _, kind := range []string{"generation", "editing"} {
			// One 1K image. Input and thoughts are estimates, not vendor caps.
			u := ai.BillableModelUsage{MappingVersion: ai.PresetImageTokensV1, Complete: true, InputText: 4096, OutputText: 2048, OutputImage: n}
			if kind == "editing" {
				u.InputImage = 4096
			}
			item := ai.PresetImage{Provider: "google", Model: model, Ability: kind, Variant: "google-1k", Rates: r, Bound: u}
			if item.Valid() {
				result = append(result, item)
			}
		}
	}
	unique := result[:0]
	for _, row := range result {
		if seen[row.Model] == 1 {
			unique = append(unique, row)
		}
	}
	return unique
}

func googleImageRate(section string) (ai.OfficialModelRates, int64, bool) {
	var none ai.OfficialModelRates
	before, tail, ok := strings.Cut(section, "\nStandard\n\n<table>")
	if !ok || strings.Count(section, "\nStandard\n") != 1 {
		return none, 0, false
	}
	raw, _, closed := strings.Cut(tail, "</table>")
	if !closed || strings.Contains(raw, "<table") {
		return none, 0, false
	}
	root, err := html.Parse(strings.NewReader("<table>" + raw + "</table>"))
	if err != nil {
		return none, 0, false
	}
	var rows [][]string
	for node := range root.Descendants() {
		if node.Type == html.ElementNode && node.Data == "table" {
			rows = rawTable(node)
			break
		}
	}
	if len(rows) < 3 || strings.Join(rows[0], "|") != "Feature|Free Tier|Paid Tier, per 1M tokens in USD" ||
		len(rows[1]) != 3 || len(rows[2]) != 3 || rows[1][0] != "Input price" || rows[2][0] != "Output price" {
		return none, 0, false
	}
	for _, row := range rows[3:] {
		if len(row) != 3 || row[0] != "Used to improve our products" && !strings.HasPrefix(row[0], "Grounding with Google ") {
			return none, 0, false
		}
	}
	note := strings.Join(strings.Fields(section[strings.LastIndex(section, "</table>")+8:]), " ")
	price := googleImageFootnote.FindAllStringSubmatch(note, -1)
	count := googleImageCount.FindAllStringSubmatch(note, -1)
	in := googleImageIn.FindStringSubmatch(rows[1][2])
	if len(price) != 1 || len(count) != 1 || in == nil {
		return none, 0, false
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(count[0][1], ",", ""), 10, 64)
	if err != nil || n <= 0 {
		return none, 0, false
	}
	r := ai.OfficialModelRates{InputText: amount(in[1]), InputImage: amount(in[1]), OutputImage: amount(price[0][1])}
	if out := googleImageOut.FindStringSubmatch(rows[2][2]); out != nil && r.OutputImage == amount(out[2]) {
		r.OutputText = amount(out[1])
	} else if per := googleSinglePrice.FindStringSubmatch(rows[2][2]); per != nil {
		// Legacy layout publishes the text component above the table and
		// rounds the one-image display price to three decimal places.
		text := googleSeparateText.FindAllStringSubmatch(strings.Join(strings.Fields(before), " "), -1)
		if len(text) != 1 || r.OutputImage <= 0 || r.OutputImage > 1e12 || (r.OutputImage*n+500000000)/1000000000*1000 != amount(per[1]) {
			return none, 0, false
		}
		r.OutputText = amount(text[0][1])
	}
	return r, n, r.OutputText > 0 && r.OutputImage > 0 && r.InputText > 0
}
