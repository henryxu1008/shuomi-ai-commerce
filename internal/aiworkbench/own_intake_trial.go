package aiworkbench

import (
	"encoding/hex"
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
	c, ce := uuid.Parse(s.Conversation)
	m, me := uuid.Parse(s.Message)
	hash, he := hex.DecodeString(s.MaterialHash)
	return credential.ValidID(s.Actor) && credential.ValidID(s.Member) &&
		ce == nil && c != uuid.Nil && c.String() == s.Conversation &&
		me == nil && m != uuid.Nil && m.String() == s.Message &&
		he == nil && len(hash) == 32 && hex.EncodeToString(hash) == s.MaterialHash && !s.ExpiresAt.IsZero()
}

func (t OwnIntakeTrial) AllowsSend(now time.Time, scope Scope, member, conversation, message, materialHash string) bool {
	s := t.Send
	return s != nil && now.Before(s.ExpiresAt) && t.Organization == scope.OrganizationID && s.Actor == scope.ActorID &&
		s.Member == member && s.Conversation == conversation && s.Message == message && s.MaterialHash == materialHash
}
