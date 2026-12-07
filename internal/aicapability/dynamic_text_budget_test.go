package aicapability

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestDynamicTextBudgetCombinesIndependentLimits(t *testing.T) {
	profile := testTextProfile()
	profile.AdapterKind = "openai-responses"
	profile.BillingMode = ModelPlatformPoints
	profile.OfficialTariff.UsageVersion = ReferenceTextTotalsV1
	profile.MaximumCompletionTokens = 400
	input := TextInputIdentity{
		OrganizationID: "org", ActorID: "actor", MemberID: "member",
		Operation: OperationAIWorkbenchChatPlan, Profile: profile,
		System: "Return a plan.", Prompt: strings.Repeat("保温杯", 18),
	}
	old, err := QuoteText(input)
	if err != nil {
		t.Fatal(err)
	}
	input.Budget = TextBudgetRequest{
		Capacity: TextCapacityEvidence{
			Version: "synthetic-responses-v1", PriceVersion: profile.OfficialTariff.PriceVersion,
			EndpointDigest: profile.EndpointIdentityDigest, ValidUntil: 4_000_000_000,
			ContextTokens: 500, InputTokens: 400, OutputTokens: 330, WireBytes: 1700,
			ContextFraming: 18, BillingFraming: 31, OutputIncludesReasoning: true,
		},
		MinimumOutput: 64, DesiredOutput: 300,
		TokensRemaining: 360, CostMicrosRemaining: 1_000_000, PointsRemaining: 1_000_000,
	}
	quote, err := QuoteText(input)
	if err != nil {
		t.Fatal(err)
	}
	budget := quote.EffectiveBudget
	if budget.BillableInputTokens <= budget.ContextInputTokens ||
		budget.OutputTokens != input.Budget.TokensRemaining-budget.BillableInputTokens ||
		budget.WireBytes != input.Budget.Capacity.WireBytes || old.InputHash == quote.InputHash {
		t.Fatalf("unexpected frozen quote: %+v", quote)
	}
	raw, err := (TextProfileSnapshot{Profile: profile, Budget: input.Budget}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	var legacy ModelProfile
	if json.Unmarshal(raw, &legacy) != nil || legacy.Validate() == nil {
		t.Fatal("a legacy worker could dispatch the dynamic contract")
	}
	snapshot, err := DecodeTextProfileSnapshot(raw)
	if err != nil || snapshot.Profile != profile || snapshot.Budget != input.Budget {
		t.Fatalf("frozen plan did not round trip: %+v %v", snapshot, err)
	}
	input.Budget.TokensRemaining -= 12
	smaller, err := QuoteText(input)
	if err != nil || smaller.EffectiveBudget.OutputTokens != budget.OutputTokens-12 || smaller.InputHash == quote.InputHash {
		t.Fatalf("remaining tokens did not constrain the quote: %+v %v", smaller, err)
	}
	input.Budget.PointsRemaining, err = profile.OfficialTariff.ReserveTextMicropoints(budget.BillableInputTokens, 75)
	if err != nil {
		t.Fatal(err)
	}
	pointBound, err := QuoteText(input)
	if err != nil || pointBound.EffectiveBudget.OutputTokens != 75 {
		t.Fatalf("points did not constrain the quote: %+v %v", pointBound, err)
	}
	input.Budget.PointsRemaining = 0
	if _, err := QuoteText(input); !errors.Is(err, ErrTextBudgetInsufficient) {
		t.Fatalf("wanted budget refusal, got %v", err)
	}
	input.Budget.Capacity.OutputIncludesReasoning = false
	if _, err := QuoteText(input); !errors.Is(err, ErrTextCapacityUnknown) {
		t.Fatalf("wanted unknown capacity refusal, got %v", err)
	}
	input.Budget = TextBudgetRequest{}
	again, err := QuoteText(input)
	if err != nil || old != again {
		t.Fatalf("legacy quote changed: %+v %v", again, err)
	}
	rawOld, err := (TextProfileSnapshot{Profile: profile}).Encode()
	original, _ := json.Marshal(profile)
	if err != nil || !bytes.Equal(rawOld, original) {
		t.Fatal("legacy profile bytes changed")
	}
}
