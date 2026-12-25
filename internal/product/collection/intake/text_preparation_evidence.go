package intake

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/currency"
)

// Native preparation is advisory. Only a compact, closed literal row quote
// can prefill its specifications and numeric suggestions. Other prose remains
// visible but is not interpreted as a complete row by this lexical contract.
const nativeDecimal = `[0-9]+(?:\.[0-9]+)?`
const nativeNumberSpan = `[0-9]+(?:,[0-9]{3})*(?:\.[0-9]+)?`
const nativePriceLabel = `(?:(?:price|价格|售价)[\s:：=]*)?`
const nativeStockLabel = `(?:stock|inventory|库存(?:数量)?)[\s:：=为]*`

var nativePricePrefix = regexp.MustCompile(`(?i)^` + nativePriceLabel + `([A-Z]{3})\s*(` + nativeDecimal + `)$`)
var nativePriceSuffix = regexp.MustCompile(`(?i)^` + nativePriceLabel + `(` + nativeDecimal + `)\s*([A-Z]{3})$`)
var nativeStockPrefix = regexp.MustCompile(`(?i)^` + nativeStockLabel + `([0-9]+)$`)
var nativeStockSuffix = regexp.MustCompile(`(?i)^([0-9]+)\s+(?:in stock|库存)$`)

// Scan complete declarations independently of the model's suggestions. Prefix
// declarations take precedence over an overlapping accidental suffix, e.g.
// size 10 USD 30. Grouped numbers may be recognized as spans without accepting
// a numeric suggestion from their fragments.
var nativeMoneyPrefixes = regexp.MustCompile(`(?i)` + nativePriceLabel + `([A-Z]{3})\s*` + nativeNumberSpan)
var nativeMoneySuffixes = regexp.MustCompile(`(?i)` + nativePriceLabel + nativeNumberSpan + `\s*([A-Z]{3})`)
var nativeStockPrefixes = regexp.MustCompile(`(?i)` + nativeStockLabel + nativeNumberSpan)
var nativeStockSuffixes = regexp.MustCompile(`(?i)` + nativeNumberSpan + `\s+(?:in stock|库存)`)

func digit(b byte) bool { return b >= '0' && b <= '9' }

func wholeNativeSpan(quote string, start, end int) bool {
	if start > end || (start > 0 && !evidenceBoundary(quote[start-1])) ||
		(end < len(quote) && !evidenceBoundary(quote[end])) {
		return false
	}
	// Do not treat the suffix of a decimal, grouped number or range as a
	// complete number (1,000 USD is not 000 USD).
	if start < end && digit(quote[start]) {
		before := quote[:start]
		for _, sep := range []string{".", ",", "/", "-", "–", "—", "~", "～"} {
			if strings.HasSuffix(before, sep) {
				prefix := strings.TrimSuffix(before, sep)
				if len(prefix) > 0 && digit(prefix[len(prefix)-1]) {
					return false
				}
			}
		}
	}
	after := strings.TrimSpace(quote[end:])
	return !strings.HasPrefix(after, "-") && !strings.HasPrefix(after, "–") &&
		!strings.HasPrefix(after, "—") && !strings.HasPrefix(after, "~") &&
		!strings.HasPrefix(after, "～") && !strings.HasPrefix(after, "/") &&
		!(len(after) > 1 && (after[0] == '.' || after[0] == ',') && digit(after[1]))
}

func exactStatement(quote, statement string) bool {
	if statement == "" {
		return false
	}
	for start := 0; start < len(quote); {
		pos := strings.Index(quote[start:], statement)
		if pos < 0 {
			return false
		}
		pos += start
		if wholeNativeSpan(quote, pos, pos+len(statement)) {
			return true
		}
		start = pos + 1
	}
	return false
}

type nativeSpan struct{ start, end int }

// Keep byte offsets with a non-input NUL marker: literal matching must not
// cross a consumed declaration, and the remaining evidence must retain
// its original token boundaries, and later validation must never rely on
// whether a numeric suggestion happened to survive the previous pass.
func maskNativeSpans(quote string, spans []nativeSpan) string {
	b := []byte(quote)
	for _, span := range spans {
		for i := span.start; i < span.end; i++ {
			b[i] = 0
		}
	}
	return string(b)
}

func nativeDeclarationSpans(quote string, prefix, suffix *regexp.Regexp, money bool) []nativeSpan {
	var spans []nativeSpan
	for _, pattern := range []*regexp.Regexp{prefix, suffix} {
		for _, match := range pattern.FindAllStringSubmatchIndex(quote, -1) {
			start, end := match[0], match[1]
			if !wholeNativeSpan(quote, start, end) {
				continue
			}
			if money {
				code := strings.ToUpper(quote[match[2]:match[3]])
				if _, err := currency.ParseISO(code); err != nil {
					continue
				}
			}
			overlap := false
			for _, span := range spans {
				overlap = overlap || (start < span.end && end > span.start)
			}
			if !overlap {
				spans = append(spans, nativeSpan{start, end})
			}
		}
	}
	return spans
}

func statementIsIdentity(row Row, statement string) bool {
	if row.SKU != "" && strings.EqualFold(row.SKU, statement) {
		return true
	}
	for _, v := range row.Attributes {
		if v != "" && strings.EqualFold(v, statement) {
			return true
		}
	}
	return false
}

func nativePriceFact(row Row, spans []nativeSpan) bool {
	p := row.PriceSuggestion
	if p == nil || p.Amount == nil || p.Currency == "" || statementIsIdentity(row, p.Evidence) || !exactStatement(row.Evidence, p.Evidence) {
		return false
	}
	amount, code := nativePricePair(p.Evidence)
	if code == "" || !strings.EqualFold(code, p.Currency) || amount != *p.Amount {
		return false
	}
	found := false
	for _, span := range spans {
		literal := row.Evidence[span.start:span.end]
		n, c := nativePricePair(literal)
		if c == "" || !strings.EqualFold(c, p.Currency) || n != *p.Amount {
			return false
		}
		found = found || exactStatement(literal, p.Evidence)
	}
	return found
}

func nativePricePair(evidence string) (float64, string) {
	statement := strings.TrimSpace(evidence)
	amount, code := "", ""
	if m := nativePricePrefix.FindStringSubmatch(statement); m != nil {
		code, amount = m[1], m[2]
	} else if m := nativePriceSuffix.FindStringSubmatch(statement); m != nil {
		amount, code = m[1], m[2]
	}
	n, e := strconv.ParseFloat(amount, 64)
	if e != nil {
		return 0, ""
	}
	if _, e := currency.ParseISO(strings.ToUpper(code)); e != nil {
		return 0, ""
	}
	return n, strings.ToUpper(code)
}

func nativeStockFact(row Row, spans []nativeSpan) bool {
	p := row.StockSuggestion
	if p == nil || p.Quantity == nil || statementIsIdentity(row, p.Evidence) || !exactStatement(row.Evidence, p.Evidence) {
		return false
	}
	quantity, ok := nativeStockQuantity(p.Evidence)
	if !ok || quantity != *p.Quantity {
		return false
	}
	found := false
	for _, span := range spans {
		literal := row.Evidence[span.start:span.end]
		n, valid := nativeStockQuantity(literal)
		if !valid || n != *p.Quantity {
			return false
		}
		found = found || exactStatement(literal, p.Evidence)
	}
	return found
}

func nativeStockQuantity(evidence string) (int64, bool) {
	statement := strings.TrimSpace(evidence)
	n := ""
	if m := nativeStockPrefix.FindStringSubmatch(statement); m != nil {
		n = m[1]
	} else if m := nativeStockSuffix.FindStringSubmatch(statement); m != nil {
		n = m[1]
	}
	quantity, e := strconv.ParseInt(n, 10, 64)
	return quantity, e == nil
}

// Every row in a shared no-SKU quote must have the same fixed axes and
// exactly one varying axis. The whole explicit list, not a Cartesian
// expansion or a subset of an ambiguous quote, is the evidence.
func sharedNativeAxis(row Row, group []Row) (string, map[string]bool, bool) {
	if row.SKU != "" || len(row.Attributes) == 0 {
		return "", nil, false
	}
	varying := ""
	var values map[string]bool
	for axis, value := range row.Attributes {
		if value == "" {
			return "", nil, false
		}
		seen := map[string]bool{value: true}
		for _, other := range group {
			v := other.Attributes[axis]
			if other.SKU != "" || len(other.Attributes) != len(row.Attributes) || v == "" {
				return "", nil, false
			}
			seen[v] = true
		}
		if len(seen) > 1 {
			if varying != "" || len(seen) != len(group) {
				return "", nil, false
			}
			varying, values = axis, seen
		}
	}
	return varying, values, varying != ""
}

func consumeNativeList(quote, label string, values map[string]bool) (string, bool) {
	literals := make([]string, 0, len(values))
	for value := range values {
		if strings.ContainsAny(value, "/、,，") {
			return quote, false
		}
		literals = append(literals, regexp.QuoteMeta(value))
	}
	sort.Slice(literals, func(i, j int) bool {
		if len(literals[i]) != len(literals[j]) {
			return len(literals[i]) > len(literals[j])
		}
		return literals[i] < literals[j]
	})
	item := "(?:" + strings.Join(literals, "|") + ")"
	pattern, e := regexp.Compile(nativeOptionalLabel(label) + `(` + item + `(?:\s*[/、,，]\s*` + item + `)+)`)
	if e != nil {
		return quote, false
	}
	for _, p := range pattern.FindAllStringSubmatchIndex(quote, -1) {
		if !wholeNativeSpan(quote, p[0], p[1]) {
			continue
		}
		seen := map[string]bool{}
		for _, part := range strings.FieldsFunc(quote[p[2]:p[3]], func(r rune) bool { return strings.ContainsRune("/、,，", r) }) {
			value := strings.TrimSpace(part)
			if !values[value] || seen[value] {
				return quote, false
			}
			seen[value] = true
		}
		if len(seen) == len(values) {
			return maskNativeSpans(quote, []nativeSpan{{p[0], p[1]}}), true
		}
	}
	return quote, false
}

func nativeExplicitSKU(quote, sku string) bool {
	if sku == "" {
		return false
	}
	pattern := regexp.MustCompile(`(?i:SKU)[\s:：=]+` + regexp.QuoteMeta(sku))
	for _, p := range pattern.FindAllStringIndex(quote, -1) {
		if wholeNativeSpan(quote, p[0], p[1]) {
			return true
		}
	}
	return false
}

func nativeOptionalLabel(label string) string {
	literal := regexp.QuoteMeta(label)
	// Permit an ordinary English axis label in singular or plural form,
	// e.g. Size / sizes. This is still the same known axis, not a list of
	// alternative meanings or a general language parser. SKU stays exact.
	if !strings.EqualFold(label, "SKU") && strings.IndexFunc(label, func(r rune) bool {
		return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z')
	}) < 0 {
		lower := strings.ToLower(label)
		if !strings.HasSuffix(lower, "s") {
			literal += "s?"
		} else if len(label) > 1 && !strings.HasSuffix(lower, "ss") {
			literal = regexp.QuoteMeta(label[:len(label)-1]) + "s?"
		}
	}
	return `(?:(?i:` + literal + `)[\s:：=]+)?`
}

func consumeNativeField(quote, label, literal string) (string, bool) {
	// An optional field label must introduce its own adjacent value; it
	// cannot disappear independently and legitimize swapped identities.
	pattern := nativeOptionalLabel(label) + regexp.QuoteMeta(literal)
	for _, p := range regexp.MustCompile(pattern).FindAllStringIndex(quote, -1) {
		if wholeNativeSpan(quote, p[0], p[1]) {
			return maskNativeSpans(quote, []nativeSpan{{p[0], p[1]}}), true
		}
	}
	return quote, false
}

func compactNativeIdentity(row Row, quote string, group []Row) bool {
	varying := ""
	if len(group) > 1 {
		var values map[string]bool
		var ok bool
		varying, values, ok = sharedNativeAxis(row, group)
		if !ok {
			return false
		}
		quote, ok = consumeNativeList(quote, varying, values)
		if !ok {
			return false
		}
	}
	// Match longer identities first so a shorter overlapping literal does
	// not consume a part of another known attribute.
	type identityField struct{ label, value string }
	var identities []identityField
	if row.SKU != "" {
		identities = append(identities, identityField{"SKU", row.SKU})
	}
	for axis, value := range row.Attributes {
		if axis != varying && value != "" {
			identities = append(identities, identityField{axis, value})
		}
	}
	sort.Slice(identities, func(i, j int) bool {
		if len(identities[i].value) != len(identities[j].value) {
			return len(identities[i].value) > len(identities[j].value)
		}
		if identities[i].value != identities[j].value {
			return identities[i].value < identities[j].value
		}
		return identities[i].label < identities[j].label
	})
	for _, field := range identities {
		var ok bool
		quote, ok = consumeNativeField(quote, field.label, field.value)
		if !ok {
			return false
		}
	}
	// Unknown words or additional row identifiers are not a literal closed
	// row declaration. Do not try to infer their business meaning.
	return strings.IndexFunc(quote, func(r rune) bool {
		return r != 0 && !unicode.IsSpace(r) && !strings.ContainsRune(":：=,，、;；.。()（）[]", r)
	}) < 0
}

// A compact quote alone is not enough to assert numbers: the model might
// omit a negation, range or alternative elsewhere in the same statement.
// Only a complete independently delimited statement can supply numbers.
func completeNativeDeclaration(notes, quote string) bool {
	for _, segment := range strings.FieldsFunc(notes, func(r rune) bool {
		return r == '\r' || r == '\n' || r == ';' || r == '；'
	}) {
		if strings.TrimSpace(segment) == strings.TrimSpace(quote) {
			return true
		}
	}
	return false
}

func normalizeNativeTextFacts(c Candidate, in Input) (Candidate, error) {
	if !in.Valid() || len(c.Rows) > 256 {
		return Candidate{}, ErrInvalid
	}
	groups := map[string][]Row{}
	for i, row := range c.Rows {
		if err := row.validate(in, i, true); err != nil {
			return Candidate{}, err
		}
		groups[row.Evidence] = append(groups[row.Evidence], row)
	}
	original := c.Rows
	c.Rows = append([]Row(nil), original...)
	for i, row := range original {
		stockSpans := nativeDeclarationSpans(row.Evidence, nativeStockPrefixes, nativeStockSuffixes, false)
		stockFree := maskNativeSpans(row.Evidence, stockSpans)
		moneySpans := nativeDeclarationSpans(stockFree, nativeMoneyPrefixes, nativeMoneySuffixes, true)
		quote := maskNativeSpans(stockFree, moneySpans)
		group := groups[row.Evidence]
		compact := compactNativeIdentity(row, quote, group)
		if !compact {
			// Only a distinctly quoted SKU may survive as an incomplete
			// suggestion; do not invent a no-SKU combination out of prose.
			if !nativeExplicitSKU(quote, row.SKU) {
				return Candidate{}, ValidationIssue{"rows", "source_evidence"}
			}
			row.Attributes = make(map[string]string, len(row.Attributes))
			for k := range original[i].Attributes {
				row.Attributes[k] = ""
			}
		}
		// Shared quote values need an explicit assignment per variant. Their
		// source remains visible; the user can fill each row in the same card.
		complete := completeNativeDeclaration(in.Notes, row.Evidence)
		if !compact || !complete || len(group) > 1 || !nativePriceFact(row, moneySpans) {
			row.PriceSuggestion = nil
		}
		if !compact || !complete || len(group) > 1 || !nativeStockFact(row, stockSpans) {
			row.StockSuggestion = nil
		}
		c.Rows[i] = row
	}
	if err := c.validate(in, true); err != nil {
		return Candidate{}, err
	}
	return c, nil
}
