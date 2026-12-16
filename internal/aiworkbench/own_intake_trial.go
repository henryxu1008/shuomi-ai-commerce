package aiworkbench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// OwnProductAnalysis binds the enterprise's registered connection. The
// existing agent activation and member permissions are checked at execution.
type OwnProductAnalysis struct {
	Organization string `json:"organization"`
	Connection   string `json:"connection"`
	Credential   string `json:"credentialVersion"`
}

func (t OwnProductAnalysis) Valid() bool {
	return credential.ValidID(t.Organization) && t.Organization != credential.PlatformOwner &&
		credential.IsRegisteredConnection(t.Connection) && credential.ValidID(t.Credential) &&
		strings.HasPrefix(t.Credential, "channel-credential-v1:")
}

// A fresh, user-initiated claim is sufficient. It still has to identify
// this enterprise, a real card and a well-formed, confirmed analysis.
func (t OwnProductAnalysis) AllowsAnalysis(scope Scope, member, conversation, message string, a OwnAnalysis) bool {
	if !t.Valid() || t.Organization != scope.OrganizationID || !credential.ValidID(scope.ActorID) || !credential.ValidID(member) ||
		conversation == "" || message == "" || !validPrevious(conversation) || !validPrevious(message) {
		return false
	}
	digest, err := hex.DecodeString(a.Material)
	return err == nil && len(digest) == sha256.Size && hex.EncodeToString(digest) == a.Material && a.valid()
}

const OwnProposalV2 = "own-product-intake-proposal-v2"

func OwnAnalysisHash(material string) string {
	digest := sha256.Sum256([]byte(OwnProposalV2 + "\x00" + material))
	return hex.EncodeToString(digest[:])
}

func OwnManualRetryHash(v2 string) string {
	digest := sha256.Sum256([]byte("own-intake:v2:manual-retry-once" + "\x00" + v2))
	return hex.EncodeToString(digest[:])
}

func (a OwnAnalysis) Hash() string {
	h := OwnAnalysisHash(a.Material)
	if a.ManualRetry {
		return OwnManualRetryHash(h)
	}
	return h
}

// Stored on the original immutable claim. The claim key, actor and material
// revision remain the source of truth; no mutable retry status is maintained.
type OwnAnalysis struct {
	Protocol, Material, Previous, Run, Invocation string
	Confirmed                                     bool
	// The retry links to its predecessor by key. Its own Run is created
	// after claim, and is read through the new request key.
	ManualRetry bool `json:",omitempty"`
}

func validPrevious(key string) bool {
	id, err := uuid.Parse(key)
	return key == "" || err == nil && id != uuid.Nil && id.String() == key
}
func (a OwnAnalysis) Receipt() string { data, _ := json.Marshal(a); return string(data) }
func (a OwnAnalysis) valid() bool {
	if a.Protocol != OwnProposalV2 || !a.Confirmed || !validPrevious(a.Previous) {
		return false
	}
	if a.ManualRetry {
		return a.Previous != "" && a.Run == "" && a.Invocation == ""
	}
	return (a.Previous == "") == (a.Run == "") && (a.Previous == "") == (a.Invocation == "")
}

func ParseOwnAnalysis(raw, hash string) (*OwnAnalysis, error) {
	var a OwnAnalysis
	if json.Unmarshal([]byte(raw), &a) != nil || a.Receipt() != raw || !a.valid() || hash != a.Hash() {
		return nil, ErrInvalid
	}
	if a.ManualRetry {
		b, err := hex.DecodeString(a.Material)
		if err != nil || len(b) != sha256.Size || hex.EncodeToString(b) != a.Material {
			return nil, ErrInvalid
		}
	}
	return &a, nil
}
