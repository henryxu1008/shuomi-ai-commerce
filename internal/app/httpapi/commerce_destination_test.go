package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

func TestCommerceGoalSourcePublicationPinsOneProjectAndRecipient(t *testing.T) {
	id := agent.ExecutionIdentity{OrganizationID: "org", ActorID: "user", MemberID: "member"}
	project, chat, msg := uuid.NewString(), uuid.NewString(), uuid.NewString()
	b, e := agent.NewMessageGoalBinding(chat, msg, id.MemberID, project)
	if e != nil {
		t.Fatal(e)
	}
	d := aiworkbench.CommerceGoalDeployment{Task: aiworkbench.CommerceGoalSettings{OrganizationID: id.OrganizationID, ProjectID: project, DisclosureRevision: "project-source-policy-v1", Limits: agent.Limits{Steps: 8, ModelCalls: 4, Tokens: 8000, CostMicros: 1000, Currency: "USD", Runtime: time.Minute}, MaxMicropoints: 1000}, Destinations: []aiworkbench.CommerceGoalDestination{{Owner: "recipient", ConnectionID: "connection", CredentialVersion: "credential-v1", EndpointDigest: strings.Repeat("c", 64)}}}
	gate := configuredCommerceDestination{d}
	// This endpoint only verifies the source publication; independent route
	// qualification and source read authority are exercised by the HTTP owner.
	p := CommerceGoalProfile{ProjectID: project, DisclosureRevision: d.Task.DisclosureRevision, CredentialOwner: d.Destinations[0].Owner, Model: aicapability.ModelProfile{CredentialVersion: d.Destinations[0].CredentialVersion, ConnectionID: d.Destinations[0].ConnectionID, EndpointIdentityDigest: d.Destinations[0].EndpointDigest}}
	check := func(id agent.ExecutionIdentity, p CommerceGoalProfile, b agent.Binding) error {
		return gate.AuthorizeCommerceGoalDisclosure(context.Background(), id, p, b, nil)
	}
	if e := check(id, p, b); e != nil {
		t.Fatal(e)
	}
	for _, change := range []func(*CommerceGoalProfile){func(v *CommerceGoalProfile) { v.ProjectID = uuid.NewString() }, func(v *CommerceGoalProfile) { v.DisclosureRevision = "replaced" }, func(v *CommerceGoalProfile) { v.CredentialOwner = "another" }, func(v *CommerceGoalProfile) { v.Model.ConnectionID = "another" }, func(v *CommerceGoalProfile) { v.Model.CredentialVersion = "replaced" }, func(v *CommerceGoalProfile) { v.Model.EndpointIdentityDigest = strings.Repeat("d", 64) }} {
		other := p
		change(&other)
		if check(id, other, b) == nil {
			t.Fatal("accepted unrelated source/destination")
		}
	}
	wrong := id
	wrong.OrganizationID = "other"
	if check(wrong, p, b) == nil {
		t.Fatal("cross organization")
	}
	wrong = id
	wrong.MemberID = "other"
	if check(wrong, p, b) == nil {
		t.Fatal("cross membership")
	}
	unbound, _ := agent.NewMessageGoalBinding(chat, msg, id.MemberID, "")
	if check(id, p, unbound) == nil {
		t.Fatal("unbound research project")
	}
	// A project disclosure can't grant permission to export general history.
	gate.d.Task.ProjectID = ""
	if check(id, p, b) == nil {
		t.Fatal("promoted scope to all projects")
	}
}

func TestCommerceGoalWireOnlyOptionalOpaqueRouteOrApproval(t *testing.T) {
	base := `{"content":"hello","plainReply":"chat-plain-reply-v2"`
	approval := `,"commerceGoalApproval":"` + strings.Repeat("a", 64) + `"`
	route := `,"commerceGoalRouteRevision":"` + strings.Repeat("b", 64) + `"`
	for _, tc := range []struct {
		raw string
		ok  bool
	}{
		{base + "}", true}, {base + approval + "}", true}, {base + route + "}", true},
		{base + route + approval + "}", false}, {base + route + route + "}", false},
		{base + `,"commerceGoalRouteRevision":null}`, false}, {base + `,"commerceGoalRouteRevision":""}`, false},
		{`{"content":"hello"` + route + `}`, false}, {base + route + `,"maxMicropoints":20}`, false},
		{base + `,"commerceGoalApproval":null}`, false}, {base + `,"commerceGoalApproval":""}`, false},
		{base + approval + approval + "}", false}, {base + approval + `,"maxMicropoints":20}`, false},
		{`{"content":"hello"` + approval + `}`, false}, {`{"plainReply":"chat-plain-reply-v2"` + approval + `}`, false},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.raw))
		c.Request.Header.Set("Content-Type", "application/json")
		var m workbenchMessageBody
		if err := workbenchJSON(c, &m); (err == nil) != tc.ok {
			t.Fatalf("body=%s err=%v", tc.raw, err)
		}
	}
}

func TestConfiguredCommerceSendRequiresNativeOwner(t *testing.T) {
	models := &commerceGoalApplication{models: CommerceGoalModels{dynamic: true, governed: true}}
	legacy := &aiWorkbenchApplication{allowedOrganizationIDs: []string{"org"}, commerceGoals: models, agent: &productAgentApplication{}, plan: &workbenchPlanner{}}
	if !legacy.dynamicCommerceChat("org") || legacy.configuredCommerceChat("org") {
		t.Fatal("a full workbench's dynamic offer cannot replace its ordinary model")
	}
	// Even a current CAS must not claim admission where the native port is absent.
	in := aiworkbench.MessageInput{PlainReply: aiworkbench.PlainReplyVersion, Content: "question", CommerceGoalRouteRevision: strings.Repeat("a", 64)}
	if _, selected, err := legacy.admitCommerceGoal(context.Background(), aiworkbench.Scope{OrganizationID: "org"}, aiworkbench.Conversation{}, "member", aiworkbench.FrozenScope{}, in); !selected || err != aiworkbench.ErrProposalStale {
		t.Fatal("non-native configured send reached another owner")
	}
	native := &aiWorkbenchApplication{allowedOrganizationIDs: []string{"org"}, commerceGoals: models, commerceGoalRuntime: &commerceGoalRuntime{}, conversationOnly: true}
	native.service = &aiworkbench.Service{Plan: commerceGoalPlanningPort{app: native}}
	if !native.configuredCommerceChat("org") || native.configuredCommerceChat("other") || configuredCommerceProfile(CommerceGoalProfile{}) {
		t.Fatal("incorrect configured owner or profile")
	}
	native.service.Plan = commerceGoalPlanningPort{app: legacy}
	if native.configuredCommerceChat("org") {
		t.Fatal("wrong planning owner")
	}
	native.service.Plan = commerceGoalPlanningPort{app: native}
	native.conversationOnly = false
	if native.configuredCommerceChat("org") {
		t.Fatal("not a native storage-only Chat")
	}
}
