package testrates

import (
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
)

// Never send a private identifier to a documentation endpoint. A dated
// snapshot must be the published default for the matching public price.
func imagePriceRow(rates map[string]ImageTokenRate, model string) (string, ImageTokenRate) {
	if r, found := rates[model]; found {
		return model, r
	}
	if len(model) > 11 {
		name := model[:len(model)-11]
		if r, found := rates[name]; found && openAIDated(name, model) {
			return name, r
		}
	}
	return "", ImageTokenRate{}
}

func (md openAIDoc) imageSnapshot(name, ability string, rate ImageTokenRate) (string, bool) {
	snapshot, ok := md.modelSnapshot(name, true, "image")
	if !ok || snapshot == "" || !md.imageTerms(ability, rate) {
		return "", false
	}
	return snapshot, true
}

// A missing default is inconclusive only on the correct model card with
// matching modalities, endpoint and price. Never guess a dispatch snapshot.
func (md openAIDoc) missingImageSnapshot(name, ability string, rate ImageTokenRate) bool {
	details := md.modelDetails(name)
	if details["Default snapshot"] != "" || details["Output modalities"] != "image" {
		return false
	}
	inputs := strings.Split(details["Input modalities"], ", ")
	return slices.Contains(inputs, "image") && slices.Contains(inputs, "text") && md.imageTerms(ability, rate)
}

func (md openAIDoc) imageTerms(ability string, rate ImageTokenRate) bool {
	var ok bool
	switch ability {
	case "generation":
		ok = md.endpoint("Image generation", "`v1/images/generations`")
	case "editing":
		ok = md.endpoint("Image edit", "`v1/images/edits`")
	default:
		return false
	}
	if !ok {
		return false
	}
	// Some older, still published models have only a central Standard
	// table. If details supply a tariff, all three rates must agree.
	if md.heading(2, "Pricing") == nil {
		for n := md.root.FirstChild(); n != nil; n = n.NextSibling() {
			if n.Kind() == ast.KindHeading && (md.raw(n) == "Pricing" || strings.HasSuffix(md.raw(n), " tokens")) {
				return false
			}
		}
		return true
	}
	if !md.imageMetrics("Text tokens", rate.TextInput, 0) || !md.imageMetrics("Image tokens", rate.ImageInput, rate.ImageOutput) {
		return false
	}
	return true
}

func (md openAIDoc) imageMetrics(section string, input, output int64) bool {
	heading := md.heading(3, section)
	if heading == nil || heading.NextSibling() == nil {
		return false
	}
	parent := heading.PreviousSibling()
	for parent != nil {
		if h, ok := parent.(*ast.Heading); ok && h.Level <= 2 {
			break
		}
		parent = parent.PreviousSibling()
	}
	if parent != md.heading(2, "Pricing") || extraTable(heading.NextSibling().NextSibling()) {
		return false
	}
	seen := map[string]int64{}
	for _, row := range md.rows(heading.NextSibling(), "Metric", "Price", "Unit") {
		key := row["Metric"]
		amount, ok := dollars(row["Price"])
		if !ok || row["Unit"] != "1M tokens" || seen[key] != 0 || key != "Input" && key != "Output" && key != "Cached input" {
			return false
		}
		seen[key] = amount
	}
	return seen["Input"] == input && seen["Output"] == output && seen["Cached input"] <= input
}
