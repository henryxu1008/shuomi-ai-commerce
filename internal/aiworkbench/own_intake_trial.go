package aiworkbench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// OwnIntakeTrial configures only the first-party, single-enterprise proposal
// consumer. A nil Send approval permits drafts and history without dispatch.
type OwnIntakeTrial struct {
	Organization string              `json:"organization"`
	Connection   string              `json:"connection"`
	Credential   string              `json:"credentialVersion"`
	Send         *OwnIntakeTrialSend `json:"send,omitempty"`
}

// One exact set of materials on one card can be dispatched at most once, as
// enforced by the existing immutable claim for that input hash.
type OwnIntakeTrialSend struct {
	Protocol     string    `json:"protocol,omitempty"`
	AnalysisHash string    `json:"analysisHash,omitempty"`
	Previous     string    `json:"previous,omitempty"`
	Actor        string    `json:"actor"`
	Member       string    `json:"member"`
	Conversation string    `json:"conversation"`
	Message      string    `json:"message"`
	MaterialHash string    `json:"materialHash"`
	ExpiresAt    time.Time `json:"expiresAt"`
}

func (t OwnIntakeTrial) Valid() bool {
	if !credential.ValidID(t.Organization) || t.Organization == credential.PlatformOwner ||
		!credential.IsRegisteredConnection(t.Connection) || !credential.ValidID(t.Credential) ||
		!strings.HasPrefix(t.Credential, "channel-credential-v1:") {
		return false
	}
	if t.Send == nil {
		return true
	}
	s := t.Send
	if s.Protocol != "" || s.AnalysisHash != "" || s.Previous != "" {
		if s.Protocol != OwnProposalV2 || s.AnalysisHash != OwnAnalysisHash(s.MaterialHash) || !validPrevious(s.Previous) {
			return false
		}
	}
	c, ce := uuid.Parse(s.Conversation)
	m, me := uuid.Parse(s.Message)
	hash, he := hex.DecodeString(s.MaterialHash)
	return credential.ValidID(s.Actor) && credential.ValidID(s.Member) &&
		ce == nil && c != uuid.Nil && c.String() == s.Conversation &&
		me == nil && m != uuid.Nil && m.String() == s.Message &&
		he == nil && len(hash) == 32 && hex.EncodeToString(hash) == s.MaterialHash && !s.ExpiresAt.IsZero()
}

func (t OwnIntakeTrial) AllowsSend(now time.Time, scope Scope, member, conversation, message, materialHash, previous string) bool {
	s := t.Send
	return s != nil && s.Protocol == OwnProposalV2 && s.AnalysisHash == OwnAnalysisHash(materialHash) && s.Previous == previous && now.Before(s.ExpiresAt) && t.Organization == scope.OrganizationID && s.Actor == scope.ActorID &&
		s.Member == member && s.Conversation == conversation && s.Message == message && s.MaterialHash == materialHash
}

const OwnProposalV2 = "own-product-intake-proposal-v2"

func OwnAnalysisHash(material string) string {
	digest := sha256.Sum256([]byte(OwnProposalV2 + "\x00" + material))
	return hex.EncodeToString(digest[:])
}

// Stored on the original immutable claim. The claim key, actor and material
// revision remain the source of truth; no mutable retry status is maintained.
type OwnAnalysis struct {
	Protocol, Material, Previous, Run, Invocation string
	Confirmed                                     bool
}

func validPrevious(key string) bool {
	id, err := uuid.Parse(key)
	return key == "" || err == nil && id != uuid.Nil && id.String() == key
}
func (a OwnAnalysis) Receipt() string { data, _ := json.Marshal(a); return string(data) }
func ParseOwnAnalysis(raw, hash string) (*OwnAnalysis, error) {
	var a OwnAnalysis
	if json.Unmarshal([]byte(raw), &a) != nil || a.Receipt() != raw || a.Protocol != OwnProposalV2 || !a.Confirmed ||
		!validPrevious(a.Previous) || (a.Previous == "") != (a.Run == "") || (a.Previous == "") != (a.Invocation == "") || hash != OwnAnalysisHash(a.Material) {
		return nil, ErrInvalid
	}
	return &a, nil
}
