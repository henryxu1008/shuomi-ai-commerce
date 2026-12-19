package routeconfig

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	c "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const platformSettingsPrefix = "ai.models.platform-model-settings-drafts."

func PlatformSettingsDraftScope(conn string) Scope {
	return Scope{OrganizationID: c.PlatformOwner, Capability: platformSettingsPrefix + conn}
}

// Administrative intentions, not model facts. No runtime consumes these records.
type PlatformModelSettings struct {
	Tools         string `json:"tools,omitempty"`
	Vision        string `json:"vision,omitempty"`
	JSON          string `json:"json,omitempty"`
	Reason        string `json:"reason,omitempty"`
	ContextWindow *int64 `json:"contextWindow,omitempty"`
	Effort        string `json:"effort,omitempty"`
}

func (s PlatformModelSettings) Valid() bool {
	for _, v := range []string{s.Tools, s.Vision, s.JSON, s.Reason} {
		if v != "" && v != "allow" && v != "deny" {
			return false
		}
	}
	return (s.ContextWindow == nil || (*s.ContextWindow > 0 && *s.ContextWindow <= 999999999999)) && (s.Effort == "" || s.Reason != "deny" && (s.Effort == "low" || s.Effort == "medium" || s.Effort == "high"))
}

type SettingsTarget struct {
	Source string `json:"source"`
	Model  string `json:"model"`
}

func (t SettingsTarget) Valid() bool {
	return (t.Source == "bailian-draft" || t.Source == "registered-text" || t.Source == "fixed-mini" && t.Model == aicapability.OpenAIFixedMiniDiagnosticModel) && aicapability.ValidRegisteredPlainChatModel(t.Model)
}

type PlatformSettingsEntry struct {
	SettingsTarget
	OriginVersion string                `json:"originVersion"`
	Settings      PlatformModelSettings `json:"settings"`
}
type PlatformModelSettingsDrafts struct {
	ConnectionID   string                  `json:"connectionId"`
	Entries        []PlatformSettingsEntry `json:"entries"`
	Changed        PlatformSettingsEntry   `json:"changed"`
	MemberID       string                  `json:"memberId"`
	OrganizationID string                  `json:"organizationId"`
	ProjectID      string                  `json:"projectId"`
}

func (v *PlatformModelSettingsDrafts) Valid(connection string) bool {
	if v == nil || !c.IsRegisteredConnection(connection) || v.ConnectionID != connection || len(v.Entries) > 128 || !ValidFact(v.MemberID, 128) || !ValidFact(v.OrganizationID, 128) || !ValidFact(v.ProjectID, 128) {
		return false
	}
	seen := map[SettingsTarget]bool{}
	for _, x := range v.Entries {
		if !x.Valid() || !aicapability.IsScopedCommandID("ms-origin-", x.OriginVersion) || !x.Settings.Valid() || seen[x.SettingsTarget] {
			return false
		}
		seen[x.SettingsTarget] = true
	}
	return v.Changed.Valid() && aicapability.IsScopedCommandID("ms-origin-", v.Changed.OriginVersion) && v.Changed.Settings.Valid()
}
