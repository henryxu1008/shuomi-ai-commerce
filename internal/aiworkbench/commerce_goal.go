package aiworkbench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	strict "sigs.k8s.io/json"
)

// The ordinary message owner freezes the independently admitted tool-capable
// route. A one-call plain-text model profile is never interpreted as this grant.
const CommerceGoalProfileKind = "commerce-goal-chat-v1"
const CommerceGoalContent = "此回复引用了经营资料。"
const CommerceGoalMessageKind = "COMMERCE_GOAL_REF"

type CommerceGoalProfile struct {
	ProjectID string `json:"projectId,omitempty"`
	RouteID   string
	Revision  string
	Limits    agent.Limits
}

func (p CommerceGoalProfile) Valid() bool {
	if p.ProjectID != "" {
		id, e := uuid.Parse(p.ProjectID)
		if e != nil || id.String() != p.ProjectID || id == uuid.Nil {
			return false
		}
	}
	return agent.ValidID(p.RouteID) && agent.ValidID(p.Revision) && p.Limits.Valid() && p.Limits.Steps <= 16 && p.Limits.ModelCalls <= 8 && p.Limits.Runtime <= 2*time.Minute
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
