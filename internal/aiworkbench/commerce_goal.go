package aiworkbench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	strict "sigs.k8s.io/json"
)

// The ordinary message owner freezes the independently admitted tool-capable
// route. A one-call plain-text model profile is never interpreted as this grant.
const CommerceGoalProfileKind = "commerce-goal-chat-v1"
const CommerceGoalContent = "此回复引用了经营资料。"
const CommerceLongReplyContent = "此回复已保存。"
const CommerceGoalMessageKind = "COMMERCE_GOAL_REF"

type CommerceGoalProfile struct {
	// Nonsecret fields are frozen only when the original message accepts a qualified
	// route. omitzero preserves historical offline profile bytes and input digests.
	Model              aicapability.ModelProfile `json:"model,omitzero"`
	TextOnly           bool                      `json:"textOnly,omitempty"`
	Qualification      string                    `json:"qualification,omitempty"`
	MaxMicropoints     int64                     `json:"maxMicropoints,omitempty"`
	DisclosureRevision string                    `json:"disclosureRevision,omitempty"`
	CredentialOwner    string                    `json:"credentialOwner,omitempty"`
	ProjectID          string                    `json:"projectId,omitempty"`
	RouteID            string
	Revision           string
	Limits             agent.Limits
}

func (p CommerceGoalProfile) Valid() bool {
	if p.ProjectID != "" {
		id, e := uuid.Parse(p.ProjectID)
		if e != nil || id.String() != p.ProjectID || id == uuid.Nil {
			return false
		}
	}
	if p.TextOnly && !p.Model.CountedCommerceAction() {
		return false
	}
	if p.Qualified() {
		if !p.Model.CommerceDecisionShape() || p.Model.Validate() != nil || p.Model.RoutingPolicyVersion != p.Revision || !ValidCommerceDigest(p.Qualification) || !agent.ValidID(p.DisclosureRevision) || !agent.ValidID(p.CredentialOwner) || p.MaxMicropoints < 0 ||
			!(p.Model.BillingMode == aicapability.ModelPlatformPoints && p.MaxMicropoints > 0 && p.Limits.Currency == p.Model.Currency || p.Model.BillingMode == aicapability.ModelUsageOnly && p.MaxMicropoints == 0) {
			return false
		}
	} else if p.Qualification != "" || p.MaxMicropoints != 0 || p.DisclosureRevision != "" || p.CredentialOwner != "" {
		return false
	}
	return agent.ValidID(p.RouteID) && agent.ValidID(p.Revision) && p.Limits.Valid() && p.Limits.Steps <= 16 && p.Limits.ModelCalls <= 8 && p.Limits.Runtime <= 2*time.Minute
}

func (p CommerceGoalProfile) ValidReferenceContent(content string) bool {
	return content == CommerceGoalContent || content == CommerceLongReplyContent && p.Model.LongCommerceReplies()
}

func (p CommerceGoalProfile) Qualified() bool { return p.Model != (aicapability.ModelProfile{}) }
func ValidCommerceDigest(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'f' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

// OfferRevision is not a grant or secret. One authenticated POST assents to
// these exact terms for its original message; its idempotent receipt freezes them.
func (p CommerceGoalProfile) OfferRevision(id agent.ExecutionIdentity, chat string) string {
	return p.routeRevision("commerce-task-approval-v1", id, chat)
}

// ConfiguredRouteRevision is a non-secret consistency check for the configured
// Chat path. It does not represent a separately approved fee or disclosure.
func (p CommerceGoalProfile) ConfiguredRouteRevision(id agent.ExecutionIdentity, chat string) string {
	return p.routeRevision("commerce-configured-route-v1", id, chat)
}

func (p CommerceGoalProfile) routeRevision(purpose string, id agent.ExecutionIdentity, chat string) string {
	if !p.Qualified() || !p.Valid() || !agent.ValidID(id.OrganizationID) || !agent.ValidID(id.ActorID) || !agent.ValidID(id.MemberID) || !agent.ValidID(chat) {
		return ""
	}
	h := sha256.New()
	_ = json.NewEncoder(h).Encode(struct {
		Purpose      string
		Identity     agent.ExecutionIdentity
		Conversation string
		Profile      CommerceGoalProfile
	}{purpose, id, chat, p})
	return hex.EncodeToString(h.Sum(nil))
}

// MatchesMessageRoute preserves the distinct provenance of historical explicit
// approvals and current configured sends; an empty match is offline-only.
func (p CommerceGoalProfile) MatchesMessageRoute(w WorkScope, id agent.ExecutionIdentity, chat string) bool {
	if w.CommerceGoalRouteRevision != "" {
		return w.CommerceGoalApproval == "" && w.CommerceGoalRouteRevision == p.ConfiguredRouteRevision(id, chat)
	}
	return w.CommerceGoalApproval == p.OfferRevision(id, chat)
}

// ConfiguredText is the existing enterprise-owned shared Chat composition.
func (p CommerceGoalProfile) ConfiguredText() bool {
	return p.Qualified() && p.TextOnly && p.Model.CountedCommerceAction() && p.Model.BillingMode == aicapability.ModelUsageOnly
}

// A one-message approval and the configured route have distinct disclosure scopes.
func (p CommerceGoalProfile) AllowsOrdinaryHistory(w WorkScope, id agent.ExecutionIdentity, chat string) bool {
	w.HistoryStartSequence = 0
	return p.ConfiguredText() && p.ProjectID == "" && p.CredentialOwner == id.OrganizationID &&
		w.OnlyPlainReply() && w.CommerceGoalRouteRevision != "" && p.MatchesMessageRoute(w, id, chat)
}

// DirectReplyBinding associates an eligible inline terminal with the precise
// original command. It is included only in the existing terminal digest.
func (c PlanningCommand) DirectReplyBinding() string {
	if !c.PlainReplyCommand() || c.WorkScope.CommerceGoalRouteRevision == "" || !ValidCommerceDigest(c.InputHash) {
		return ""
	}
	p, ok := DecodeCommerceGoalProfile(c.ModelProfile)
	id := agent.ExecutionIdentity{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID, MemberID: c.MemberID}
	if !ok || p.DisclosureRevision != c.ScopeDigest || !p.AllowsOrdinaryHistory(c.WorkScope, id, c.ConversationID) {
		return ""
	}
	return scopeDigest(struct {
		Key, Invocation, User, Input, Route string
		First, Sequence                     uint64
	}{c.IdempotencyKey, c.PlannerInvocationID, c.UserMessageID, c.InputHash, c.WorkScope.CommerceGoalRouteRevision, c.WorkScope.HistoryStartSequence, c.SourceSequence})
}

type goalEnvelope struct {
	Kind    string              `json:"kind"`
	Profile CommerceGoalProfile `json:"profile"`
}

func (p CommerceGoalProfile) Encode() ([]byte, error) {
	if !p.Valid() {
		return nil, ErrInvalid
	}
	return json.Marshal(goalEnvelope{CommerceGoalProfileKind, p})
}
func DecodeCommerceGoalProfile(raw []byte) (CommerceGoalProfile, bool) {
	var e goalEnvelope
	violations, err := strict.UnmarshalStrict(raw, &e)
	if err != nil || len(violations) != 0 || e.Kind != CommerceGoalProfileKind || !e.Profile.Valid() {
		return CommerceGoalProfile{}, false
	}
	return e.Profile, true
}
func (p CommerceGoalProfile) InputDigest(f FrozenScope, invocation string, history []Message) string {
	h := sha256.New()
	// Only the frozen source messages and route determine invocation input;
	// UI projections and incidental storage timestamps are not model inputs.
	fields := []string{CommerceGoalProfileKind, f.Digest(), invocation}
	for _, m := range history {
		fields = append(fields, m.ID, string(m.Author), m.Content)
	}
	_ = json.NewEncoder(h).Encode(p)
	_ = json.NewEncoder(h).Encode(fields)
	return hex.EncodeToString(h.Sum(nil))
}
