package testrates

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
)

// These independently published limits are never a pricing tier.
type OpenAIModelLimits struct{ Context, Input, Output int64 }

var modelLimitNumber = regexp.MustCompile(`^(?:[1-9][0-9]{0,8}|[1-9][0-9]{0,2}(?:,[0-9]{3}){1,3})$`)

func modelLimit(raw string) int64 {
	if !modelLimitNumber.MatchString(raw) {
		return 0
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(raw, ",", ""), 10, 64)
	if err != nil || n <= 0 || n > 1<<30 {
		return 0
	}
	return n
}

// Walk the complete section: a blank line, intervening paragraph or lower
// heading can split lists without ending the official fact's scope.
func commerceSectionBlocks(h ast.Node, visit func(ast.Node) bool) bool {
	level := h.(*ast.Heading).Level
	for block := h.NextSibling(); block != nil; block = block.NextSibling() {
		if next, ok := block.(*ast.Heading); ok && next.Level <= level {
			break
		}
		if !visit(block) {
			return false
		}
	}
	return true
}

// Recognize an assertion even in a block we cannot safely parse, such as a
// nested list, prose, or an additional table. Absence of a matching label is
// not a positive assertion; only the exact official list vocabulary qualifies.
func (md openAIDoc) commerceMentions(block ast.Node, markers ...string) bool {
	found := false
	strip := strings.NewReplacer("*", "", "`", "", "_", " ")
	_ = ast.Walk(block, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			raw := strings.ToLower(strings.Join(strings.Fields(md.raw(n)), " "))
			plain := strings.Join(strings.Fields(strip.Replace(raw)), " ")
			for _, marker := range markers {
				if strings.Contains(raw, marker) || strings.Contains(plain, marker) {
					found = true
					return ast.WalkStop, nil
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return found
}

// Only a single exact list field may assert a capacity or capability. A
// contradictory/ambiguous assertion in any other block invalidates the card.
func (md openAIDoc) commerceListFacts(h ast.Node, markers []string, visit func(string) bool) bool {
	listed := false
	ok := commerceSectionBlocks(h, func(block ast.Node) bool {
		if block.Kind() != ast.KindList {
			return !md.commerceMentions(block, markers...)
		}
		listed = true
		for item := block.FirstChild(); item != nil; item = item.NextSibling() {
			if md.commerceMentions(item, markers...) && (item.ChildCount() != 1 || !visit(md.raw(item.FirstChild()))) {
				return false
			}
		}
		return true
	})
	return listed && ok
}

// The same official card used by the rate reader must affirm fixed snapshot,
// text/Responses and structured output. Reject incomplete or conflicting
// limits instead of deriving any capacity from price.
func (md openAIDoc) commerceModelLimits(slug, snapshot string) OpenAIModelLimits {
	var zero OpenAIModelLimits
	confirmed, explicit, ok := md.modelSnapshotEvidence(slug, false, "text")
	if !ok || !explicit || confirmed != snapshot || !md.responses() {
		return zero
	}
	// Ordinary price lookup may still price a deprecated model; new commerce
	// configuration must not treat it as currently supported.
	for n := md.root.FirstChild(); n != nil; n = n.NextSibling() {
		if n.Kind() == ast.KindParagraph && strings.HasPrefix(md.raw(n), "Status:") {
			return zero
		}
	}
	h := md.heading(2, "Model details")
	if h == nil || h.NextSibling() == nil || h.NextSibling().Kind() != ast.KindList {
		return zero
	}
	var r OpenAIModelLimits
	seen := map[string]bool{}
	markers := []string{"context", "input token", "output token", "token limit", "snapshot", "input modalit", "output modalit", "structured", "json schema", "json-schema", "responses"}
	checkItem := func(raw string) bool {
		var val, kind string
		var found bool
		switch {
		case strings.Contains(raw, "context window"):
			val, found = strings.CutSuffix(raw, " context window")
			kind = "context"
		case strings.Contains(raw, "Maximum input tokens"):
			val, found = strings.CutPrefix(raw, "Maximum input tokens: ")
			kind = "input"
		case strings.Contains(raw, "max output tokens"):
			val, found = strings.CutSuffix(raw, " max output tokens")
			kind = "output"
		case strings.Contains(raw, "Default snapshot"):
			kind, found = "snapshot", raw == "Default snapshot: `"+snapshot+"`"
		case strings.Contains(raw, "Input modalities"):
			kind = "input-modalities"
			val, found = strings.CutPrefix(raw, "Input modalities: ")
			found = found && slices.Contains(strings.Split(val, ", "), "text")
		case strings.Contains(raw, "Output modalities"):
			kind, found = "output-modalities", raw == "Output modalities: text"
		}
		if !found || seen[kind] {
			return false
		}
		seen[kind] = true
		if kind == "snapshot" || kind == "input-modalities" || kind == "output-modalities" {
			return true
		}
		n := modelLimit(val)
		if n == 0 {
			return false
		}
		switch kind {
		case "context":
			r.Context = n
		case "input":
			r.Input = n
		case "output":
			r.Output = n
		}
		return true
	}
	if !md.commerceListFacts(h, markers, checkItem) || !seen["snapshot"] || !seen["input-modalities"] || !seen["output-modalities"] || r.Context == 0 || r.Input == 0 || r.Output == 0 || r.Input > r.Context || r.Output > r.Context {
		return zero
	}
	// The original endpoint parser admitted the first exact table. Never let
	// another relevant endpoint assertion after a lower heading contradict it.
	if h := md.heading(2, "Endpoints"); h == nil || !commerceSectionBlocks(h, func(block ast.Node) bool {
		return block == h.NextSibling() || !md.commerceMentions(block, "responses", "v1/responses")
	}) {
		return zero
	}
	// An endpoint alone does not establish JSON schema support.

	supported, ok := md.commerceFeatureCount("Supported features", []string{"structured", "json schema", "json-schema"}, "structured_outputs")
	if !ok || supported != 1 {
		return zero
	}
	if unsupported, valid := md.commerceFeatureCount("Unsupported features", []string{"structured", "json schema", "json-schema"}, "structured_outputs"); !valid || unsupported != 0 {
		return zero
	}
	return r
}

func (md openAIDoc) commerceFeatureCount(title string, markers []string, feature string) (int, bool) {
	var h ast.Node
	for n := md.root.FirstChild(); n != nil; n = n.NextSibling() {
		if head, ok := n.(*ast.Heading); ok && head.Level == 2 && md.raw(n) == title {
			if h != nil {
				return 0, false
			}
			h = n
		}
	}
	if h == nil {
		return 0, true
	}
	// A lower heading cannot change the polarity of features and
	// have the inherited outer heading certify their opposite.
	if !commerceSectionBlocks(h, func(block ast.Node) bool {
		return block.Kind() != ast.KindHeading || !md.commerceMentions(block, "supported features", "unsupported", "not supported", "not available")
	}) {
		return 0, false
	}
	count := 0
	ok := md.commerceListFacts(h, markers, func(raw string) bool {
		if raw != feature {
			return false
		}
		count++
		return true
	})
	return count, ok
}
