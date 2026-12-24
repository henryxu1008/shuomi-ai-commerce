package agent

import (
	"math"
	"testing"
)

func TestTaskUsageOverrunRetainsActualAndStops(t *testing.T) {
	q := Quote{Known: true, Tokens: 20, CostMicros: 30, Currency: "USD"}
	u := Usage{Steps: 3, ModelCalls: 2, Tokens: 25, CostMicros: 32}
	x := ObservedUsage{Known: true, Tokens: 60, CostMicros: 80, Currency: "USD"}
	if reason := u.RecordTaskOverrun(q, x); reason != StopTaskUsageExceeded || u.Tokens != 65 || u.CostMicros != 82 || u.ModelCalls != 2 {
		t.Fatal(reason, u)
	}
	for _, bad := range []ObservedUsage{{Known: false}, {Known: true, Tokens: -1, Currency: "USD"}, {Known: true, Tokens: 12, Currency: "EUR"}, {Known: true, Tokens: math.MaxInt64, Currency: "USD"}} {
		before := u
		if reason := u.RecordTaskOverrun(q, bad); reason != StopUsageUnknown || u != before {
			t.Fatal(reason, u, before)
		}
	}
	owned := Usage{Steps: 1, ModelCalls: 1, Tokens: 20}
	if reason := owned.RecordTaskOverrun(Quote{Known: true, UsageOnly: true, Tokens: 20}, ObservedUsage{Known: true, UsageOnly: true, Tokens: 32}); reason != StopTaskUsageExceeded || owned.Tokens != 32 || owned.CostMicros != 0 {
		t.Fatal(owned, reason)
	}
}
