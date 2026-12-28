package testrates

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	table "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

var (
	openAIMarkdown = goldmark.New(goldmark.WithExtensions(extension.Table)).Parser()
	openAISlug     = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*$`)
)

// A dated request can locate a candidate public page. Only the explicit
// default snapshot on that page can authorize the alias-to-date mapping.
func openAIDated(slug, id string) bool {
	suffix, ok := strings.CutPrefix(id, slug+"-")
	if !ok || len(suffix) != len(time.DateOnly) {
		return false
	}
	_, err := time.Parse(time.DateOnly, suffix)
	return err == nil
}

func (r *priceScope) openAIPrice(doc []byte, model string) (Price, bool) {
	if len(model) > 128 || !openAISlug.MatchString(model) {
		return Price{}, false
	}
	return r.openAIRow(parseOpenAI(doc), model)
}

func (r *priceScope) openAIRow(md openAIDoc, model string) (Price, bool) {
	heading := md.heading(3, "Standard pricing data")
	if heading == nil {
		return Price{}, false
	}
	tier := heading.PreviousSibling()
	if tier == nil || tier.Kind() != ast.KindParagraph || md.raw(tier) != "Standard" {
		return Price{}, false
	}
	unit := tier.PreviousSibling()
	if unit == nil || (unit.Kind() != ast.KindCodeBlock && unit.Kind() != ast.KindParagraph) || md.raw(unit) != "Prices per 1M tokens." {
		return Price{}, false
	}
	var p Price
	n := heading.NextSibling()
	for i, fields := range [][]string{
		{
			"Model", "Short context input", "Short context output", "Short context cached input",
			"Short context 30m write", "Short context 12h write", "Long context input", "Long context output",
			"Long context cached input", "Long context 30m write", "Long context 12h write",
		},
		{"Model", "Input", "Output", "Cached input"},
	} {
		rows := md.rows(n, fields...)
		if len(rows) == 0 {
			return Price{}, false
		}
		for _, row := range rows {
			slug := row["Model"]
			if i == 0 {
				slug = strings.TrimSuffix(slug, " (<272K context length)")
			}
			if !openAISlug.MatchString(slug) {
				return Price{}, false
			}
			if slug != model && !openAIDated(slug, model) {
				continue
			}
			if p.Model != "" {
				return Price{}, false
			}
			input, inOK := dollars(row[fields[1]])
			output, outOK := dollars(row[fields[2]])
			cached, cacheOK := dollars(row[fields[3]])
			if !inOK || !outOK || (!cacheOK && row[fields[3]] != "-") || cached > input {
				return Price{}, false
			}
			p = Price{Provider: "openai", Model: slug, Input: input, Output: output, Cached: cached}
			if i == 1 {
				r.maxInput = untieredInputLimit
			} else {
				for _, col := range []string{"Short context 30m write", "Short context 12h write", "Long context 30m write", "Long context 12h write"} {
					if row[col] != "-" {
						r.cacheWriteRequired = true
					}
				}
				if md.standardShortTier(unit, row) {
					r.maxInput = 272_000
					r.shortWrite, _ = dollars(row["Short context 30m write"])
					twelve, _ := dollars(row["Short context 12h write"])
					r.cacheWritePair = r.shortWrite > 0 && twelve > 0
				}
			}
		}
		n = n.NextSibling()
	}
	if extraTable(n) {
		return Price{}, false
	}
	return p, p.Model != ""
}

// Require the explicit inclusive input boundary in the Standard section,
// including cached tokens. A model label alone is not a pricing rule.
func (md openAIDoc) standardShortTier(unit ast.Node, row map[string]string) bool {
	const prefix = "For models and service tiers with **Long** rates"
	const rule = prefix + ", use **Short** for requests with up to 272,000 input tokens, including cached input. Above 272,000 input tokens, Long rates apply to all input and output tokens in that request."
	n := unit.PreviousSibling()
	if n != nil && n.Kind() == ast.KindParagraph && md.raw(n) == "Speed" {
		n = n.PreviousSibling()
	}
	if n == nil || n.Kind() != ast.KindParagraph || md.raw(n) != rule || bytes.Count(md.source, []byte(prefix)) != 1 {
		return false
	}
	longInput, inOK := dollars(row["Long context input"])
	_, outOK := dollars(row["Long context output"])
	for _, key := range []string{"cached input", "30m write", "12h write"} {
		short, long := row["Short context "+key], row["Long context "+key]
		if short == "-" && long == "-" {
			continue
		}
		_, shortOK := dollars(short)
		rate, longOK := dollars(long)
		if !shortOK || !longOK || key == "cached input" && rate > longInput {
			return false
		}
	}
	return inOK && outOK
}

func dollars(value string) (int64, bool) {
	amount, ok := strings.CutPrefix(value, "$")
	if !ok {
		return 0, false
	}
	return micros(amount)
}

func (r *priceScope) verifyOpenAI(p Price, detail []byte, model string) (Price, bool) {
	return r.verifyOpenAICard(p, parseOpenAI(detail), model)
}

func (r *priceScope) verifyOpenAICard(p Price, md openAIDoc, model string) (Price, bool) {
	if p.Provider != "openai" || !openAISlug.MatchString(p.Model) {
		return Price{}, false
	}
	snapshot, explicit, ok := md.modelSnapshotEvidence(p.Model, r.vision, "text")
	if !ok || (model != p.Model && model != snapshot) || !md.responses() || !md.sameRates(p, r) {
		return Price{}, false
	}
	r.modalities.snapshot = snapshot
	if explicit {
		r.confirmedSnapshot = snapshot
		r.commerceLimits = md.commerceModelLimits(p.Model, snapshot)
		r.explicitCacheEligible = r.cacheWritePair && r.commerceLimits != (OpenAIModelLimits{}) && md.explicitCacheGeneration(p.Model)
	}
	r.modalities.abilities.Text = true
	_, r.modalities.abilities.Vision = md.textModel(p.Model, true)
	p.Model = model
	p.Snapshot = ""
	if snapshot != model {
		p.Snapshot = snapshot
	}
	return p, true
}

type openAIDoc struct {
	source []byte
	root   ast.Node
}

func parseOpenAI(doc []byte) openAIDoc {
	return openAIDoc{doc, openAIMarkdown.Parse(text.NewReader(doc))}
}

// ImageTokenRate is the Standard direct Images rate in micro-USD per
// million tokens. Never treat any dimension as a fixed per-image price.
type ImageTokenRate struct {
	TextInput   int64 `json:"textInput"`
	ImageInput  int64 `json:"imageInput"`
	ImageOutput int64 `json:"imageOutput"`
}

func openAIImageCandidates(doc []byte) map[string]ImageTokenRate {
	const marker = `<a id="image-generation"></a>`
	if bytes.Count(doc, []byte(marker)) != 1 {
		return nil
	}
	prefix, body, _ := bytes.Cut(doc, []byte(marker))
	if !strings.HasSuffix(strings.TrimSpace(string(prefix)), "\nPrices per 1M tokens unless noted.") {
		return nil
	}
	body, _, _ = bytes.Cut(body, []byte(`<a id="`))
	md := parseOpenAI(body)
	n := md.root.FirstChild()
	for _, label := range []string{"Images", "Speed", "Standard", "Grouped Pricing Table data"} {
		if n == nil || md.raw(n) != label {
			return nil
		}
		n = n.NextSibling()
	}
	// The separate Batch table is never an alternative Standard price.
	if n == nil || extraTable(n.NextSibling()) {
		return nil
	}
	for section := n.NextSibling(); section != nil; section = section.NextSibling() {
		if md.raw(section) == "Standard" {
			return nil
		}
	}
	type modalities struct {
		rate     ImageTokenRate
		conflict bool
	}
	candidates := make(map[string]modalities)
	for _, row := range md.rows(n, "Model", "Modality", "Input", "Output", "Cached input") {
		id := row["Model"]
		if !openAISlug.MatchString(id) {
			continue
		}
		m := candidates[id]
		in, okIn := dollars(row["Input"])
		out, okOut := dollars(row["Output"])
		cached, okCached := dollars(row["Cached input"])
		if !okIn || !okCached || cached > in {
			m.conflict = true
		}
		switch {
		case row["Modality"] == "Image" && okOut && m.rate.ImageInput == 0:
			m.rate.ImageInput, m.rate.ImageOutput = in, out
		case row["Modality"] == "Text" && row["Output"] == "-" && m.rate.TextInput == 0:
			m.rate.TextInput = in
		default:
			m.conflict = true
		}
		candidates[id] = m
	}
	out := make(map[string]ImageTokenRate)
	for id, v := range candidates {
		if v.rate.ImageInput > 0 && v.rate.TextInput > 0 && !v.conflict {
			out[id] = v.rate
		}
	}
	return out
}

func (md openAIDoc) raw(n ast.Node) string {
	if n == nil || n.Type() != ast.TypeBlock {
		return ""
	}
	return strings.TrimSpace(string(n.Lines().Value(md.source)))
}

func (md openAIDoc) heading(level int, title string) ast.Node {
	var section ast.Node
	for n := md.root.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok && h.Level == level && md.raw(h) == title {
			if section != nil {
				return nil
			}
			section = n
		}
	}
	return section
}

func extraTable(n ast.Node) bool {
	for ; n != nil && n.Kind() != ast.KindHeading; n = n.NextSibling() {
		if n.Kind() == table.KindTable {
			return true
		}
	}
	return false
}

// Bind by header, never by position. GFM can silently discard surplus cells
// and synthesize missing ones, neither of which is safe for a rate table.
func (md openAIDoc) rows(n ast.Node, fields ...string) []map[string]string {
	if n == nil || n.Kind() != table.KindTable {
		return nil
	}
	var keys []string
	var rows []map[string]string
	for r := n.FirstChild(); r != nil; r = r.NextSibling() {
		if r.ChildCount() != len(fields) {
			return nil
		}
		row := map[string]string{}
		i := 0
		for c := r.FirstChild(); c != nil; c = c.NextSibling() {
			v := md.raw(c)
			if v == "" || c.Lines().Len() != 1 {
				return nil
			}
			if c.NextSibling() == nil {
				rest, _, _ := bytes.Cut(md.source[c.Lines().At(0).Stop:], []byte("\n"))
				if strings.TrimSpace(string(rest)) != "|" {
					return nil
				}
			}
			if r == n.FirstChild() {
				if !slices.Contains(fields, v) || slices.Contains(keys, v) {
					return nil
				}
				keys = append(keys, v)
			} else {
				row[keys[i]] = v
			}
			i++
		}
		if r != n.FirstChild() {
			rows = append(rows, row)
		}
	}
	return rows
}

func (md openAIDoc) textModel(slug string, vision bool) (string, bool) {
	return md.modelSnapshot(slug, vision, "text")
}

func (md openAIDoc) modelSnapshot(slug string, vision bool, output string) (string, bool) {
	snapshot, _, ok := md.modelSnapshotEvidence(slug, vision, output)
	return snapshot, ok
}

func (md openAIDoc) modelDetails(slug string) map[string]string {
	found := false
	for n := md.root.FirstChild(); n != nil; n = n.NextSibling() {
		if n.Kind() == ast.KindParagraph && strings.HasPrefix(md.raw(n), "Status:") {
			status, _, _ := strings.Cut(md.raw(n), "\n")
			if strings.TrimSpace(status) != "Status: Deprecated" {
				return nil
			}
		}
		if n.Kind() == ast.KindParagraph && strings.HasPrefix(md.raw(n), "Model ID:") {
			if found || md.raw(n) != "Model ID: `"+slug+"`" {
				return nil
			}
			found = true
		}
	}
	h := md.heading(2, "Model details")
	if !found || h == nil || h.NextSibling() == nil || h.NextSibling().Kind() != ast.KindList {
		return nil
	}
	details := map[string]string{}
	for item := h.NextSibling().FirstChild(); item != nil; item = item.NextSibling() {
		key, tail, _ := strings.Cut(md.raw(item.FirstChild()), ":")
		if key != "Default snapshot" && key != "Input modalities" && key != "Output modalities" {
			continue
		}
		value, ok := strings.CutPrefix(tail, " ")
		if _, dup := details[key]; dup || !ok || value == "" || item.ChildCount() != 1 {
			return nil
		}
		details[key] = value
	}
	return details
}

func (md openAIDoc) modelSnapshotEvidence(slug string, vision bool, output string) (string, bool, bool) {
	details := md.modelDetails(slug)
	if !slices.Contains(strings.Split(details["Input modalities"], ", "), "text") || details["Output modalities"] != output {
		return "", false, false
	}
	if vision && !slices.Contains(strings.Split(details["Input modalities"], ", "), "image") {
		return "", false, false
	}
	raw := details["Default snapshot"]
	if raw == "" && output == "image" {
		return "", false, false
	}
	if raw == "" {
		return slug, false, true
	}
	if raw == "`"+slug+"`" {
		return slug, true, true
	}
	id := strings.Trim(raw, "`")
	valid := raw == "`"+id+"`" && openAIDated(slug, id)
	return id, valid, valid
}

func (md openAIDoc) responses() bool {
	return md.endpoint("Responses", "`v1/responses`")
}

func (md openAIDoc) endpoint(name, route string) bool {
	return md.endpointSupport(name, route) == "Supported"
}

func (md openAIDoc) endpointSupport(name, route string) string {
	h := md.heading(2, "Endpoints")
	if h == nil || h.NextSibling() == nil || extraTable(h.NextSibling().NextSibling()) {
		return ""
	}
	var support string
	for _, row := range md.rows(h.NextSibling(), "Endpoint", "Route", "Support") {
		byName := row["Endpoint"] == name
		byRoute := row["Route"] == route
		if byName || byRoute {
			if support != "" || !byName || !byRoute {
				return ""
			}
			support = row["Support"]
		}
	}
	return support
}

func (md openAIDoc) sameRates(p Price, scope *priceScope) bool {
	pricing, h := md.heading(2, "Pricing"), md.heading(3, "Text tokens")
	if pricing == nil || h == nil {
		return false
	}
	parent := h.PreviousSibling()
	for parent != nil && parent.Kind() != ast.KindHeading {
		parent = parent.PreviousSibling()
	}
	if parent != pricing {
		return false
	}
	if scope.vision {
		// Only admit the unified Responses input meter. Separate image
		// token prices or per-image surcharges need a different meter.
		for n := h.NextSibling(); n != nil; n = n.NextSibling() {
			if section, ok := n.(*ast.Heading); ok {
				if section.Level <= 2 {
					break
				}
				if section.Level != 3 || md.raw(n) != "Pricing notes" {
					return false
				}
			}
		}
	}
	n := h.NextSibling()
	if n != nil && n.Kind() == ast.KindParagraph && md.raw(n) == "Standard rates for `"+p.Model+"` (short context)." {
		if scope.maxInput == untieredInputLimit {
			scope.maxInput = 0
		}
		n = n.NextSibling()
	}
	seen := map[string]int64{}
	for _, row := range md.rows(n, "Metric", "Price", "Unit") {
		metric := row["Metric"]
		amount, ok := dollars(row["Price"])
		if !ok || seen[metric] != 0 || row["Unit"] != "1M tokens" {
			return false
		}
		switch metric {
		case "Input", "Output", "Cached input", "Cache writes":
			seen[metric] = amount
		default:
			return false
		}
	}
	if write, ok := seen["Cache writes"]; ok {
		scope.cacheWriteRequired = true
		scope.cacheWritePair = scope.cacheWritePair && write == scope.shortWrite
	} else {
		scope.cacheWritePair = false
	}
	return p.Input > 0 && p.Output > 0 && seen["Input"] == p.Input && seen["Output"] == p.Output && seen["Cached input"] == p.Cached && !extraTable(n.NextSibling())
}
