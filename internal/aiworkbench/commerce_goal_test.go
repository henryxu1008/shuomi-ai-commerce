package aiworkbench

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

func TestCommerceGoalProfileFreezesSeparateAllocationAndHistory(t *testing.T) {
	p := CommerceGoalProfile{RouteID: "isolated-adk", Revision: "r1", ProjectID: "aa7a7ba8-8947-466a-83ab-ccffd819350f", Limits: agent.Limits{Steps: 16, ModelCalls: 8, Tokens: 1000, CostMicros: 100, Currency: "USD", Runtime: time.Minute}}
	raw, e := p.Encode()
	if e != nil {
		t.Fatal(e)
	}
	rt, ok := DecodeCommerceGoalProfile(raw)
	if !ok || rt != p {
		t.Fatal("valid goal route not recovered")
	}
	var pretty bytes.Buffer
	_ = json.Indent(&pretty, raw, "", "  ")
	if rt, ok := DecodeCommerceGoalProfile(pretty.Bytes()); !ok || rt != p {
		t.Fatal("database JSON loss")
	}
	if _, ok := DecodeCommerceGoalProfile([]byte(`{"kind":"legacy","profile":{}}`)); ok {
		t.Fatal("legacy route accepted")
	}
	for _, change := range []func(*CommerceGoalProfile){func(v *CommerceGoalProfile) { v.ProjectID = "foreign key" }, func(v *CommerceGoalProfile) { v.Limits.ModelCalls = 9 }, func(v *CommerceGoalProfile) { v.Limits.Steps = 17 }, func(v *CommerceGoalProfile) { v.Limits.Tokens = 0 }, func(v *CommerceGoalProfile) { v.Revision = "" }} {
		bad := p
		change(&bad)
		if _, e := bad.Encode(); e == nil {
			t.Fatal("invalid admission", bad)
		}
	}
	extra := append([]byte(`{"unapproved":true,`), raw[1:]...)
	if _, ok := DecodeCommerceGoalProfile(extra); ok {
		t.Fatal("unknown grant field accepted")
	}
	h := []Message{{ID: "original", Author: AuthorUser, Content: "Can we compare?"}}
	digest := p.InputDigest(FrozenScope{}, "inv", h)
	if len(digest) != 64 {
		t.Fatal(digest)
	}
	h[0].CreatedAt = time.Now()
	if p.InputDigest(FrozenScope{}, "inv", h) != digest {
		t.Fatal("incidental time became authority")
	}
	h[0].Content = "another goal"
	if p.InputDigest(FrozenScope{}, "inv", h) == digest {
		t.Fatal("message replacement accepted")
	}
	h[0].Content = "Can we compare?"
	p.ProjectID = ""
	if p.InputDigest(FrozenScope{}, "inv", h) == digest {
		t.Fatal("project restriction was not frozen")
	}
}
