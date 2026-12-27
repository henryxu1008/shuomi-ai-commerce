// Package agentconfig owns enterprise activation and versioned configuration.
// Runtime, Knowledge, provider usage and Product review retain their owners.
package agentconfig

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalid      = errors.New("INVALID_REQUEST")
	ErrForbidden    = errors.New("FORBIDDEN")
	ErrNotFound     = errors.New("NOT_FOUND")
	ErrConflict     = errors.New("IDEMPOTENCY_CONFLICT")
	ErrChanged      = errors.New("CONFIGURATION_CHANGED")
	ErrNotEnabled   = errors.New("AGENT_NOT_ENABLED")
	ErrArchived     = errors.New("TEMPLATE_ARCHIVED")
	ErrDefault      = errors.New("TEMPLATE_IS_DEFAULT")
	ErrDefinition   = errors.New("AGENT_DEFINITION_UNAVAILABLE")
	ErrRevision     = errors.New("REVISION_MISMATCH")
	ErrPrecondition = errors.New("PRECONDITION_REQUIRED")
	ErrUnavailable  = errors.New("DEPENDENCY_UNAVAILABLE")
)

const SnapshotKind = "agent-configuration-v1"
const ParameterSchema = "title-config-v1"
const ImageParameterSchema = ImageConfigurationSchema

// OrganizationSet validates one deployment list. A missing, unbounded
// or ambiguous scope admits no organization.
func OrganizationSet(orgs []string) map[string]bool {
	if len(orgs) == 0 || len(orgs) > 64 {
		return nil
	}
	ids := make(map[string]bool, len(orgs))
	for _, org := range orgs {
		if !agent.ValidID(org) || ids[org] {
			return nil
		}
		ids[org] = true
	}
	return ids
}

// SameOrganizations compares two explicit admissions without giving any
// organization precedence by position.
func SameOrganizations(product, workbench []string) bool {
	ids := OrganizationSet(product)
	if ids == nil || len(ids) != len(workbench) {
		return false
	}
	for _, org := range workbench {
		if !ids[org] {
			return false
		}
		delete(ids, org)
	}
	return true
}

// SharedContentScope is used at both deployment and HTTP composition.
// A shared deployment must supply both original policy anchors per tenant.
func SharedContentScope[T any](product, workbench []string, content, planning map[string]T) bool {
	if !SameOrganizations(product, workbench) {
		return false
	}
	if len(product) == 1 {
		return true
	}
	if len(product) != len(content) || len(product) != len(planning) {
		return false
	}
	for _, org := range product {
		if _, ok := content[org]; !ok {
			return false
		}
		if _, ok := planning[org]; !ok {
			return false
		}
	}
	return true
}

func UUID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}
func Platform(s string) bool { return s == "shein" || s == "temu" || s == "amazon" }
func LimitsAdmissible(f, c agent.Limits) bool {
	return f.Valid() && c.Valid() && f.Currency == c.Currency && f.Steps <= c.Steps && f.ModelCalls <= c.ModelCalls && f.Tokens <= c.Tokens && f.CostMicros <= c.CostMicros && f.Runtime <= c.Runtime
}

type TemplateInput struct {
	Name                   string           `json:"name"`
	TargetPlatform         string           `json:"targetPlatform"`
	DefaultKnowledgeBaseID string           `json:"defaultKnowledgeBaseId,omitempty"`
	Image                  *SetTemplate     `json:"image,omitempty"`
	Content                *ContentTemplate `json:"content,omitempty"`
	Artwork                *ArtworkTemplate `json:"artwork,omitempty"`
}

func (p TemplateInput) Valid() bool {
	n := strings.TrimSpace(p.Name)
	if len(n) > 512 || !utf8.ValidString(n) || utf8.RuneCountInString(n) == 0 || utf8.RuneCountInString(n) > 120 || strings.IndexFunc(n, unicode.IsControl) >= 0 {
		return false
	}
	if p.Image != nil {
		return p.Artwork == nil && p.Content == nil && p.DefaultKnowledgeBaseID == "" && (p.TargetPlatform == "product" || Platform(p.TargetPlatform)) && p.Image.Validate() == nil
	}
	if p.Content != nil {
		return p.Artwork == nil && (p.TargetPlatform == "product" || Platform(p.TargetPlatform)) && (p.DefaultKnowledgeBaseID == "" || UUID(p.DefaultKnowledgeBaseID)) && p.Content.Valid()
	}
	if p.Artwork != nil {
		return p.TargetPlatform == "sds" && p.DefaultKnowledgeBaseID == "" && p.Artwork.Valid()
	}
	return Platform(p.TargetPlatform) && (p.DefaultKnowledgeBaseID == "" || UUID(p.DefaultKnowledgeBaseID))
}

func ParameterSchemaForAgent(id string) string {
	if id == OwnIntakeAgentID {
		return OwnIntakeActionVersion
	}
	if id == DiagnosisAgentID {
		return DiagnosisParameterSchema
	}
	if id == ResearchAgentID {
		return ResearchParameterSchema
	}
	if id == SelectionAgentID {
		return SelectionParameterSchema
	}
	if id == ArtworkAgentID {
		return ArtworkParameterSchema
	}
	if id == MaterialsAgentID {
		return MaterialsParameterSchema
	}
	if id == ContentAgentID {
		return ContentParameterSchema
	}
	if id == ImageAgentID {
		return ImageParameterSchema
	}
	return ParameterSchema
}

func (p TemplateInput) ValidForAgent(id string) bool {
	// Selection v1 uses its explicit per-run objective; no other Agent's
	// template schema or default may become its execution configuration.
	if id == SelectionAgentID || id == DiagnosisAgentID || id == ResearchAgentID || id == OwnIntakeAgentID {
		return false
	}
	if id == MaterialsAgentID {
		return p.Valid() && p.TargetPlatform == "shein" && p.DefaultKnowledgeBaseID == "" && p.Image == nil && p.Content == nil && p.Artwork == nil
	}
	return p.Valid() && (id == ImageAgentID) == (p.Image != nil) && (id == ContentAgentID) == (p.Content != nil) && (id == ArtworkAgentID) == (p.Artwork != nil)
}

type TemplateRef struct {
	TemplateID string `json:"templateId"`
	Revision   string `json:"revision"`
}
type OrganizationAgent struct {
	AgentID         string       `json:"agentId"`
	Activation      string       `json:"activation"`
	Revision        string       `json:"revision"`
	ActivationEpoch string       `json:"activationEpoch"`
	DefaultTemplate *TemplateRef `json:"defaultTemplate"`
	UpdatedAt       time.Time    `json:"updatedAt"`
}
type Template struct {
	TemplateID    string `json:"templateId"`
	AgentID       string `json:"agentId"`
	Lifecycle     string `json:"lifecycle"`
	Revision      string `json:"revision"`
	Version       string `json:"version"`
	SchemaVersion string `json:"schemaVersion"`
	TemplateInput
	CreatedAt time.Time `json:"createdAt"`
}
type Command struct {
	Scope                               agent.Scope
	Key, AgentID, Operation, TemplateID string
	Expected                            uint64
	Absent                              bool
	Input                               TemplateInput
	Default                             *TemplateRef
	Preset                              string `json:",omitempty"`
}
type Receipt struct {
	CommandID      string    `json:"commandId"`
	Operation      string    `json:"operation"`
	AgentID        string    `json:"agentId"`
	TemplateID     string    `json:"templateId,omitempty"`
	BeforeRevision string    `json:"beforeRevision,omitempty"`
	Revision       string    `json:"revision"`
	Version        string    `json:"version,omitempty"`
	Noop           bool      `json:"noop"`
	CommittedAt    time.Time `json:"committedAt"`
}

// ActivationPrecondition binds a new start to the enabled configuration
// observed when the proposal or quote was issued.
type ActivationPrecondition struct {
	Epoch, Revision string
}

type StartCommand struct {
	ExpectedActivation                     *ActivationPrecondition     `json:"-"`
	ImageAnalysis                          *ImageAnalysisConfiguration `json:",omitempty"`
	MemberID, ExpectedModeRevision         string
	Scope                                  agent.Scope
	AgentID, AgentVersion, KnowledgeBaseID string
	Template                               *TemplateRef
	Request                                agent.Request
	ExecutionModelProfile                  aicapability.ModelProfile
	DynamicTextCapacity                    aicapability.TextCapacityEvidence `json:"-"`
	TextAllocationVersion                  string                            `json:"-"`
	FrozenTextBudget                       aicapability.TextBudgetRequest    `json:"-"`
}
type Snapshot struct {
	ImageAnalysis                                                *ImageAnalysisConfiguration `json:",omitempty"`
	MemberID, ExpectedModeRevision                               string
	ID, Digest                                                   string
	Scope                                                        agent.Scope
	AgentID, AgentVersion, KnowledgeBaseID, Epoch, AgentRevision string
	Template                                                     *TemplateRef
	Request                                                      agent.Request
	ExecutionModelProfile                                        aicapability.ModelProfile
	DynamicTextCapacity                                          aicapability.TextCapacityEvidence `json:"-"`
	TextAllocationVersion                                        string                            `json:"-"`
	FrozenTextBudget                                             aicapability.TextBudgetRequest    `json:"-"`
}
type Capability struct {
	ID         string    `json:"id"`
	Support    string    `json:"support"`
	Readiness  string    `json:"readiness"`
	Reason     string    `json:"reason"`
	ObservedAt time.Time `json:"observedAt"`
}
type CatalogEntry struct {
	Definition                         commercetool.AgentDefinition
	Name, Description, ParameterSchema string
}
type CatalogReader interface {
	ReadCatalog(context.Context) ([]CatalogEntry, error)
}
type Repository interface {
	ReadAgent(context.Context, agent.Scope, string) (OrganizationAgent, error)
	ListAgents(context.Context, agent.Scope, []string, string, string, int) ([]OrganizationAgent, string, error)
	Templates(context.Context, agent.Scope, string, string, string, int) ([]Template, string, error)
	ReadTemplate(context.Context, agent.Scope, string, string, uint64) (Template, error)
	ReadTemplateReceipt(context.Context, Command) (*Receipt, error)
	Execute(context.Context, Command, ...func(context.Context) error) (Receipt, error)
	Prepare(context.Context, StartCommand) (Snapshot, error)
	LoadSnapshot(context.Context, agent.Scope, agent.ConfigurationSnapshotRef) (Snapshot, error)
}
