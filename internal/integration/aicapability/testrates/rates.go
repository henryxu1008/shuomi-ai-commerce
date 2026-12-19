// Package testrates reads public, short-context model test prices. None of
// these observations publish enterprise prices or confer permission to send.
package testrates

import (
	"regexp"
	"strconv"
	"strings"
)

type Price struct {
	Provider, Model, Snapshot string
	Input, Output, Cached     int64
}

var decimal = regexp.MustCompile(`^(0|[1-9][0-9]{0,12})(\.[0-9]{1,6})?$`)

// micros converts a quoted amount per million tokens without rounding.
func micros(s string) (int64, bool) {
	if !decimal.MatchString(s) {
		return 0, false
	}
	units, frac, _ := strings.Cut(s, ".")
	n, err := strconv.ParseInt(units+frac+strings.Repeat("0", 6-len(frac)), 10, 64)
	return n, err == nil && n > 0
}
