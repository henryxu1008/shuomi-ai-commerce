package intake

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/text/currency"
)

// Native preparation is advisory, but must not prefill a fact from another
// row or a speculative combination. These are narrow literal checks, not a
// natural-language parser. Unknown/ambiguous values stay editable and empty.
var nativePricePrefix = regexp.MustCompile(`(?i)^(?:(?:price|价格|售价)[\s:：=]*)?([A-Z]{3})\s*([0-9]+(?:\.[0-9]+)?)$`)
var nativePriceSuffix = regexp.MustCompile(`(?i)^(?:(?:price|价格|售价)[\s:：=]*)?([0-9]+(?:\.[0-9]+)?)\s*([A-Z]{3})$`)
var nativeStockPrefix = regexp.MustCompile(`(?i)^(?:stock|inventory|库存(?:数量)?)[\s:：=为]*([0-9]+)$`)
var nativeStockSuffix = regexp.MustCompile(`(?i)^([0-9]+)\s+(?:in stock|库存)$`)

// Multiple different literal amounts in one row remain a human decision.
var nativeMoneyStatements = regexp.MustCompile(`(?i)\b(?:[A-Z]{3}\s*[0-9]+(?:\.[0-9]+)?|[0-9]+(?:\.[0-9]+)?\s*[A-Z]{3})\b`)
var nativeStockStatements = regexp.MustCompile(`(?i)(?:stock|inventory|库存(?:数量)?)[\s:：=为]*[0-9]+|[0-9]+\s+(?:in stock|库存)`)

func exactStatement(quote, statement string) bool {
	// The quoted statement must not be a substring of an adjacent SKU,
	// number, decimal, range or currency token.
	for start := 0; start < len(quote); {
		pos := strings.Index(quote[start:], statement)
		if pos < 0 {
			return false
		}
		pos += start
		end := pos + len(statement)
		if (pos == 0 || evidenceBoundary(quote[pos-1])) && (end == len(quote) || evidenceBoundary(quote[end])) {
			after := strings.TrimSpace(quote[end:])
			if !strings.HasPrefix(after, "-") && !strings.HasPrefix(after, "–") && !strings.HasPrefix(after, "—") && !strings.HasPrefix(after, "~") && !strings.HasPrefix(after, "～") && !strings.HasPrefix(after, "/") &&
				!(len(after) > 1 && (after[0] == '.' || after[0] == ',') && after[1] >= '0' && after[1] <= '9') {
				return true
			}
		}
		start = pos + 1
	}
	return false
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

func nativePriceFact(row Row) bool {
	p := row.PriceSuggestion
	if p == nil || p.Amount == nil || p.Currency == "" || statementIsIdentity(row, p.Evidence) || !exactStatement(row.Evidence, p.Evidence) {
		return false
	}
	amount, currency := nativePricePair(p.Evidence)
	if currency == "" || !strings.EqualFold(currency, p.Currency) || amount != *p.Amount {
		return false
	}
	moneySource := nativeStockStatements.ReplaceAllString(row.Evidence, " ")
	for _, literal := range nativeMoneyStatements.FindAllString(moneySource, -1) {
		n, c := nativePricePair(literal)
		// A literal such as "SKU 123" is not an ISO currency/amount pair.
		if c == "" {
			continue
		}
		if !strings.EqualFold(c, p.Currency) || n != *p.Amount {
			return false
		}
	}
	return true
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

func nativeStockFact(row Row) bool {
	p := row.StockSuggestion
	if p == nil || p.Quantity == nil || statementIsIdentity(row, p.Evidence) || !exactStatement(row.Evidence, p.Evidence) {
		return false
	}
	quantity, ok := nativeStockQuantity(p.Evidence)
	if !ok || quantity != *p.Quantity {
		return false
	}
	for _, literal := range nativeStockStatements.FindAllString(row.Evidence, -1) {
		n, valid := nativeStockQuantity(literal)
		if !valid || n != *p.Quantity {
			return false
		}
	}
	return true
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

// A shared literal list on exactly one varying axis is not a Cartesian
// expansion. Match only the actual known values separated by an explicit
// list separator; whitespace alone does not assert a list of combinations.
func explicitNativeList(quote string, values map[string]bool) bool {
	if len(values) < 2 {
		return false
	}
	literals := make([]string, 0, len(values))
	for value := range values {
		if strings.ContainsAny(value, "/、,，") {
			return false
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
	pattern, e := regexp.Compile(item + `(?:\s*[/、,，]\s*` + item + `)+`)
	if e != nil {
		return false
	}
	for _, p := range pattern.FindAllStringIndex(quote, -1) {
		match := quote[p[0]:p[1]]
		if !exactStatement(quote, match) {
			continue
		}
		seen := map[string]bool{}
		for _, part := range strings.FieldsFunc(match, func(r rune) bool { return strings.ContainsRune("/、,，", r) }) {
			value := strings.TrimSpace(part)
			if !values[value] || seen[value] {
				break
			}
			seen[value] = true
		}
		if len(seen) == len(values) {
			return true
		}
	}
	return false
}

func normalizeNativeTextFacts(c Candidate, in Input) (Candidate, error) {
	if !in.Valid() || len(c.Rows) > 256 {
		return Candidate{}, ErrInvalid
	}
	axes := map[string]map[string]bool{}
	// Validate the source first, before removing the now-ambiguous facts.
	for i, row := range c.Rows {
		if err := row.validate(in, i, true); err != nil {
			return Candidate{}, err
		}
		for axis, value := range row.Attributes {
			if value == "" {
				continue
			}
			if axes[axis] == nil {
				axes[axis] = map[string]bool{}
			}
			axes[axis][value] = true
		}
	}
	original := c.Rows
	c.Rows = append([]Row(nil), original...)
	for i, row := range original {
		price, stock := nativePriceFact(row), nativeStockFact(row)
		// Money and stock statements are not competing size/SKU tokens.
		quote := row.Evidence
		if price {
			quote = strings.ReplaceAll(quote, row.PriceSuggestion.Evidence, " ")
		}
		if stock {
			quote = strings.ReplaceAll(quote, row.StockSuggestion.Evidence, " ")
		}
		shared, foreignSKU, partialGroup := false, false, false
		for j, other := range original {
			if i == j {
				continue
			}
			if other.SKU != "" && !strings.EqualFold(other.SKU, row.SKU) && containsValue(quote, other.SKU) {
				foreignSKU = true
			}
			if other.Evidence == row.Evidence {
				shared = true
				if len(other.Attributes) != len(row.Attributes) {
					partialGroup = true
				}
				for k, v := range other.Attributes {
					if v == "" || row.Attributes[k] == "" {
						partialGroup = true
					}
				}
			}
		}
		varying := 0
		list := false
		for _, values := range axes {
			competing := map[string]bool{}
			for value := range values {
				if containsValue(quote, value) {
					competing[value] = true
				}
			}
			if len(competing) > 1 {
				varying++
				list = explicitNativeList(quote, competing)
			}
		}
		ambiguous := foreignSKU || varying > 1 ||
			(row.SKU != "" && varying > 0) ||
			(row.SKU == "" && ((varying == 1 && !list) || (shared && (varying != 1 || partialGroup))))
		if ambiguous {
			if strings.TrimSpace(row.SKU) == "" {
				return Candidate{}, ValidationIssue{"rows", "source_evidence"}
			}
			// Exact SKU identity still exists, but this quote cannot assign
			// particular variants or amounts. Keep axis names and the original
			// text so the user can fill the missing values on the same card.
			row.Attributes = make(map[string]string, len(row.Attributes))
			for k := range original[i].Attributes {
				row.Attributes[k] = ""
			}
			price, stock = false, false
		}
		// Even an explicit shared one-axis list doesn't assign its amounts or
		// inventory to every individual variant.
		if shared || varying > 0 {
			price, stock = false, false
		}
		if !price {
			row.PriceSuggestion = nil
		}
		if !stock {
			row.StockSuggestion = nil
		}
		c.Rows[i] = row
	}
	if err := c.validate(in, true); err != nil {
		return Candidate{}, err
	}
	return c, nil
}
