package agentconfig

import (
	"context"
	"encoding/hex"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

const ImageSnapshotContext = "product-image-set-v1"
const ProviderImageUsageUnit = "provider-image-count-v1"

type ImageRunLimits struct {
	UnitVersion    string `json:"unitVersion"`
	Images         int    `json:"images"`
	Points         int64  "json:\"points,string\""
	ElapsedSeconds int64  `json:"elapsedSeconds"`
}

func (l ImageRunLimits) Valid() bool {
	validUsage := l.UnitVersion == ProviderImageUsageUnit && l.Images > 0 && l.Images <= MaxSetTasks && l.Points == 0
	validPoints := l.UnitVersion == "ai-micropoint-v1" && l.Images > 0 && l.Images <= MaxSetTasks && l.Points > 0
	return (validUsage || validPoints) && l.ElapsedSeconds > 0 && l.ElapsedSeconds <= 3600
}

func (l ImageRunLimits) Within(ceiling ImageRunLimits) bool {
	return l.Valid() && ceiling.Valid() && l.Images <= ceiling.Images && l.Points <= ceiling.Points && l.ElapsedSeconds <= ceiling.ElapsedSeconds
}

func ImageDigest(s string) bool {
	decoded, err := hex.DecodeString(s)
	return err == nil && len(decoded) == 32 && hex.EncodeToString(decoded) == s
}

// Image configuration deliberately carries no title Request or Knowledge.
// Parameters live in the exact immutable template revision; metadata is bounded.
type ImageStartCommand struct {
	ExpectedModeRevision                                   string
	Scope                                                  agent.Scope
	MemberID, RequestKey, ContextID, RunID, TargetPlatform string
	SourceDigest, InputDigest                              string
	Template                                               *TemplateRef
	HardLimits                                             ImageRunLimits
	Derived                                                *DerivedImageParameters `json:",omitempty"`
	// InputDigest already binds the selected method. The repository uses this
	// exact ref for admission, outside the existing snapshot fingerprint.
	ImageSkillRef *agent.SkillVersionRef `json:"-"`
}

type ImageConfigurationSnapshot struct {
	ExpectedModeRevision                                   string
	ModeSnapshotRef                                        agent.ModeSnapshotRef
	ID, Digest                                             string
	Scope                                                  agent.Scope
	MemberID, RequestKey, ContextID, RunID, TargetPlatform string
	AgentVersion, Epoch, AgentRevision                     string
	SourceDigest, InputDigest, ParametersDigest            string
	Template                                               TemplateRef
	HardLimits                                             ImageRunLimits
	Derived                                                *DerivedImageParameters `json:",omitempty"`
	Parameters                                             SetTemplate             `json:"-"`
}

const ProductImageDerivedParametersVersion = "product-image-approved-goals-v1"

// DerivedImageParameters lives only in a configuration snapshot for one
// autonomous Product Image run. It never becomes an enterprise template.
type DerivedImageParameters struct {
	Version    string      `json:"version"`
	PlanDigest string      `json:"planDigest"`
	Parameters SetTemplate `json:"parameters"`
}

func (p DerivedImageParameters) Valid() bool {
	return p.Version == ProductImageDerivedParametersVersion && ImageDigest(p.PlanDigest) && p.Parameters.Validate() == nil
}

func (s ImageConfigurationSnapshot) Ref() agent.ConfigurationSnapshotRef {
	return agent.ConfigurationSnapshotRef{Kind: SnapshotKind, ID: s.ID, Digest: s.Digest}
}

type ImageRunAdmissionCommand struct {
	Scope                                              agent.Scope
	Snapshot                                           agent.ConfigurationSnapshotRef
	MemberID, RunID, ConfirmActionID                   string
	SourceDigest, InputDigest, PlanDigest, QuoteDigest string
	Limits                                             ImageRunLimits
}

type ImageRunAdmissionReceipt struct {
	ID, Digest           string
	Command              ImageRunAdmissionCommand
	AdmittedAt, Deadline time.Time
}

type ImageConfigurationRepository interface {
	PrepareImageConfiguration(context.Context, ImageStartCommand) (ImageConfigurationSnapshot, error)
	LoadImageConfiguration(context.Context, agent.Scope, agent.ConfigurationSnapshotRef) (ImageConfigurationSnapshot, error)
	AdmitImageRun(context.Context, ImageRunAdmissionCommand, ImageRunLimits) (ImageRunAdmissionReceipt, error)
	ReadImageRunAdmission(context.Context, agent.Scope, agent.ConfigurationSnapshotRef) (ImageRunAdmissionReceipt, error)
}
