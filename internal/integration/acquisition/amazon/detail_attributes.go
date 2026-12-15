package amazon

import (
	"encoding/xml"
	"io"
	"strings"

	"golang.org/x/net/html"
)

// x/net/html retains only the first occurrence of an attribute name. Use
// the original start-tag bytes for the ambiguity check, never as evidence.
// Token boundaries must still come from HTML (including scripts/comments).
func uniqueDetailAttributes(raw string) bool {
	z := html.NewTokenizer(strings.NewReader(raw))
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			return z.Err() == io.EOF
		}
		// TagAttr unescapes in place. Keep the corresponding original slice.
		size := len(z.Raw())
		tag := raw[:size]
		raw = raw[size:]
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		t := z.Token()
		n := html.Node{Attr: t.Attr}
		switch t.Data {
		case "a":
			if attr(&n, "data-asin") == "" {
				continue // Unrelated navigation links are not quote evidence.
			}
		case "input":
			if attr(&n, "id") != "ASIN" {
				continue
			}
		case "body", "main", "div", "span", "table":
		default:
			continue
		}
		var possibleDuplicate bool
		lower := strings.ToLower(tag)
		for _, a := range t.Attr {
			switch a.Key {
			case "id", "value", "name", "type", "href", "data-asin", "data-csa-c-asin",
				"class", "aria-hidden", "data-a-size", "data-a-color":
				possibleDuplicate = strings.Count(lower, a.Key) > 1
			}
			if possibleDuplicate {
				break
			}
		}
		if !possibleDuplicate {
			continue
		}
		// A name can also occur in a quoted value. RawToken preserves all
		// attribute occurrences; compare counts only, not decoded values.
		decoder := xml.NewDecoder(strings.NewReader(tag))
		decoder.Strict = false
		token, err := decoder.RawToken()
		start, ok := token.(xml.StartElement)
		if err != nil || !ok || decoder.InputOffset() != int64(len(tag)) || len(start.Attr) != len(t.Attr) {
			return false
		}
	}
}
