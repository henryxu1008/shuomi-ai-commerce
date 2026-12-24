package testrates

import (
	"regexp"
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
	for item := h.NextSibling().FirstChild(); item != nil; item = item.NextSibling() {
		raw := md.raw(item.FirstChild())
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
		default:
			continue
		}
		if !found || seen[kind] || item.ChildCount() != 1 {
			return zero
		}
		seen[kind] = true
		n := modelLimit(val)
		if n == 0 {
			return zero
		}
		switch kind {
		case "context":
			r.Context = n
		case "input":
			r.Input = n
		case "output":
			r.Output = n
		}
	}
	if r.Context == 0 || r.Input == 0 || r.Output == 0 || r.Input > r.Context || r.Output > r.Context {
		return zero
	}
	// An endpoint alone does not establish JSON schema support.
	feature := func(title string) (int, bool) {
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
		if h.NextSibling() == nil || h.NextSibling().Kind() != ast.KindList {
			return 0, false
		}
		n := 0
		for item := h.NextSibling().FirstChild(); item != nil; item = item.NextSibling() {
			if strings.Contains(md.raw(item.FirstChild()), "structured_outputs") {
				if md.raw(item.FirstChild()) != "structured_outputs" || item.ChildCount() != 1 {
					return 0, false
				}
				n++
			}
		}
		return n, true
	}
	supported, ok := feature("Supported features")
	if !ok || supported != 1 {
		return zero
	}
	if unsupported, valid := feature("Unsupported features"); !valid || unsupported != 0 {
		return zero
	}
	return r
}
