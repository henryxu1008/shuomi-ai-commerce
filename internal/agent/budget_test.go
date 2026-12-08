package agent

import (
	"math"
	"testing"
	"time"
)

func TestEstimatedSettlementRetainsKnownUsageAboveQuote(t *testing.T) {
	limits := Limits{Steps: 4, ModelCalls: 2, Tokens: 100, CostMicros: 50, Currency: "USD", Runtime: time.Minute}
	quote := Quote{Tokens: 20, CostMicros: 10, Currency: "USD", Known: true, EstimatedSettlement: true}
	used := Usage{Tokens: 70, CostMicros: 30}
	if stop := used.Reserve(limits, quote); stop != "" {
		t.Fatal(stop)
	}
	reserved := used
	if stop := used.Settle(quote, ObservedUsage{}); stop != StopUsageUnknown || used != reserved {
		t.Fatalf("unknown usage changed the reservation: stop %q, usage %+v", stop, used)
	}
	strict := quote
	strict.EstimatedSettlement = false
	observed := ObservedUsage{Tokens: 40, CostMicros: 30, Currency: "USD", Known: true}
	if stop := used.Settle(strict, observed); stop != StopUsageUnknown || used != reserved {
		t.Fatalf("strict settlement accepted usage beyond the bound: stop %q, usage %+v", stop, used)
	}
	if stop := used.Settle(quote, observed); stop != "" {
		t.Fatalf("trusted actual usage should settle: %q", stop)
	}
	if used != (Usage{Tokens: 110, CostMicros: 60, Steps: 1, ModelCalls: 1}) {
		t.Fatalf("observed consumption was not retained: %+v", used)
	}
	if stop := used.Reserve(limits, quote); stop != StopTokens {
		t.Fatalf("a subsequent model call could exceed the Run budget: %q", stop)
	}
}

func TestEstimatedSettlementRejectsUnrepresentableUsageWithoutMutatingReservation(t *testing.T) {
	quote := Quote{Tokens: 10, CostMicros: 10, Currency: "USD", Known: true, EstimatedSettlement: true}
	used := Usage{Tokens: 11, CostMicros: 10}
	reserved := used
	observed := ObservedUsage{Tokens: math.MaxInt64, CostMicros: 10, Currency: "USD", Known: true}
	if stop := used.Settle(quote, observed); stop != StopUsageUnknown || used != reserved {
		t.Fatalf("unrepresentable accounting changed the reservation: stop %q, usage %+v", stop, used)
	}
}

func TestBudgetRejectsBeforeDispatch(t *testing.T) {
	limits := Limits{Steps: 4, ModelCalls: 2, Tokens: 100, CostMicros: 50, Currency: "USD", Runtime: time.Minute}
	for _, test := range []struct {
		name  string
		used  Usage
		quote Quote
		want  StopReason
	}{
		{"steps", Usage{Steps: 4}, Quote{Tokens: 1, CostMicros: 1, Currency: "USD", Known: true}, StopSteps},
		{"calls", Usage{ModelCalls: 2}, Quote{Tokens: 1, CostMicros: 1, Currency: "USD", Known: true}, StopModelCalls},
		{"tokens", Usage{Tokens: 99}, Quote{Tokens: 2, CostMicros: 1, Currency: "USD", Known: true}, StopTokens},
		{"cost", Usage{CostMicros: 49}, Quote{Tokens: 1, CostMicros: 2, Currency: "USD", Known: true}, StopCost},
		{"unknown", Usage{}, Quote{Tokens: 1, CostMicros: 1, Currency: "USD"}, StopUsageUnknown},
		{"currency", Usage{}, Quote{Tokens: 1, CostMicros: 1, Currency: "EUR", Known: true}, StopUsageUnknown},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := test.used
			if got := test.used.Reserve(limits, test.quote); got != test.want {
				t.Fatalf("got %q want %q", got, test.want)
			}
			if test.used != before {
				t.Fatal("rejected dispatch consumed budget")
			}
		})
	}
}

func TestUnknownUsageRetainsReservation(t *testing.T) {
	limits := Limits{Steps: 4, ModelCalls: 2, Tokens: 100, CostMicros: 50, Currency: "USD", Runtime: time.Minute}
	quote := Quote{Tokens: 20, CostMicros: 10, Currency: "USD", Known: true}
	used := Usage{}
	if stop := used.Reserve(limits, quote); stop != "" {
		t.Fatal(stop)
	}
	before := used
	if stop := used.Settle(quote, ObservedUsage{}); stop != StopUsageUnknown {
		t.Fatal(stop)
	}
	if used != before {
		t.Fatal("unknown consumption must not refund reservation")
	}
	if stop := used.Settle(quote, ObservedUsage{Tokens: 7, CostMicros: 3, Currency: "USD", Known: true}); stop != "" {
		t.Fatal(stop)
	}
	if used.Tokens != 7 || used.CostMicros != 3 || used.Steps != 1 || used.ModelCalls != 1 {
		t.Fatalf("wrong settlement: %+v", used)
	}
}

func TestExactBindingRequiresPlatformAndVersion(t *testing.T) {
	binding := Binding{ContextKind: "acquisition", ContextID: "op-1", ProductKey: "product-1", CatalogVersion: "1", PublicationID: "publication-1", TargetPlatform: "shein"}
	if !binding.Valid() {
		t.Fatal("valid binding rejected")
	}
	for _, version := range []string{"", "0", "01", "-1", "9223372036854775808"} {
		bad := binding
		bad.CatalogVersion = version
		if bad.Valid() {
			t.Fatalf("version %q accepted", version)
		}
	}
	binding.TargetPlatform = ""
	if binding.Valid() {
		t.Fatal("missing target platform accepted")
	}
}
