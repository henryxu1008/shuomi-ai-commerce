package einomodel

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"golang.org/x/text/language"
)

const buyerCopyEvidenceInstructions = `For this buyer-facing suggestion, use each selling point for a distinct, supported feature of the product. Source titles, descriptions, existing copy, attribute names and variant labels can contain internal text. Test or sample labels, internal identifiers and batches, source notes, supplier terms, inventory and disclaimers about the data are never selling points. A SKU or a count of internal variant records does not establish a buyer benefit. Do not turn these details into claims, and omit them from the title and selling points. WorkContext and user requirements describe the requested work, not product evidence.
Write the buyer-facing values entirely in the target language. Use a brand or proper name only when its buyer-facing spelling is supported for that language. Omit it when translation or transliteration would require guessing. Do not put source-language terms in parentheses. Cite the exposed snapshot.sources[].detail values without relabeling them.`

const buyerCopyInstructions = buyerCopyEvidenceInstructions + ` If the source does not support the requested number of distinct selling points, return Kind=interrupt with the specific additional product information needed, in the language of the user's request. Do not pad the list or return a partial proposal.`

func validateBuyerCopyAction(selection reviewproposal.ContentSelection, action agent.Action, sources map[string]bool) *actionOutputError {
	if action.Kind == "interrupt" {
		if len(action.Unresolved) == 0 || len(action.Unresolved) > 4 {
			return &actionOutputError{Code: "invalid_evidence_gap", Field: "Unresolved"}
		}
		for _, fact := range action.Unresolved {
			if fact == "" || !agent.ValidGoalSummary(fact) {
				return &actionOutputError{Code: "invalid_evidence_gap", Field: "Unresolved"}
			}
		}
		return nil
	}
	if action.Kind != "propose" {
		return &actionOutputError{Code: "unexpected_action", Field: "Kind"}
	}
	fields := selection.Fields()
	tag, _ := language.Parse(selection.TargetLanguage)
	script, _ := tag.Script()
	for _, change := range action.Candidate.Changes {
		if !slices.Contains(fields, change.Field) {
			return &actionOutputError{Code: "unselected_field", Field: "Field"}
		}
		if len(change.EvidenceIDs) == 0 {
			return &actionOutputError{Code: "unobserved_evidence", Field: "EvidenceIDs"}
		}
		for _, id := range change.EvidenceIDs {
			if !sources[id] {
				return &actionOutputError{Code: "unobserved_evidence", Field: "EvidenceIDs"}
			}
		}
		values := []string{change.Value}
		if change.Field == "selling_points" || change.Field == "seo_keywords" {
			if json.Unmarshal([]byte(change.Value), &values) != nil {
				return &actionOutputError{Code: "invalid_content_array", Field: "Value"}
			}
		}
		for _, value := range values {
			if script.String() == "Latn" && strings.ContainsFunc(value, hasEastAsianTextScript) {
				return &actionOutputError{Code: "unexpected_text_script", Field: "Value"}
			}
		}
	}
	return nil
}

func hasEastAsianTextScript(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}
