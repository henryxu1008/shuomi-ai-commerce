package imageagent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

// ProductImageStyle identifies the immutable template used at task creation.
// Background is the bounded preference needed by the planning prompt. The
// template owner retains the full document for later use at this exact version.
type ProductImageStyle struct {
	Template       agentconfig.TemplateRef `json:"template"`
	TemplateDigest string                  `json:"templateDigest"`
	Background     string                  `json:"background"`
}

func FreezeProductImageStyle(ref agentconfig.TemplateRef, exact agentconfig.Template) (ProductImageStyle, error) {
	if exact.TemplateID != ref.TemplateID || exact.AgentID != agentconfig.ImageAgentID || exact.Version != ref.Revision ||
		exact.Lifecycle != "ACTIVE" || exact.TargetPlatform != "product" || exact.Image == nil || exact.Image.Validate() != nil {
		return ProductImageStyle{}, ErrValidation
	}
	raw, err := json.Marshal(exact.Image)
	if err != nil {
		return ProductImageStyle{}, ErrValidation
	}
	digest := sha256.Sum256(raw)
	frozen := ProductImageStyle{Template: ref, TemplateDigest: hex.EncodeToString(digest[:]), Background: exact.Image.Background}
	if !frozen.Valid() {
		return ProductImageStyle{}, ErrValidation
	}
	return frozen, nil
}

func (s ProductImageStyle) Valid() bool {
	version, revisionErr := agentconfig.ParseModeRevision(s.Template.Revision)
	return agentconfig.UUID(s.Template.TemplateID) && revisionErr == nil && version > 0 && agentconfig.ImageDigest(s.TemplateDigest) &&
		strings.TrimSpace(s.Background) != "" && agentconfig.ValidSetText(s.Background, agentconfig.MaxSetBackgroundBytes)
}
