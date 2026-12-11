package contentagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

// ConfirmedSellingPointScope binds approved evidence to the existing Product
// version and operator. It carries no model or execution authorization.
type ConfirmedSellingPointScope struct {
	Identity   agent.ExecutionIdentity       `json:"identity"`
	Binding    agent.Binding                 `json:"binding"`
	Evidence   ConfirmedSellingPointEvidence `json:"evidence"`
	Attributes []ConfirmedTrialAttribute     `json:"attributes,omitempty"`
	ExpiresAt  time.Time                     `json:"expiresAt"`
}

func (s *ConfirmedSellingPointScope) Valid() bool {
	return s != nil && s.Identity.Valid() && s.Binding.Valid() &&
		s.Binding.ContextKind == "own_product" && s.Binding.TargetPlatform == "product" &&
		!s.ExpiresAt.IsZero() && s.Evidence.Valid() && ValidConfirmedTrialAttributes(s.Attributes)
}

func (s *ConfirmedSellingPointScope) Applies(identity agent.ExecutionIdentity, binding agent.Binding) bool {
	return s != nil && s.Identity == identity && binding.ContextKind == s.Binding.ContextKind &&
		binding.ContextID == s.Binding.ContextID
}

func (s *ConfirmedSellingPointScope) Digest() string {
	raw, err := json.Marshal(s)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
