package walmart

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const localTextRuleSchema = `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","required":["MPItem"],"properties":{"MPItem":{"type":"array","items":{"type":"object","required":["Orderable","Visible"],"properties":{"Orderable":{"required":["price","ShippingWeight","offerQuantity"],"properties":{"offerQuantity":{"title":"Initial quantity","type":"integer","minimum":1}}},"Visible":{"required":["Storage"],"properties":{"Storage":{"required":["productName","shortDescription","mainImageUrl","material","fragile"],"properties":{"material":{"title":"Material","type":"string","enum":["Oak","Birch"]},"fragile":{"type":"boolean"}}}}}}}}}}`

func localRules(schema string) RuleSnapshot {
	return RuleSnapshot{Selection: RuleSelection{FeedType: FullFeed, Version: "local-fixture-1", ProductType: "Storage"}, Header: FeedHeader{BusinessUnit: "WALMART_US", Locale: "en", Version: "local-fixture-1"}, Schema: []byte(schema)}
}
func TestCompletionRulesProjectOnlyExactSelectedSimpleRequirements(t *testing.T) {
	requirements, err := localRules(localTextRuleSchema).CompletionFields()
	require.NoError(t, err)
	require.Equal(t, []CompletionField{
		{Section: "orderable", Name: "offerQuantity", Label: "Initial quantity", Kind: "integer"},
		{Section: "visible", Name: "fragile", Label: "fragile", Kind: "boolean"},
		{Section: "visible", Name: "material", Label: "Material", Kind: "string", Choices: []string{"Oak", "Birch"}},
	}, requirements)
	a, v, err := CompletionValues(requirements, map[string]string{"orderable.offerQuantity": "7", "visible.fragile": "false", "visible.material": "Oak"})
	require.NoError(t, err)
	require.Equal(t, "Oak", v["material"])
	require.Equal(t, false, v["fragile"])
	require.Equal(t, "7", a["offerQuantity"].(interface{ String() string }).String())
	for _, bad := range []map[string]string{
		{"orderable.offerQuantity": "7", "visible.fragile": "false"},
		{"orderable.offerQuantity": "7", "visible.fragile": "false", "visible.material": "Cotton"},
		{"orderable.offerQuantity": "true", "visible.fragile": "false", "visible.material": "Oak"},
		{"orderable.offerQuantity": "72.5", "visible.fragile": "false", "visible.material": "Oak"},
		{"orderable.offerQuantity": "7", "visible.fragile": "false", "visible.material": "Oak", "visible.mainImageUrl": "https://fixture.invalid/hidden"},
	} {
		_, _, err = CompletionValues(requirements, bad)
		require.Error(t, err)
	}
}

func TestCompletionRulesDoNotSilentlySkipConditionalOrComplexFields(t *testing.T) {
	r := localRules(strings.Replace(localTextRuleSchema, `"type":"integer","minimum":1`, `"type":"object"`, 1))
	_, err := r.CompletionFields()
	require.ErrorIs(t, err, ErrGuidedRequirementsUnsupported)
	r = localRules(strings.Replace(localTextRuleSchema, `"Storage":{"required"`, `"Storage":{"if":{"properties":{"fragile":{"const":true}}},"then":{"required":["warranty"]},"required"`, 1))
	_, err = r.CompletionFields()
	require.ErrorIs(t, err, ErrGuidedRequirementsUnsupported)
	r = localRules(localTextRuleSchema)
	r.Partial = true
	_, err = r.CompletionFields()
	require.Error(t, err)
	r = localRules(localTextRuleSchema)
	r.Selection.ProductType = "Other"
	_, err = r.CompletionFields()
	require.ErrorIs(t, err, ErrGuidedRequirementsUnsupported)
}
