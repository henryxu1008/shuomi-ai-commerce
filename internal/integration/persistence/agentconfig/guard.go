package agentconfigpersistence

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	runstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	"gorm.io/gorm"
)

type Guard struct {
	db         *gorm.DB
	config     *Store
	runs       *runstore.Store
	ceilings   func(string, string) (agent.Limits, error)
	identity   func(context.Context) (agent.ExecutionIdentity, error)
	skillCheck func(context.Context, *gorm.DB, agent.ExecutionIdentity, agent.SkillVersionRef) error
}

func NewGuard(db *gorm.DB, s *Store, r *runstore.Store, c func(string, string) (agent.Limits, error), identity func(context.Context) (agent.ExecutionIdentity, error)) (*Guard, error) {
	if db == nil || s == nil || s.db != db || r == nil || !r.UsesPool(db) || c == nil || identity == nil {
		return nil, agentconfig.ErrUnavailable
	}
	return &Guard{db: db, config: s, runs: r, ceilings: c, identity: identity}, nil
}

// WithSkillGuard joins new Skill admission to this existing RunDB transaction.
// It neither loads method text into the run nor creates another Claim owner.
func (g *Guard) WithSkillGuard(check func(context.Context, *gorm.DB, agent.ExecutionIdentity, agent.SkillVersionRef) error) (*Guard, error) {
	if g == nil || check == nil {
		return nil, agentconfig.ErrUnavailable
	}
	copy := *g
	copy.skillCheck = check
	return &copy, nil
}
func (g *Guard) Claim(ctx context.Context, initial agent.Record, expected uint64) (agent.Record, bool, error) {
	snap, e := g.config.LoadSnapshot(ctx, initial.State.Scope, initial.State.Request.ConfigurationSnapshotRef)
	if e != nil {
		return agent.Record{}, false, e
	}
	command := initial.State.Request
	if !command.ValidScript() {
		return agent.Record{}, false, agentconfig.ErrInvalid
	}
	command.ContextSnapshotRef = agent.ContextSnapshotRef{}
	command.ConfigurationSnapshotRef = agent.ConfigurationSnapshotRef{}
	if command != snap.Request || (snap.KnowledgeBaseID == "") != initial.State.Request.ContextSnapshotRef.Absent() {
		return agent.Record{}, false, agentconfig.ErrConflict
	}
	identity, e := g.identity(ctx)
	if e != nil || identity.OrganizationID != snap.Scope.OrganizationID || identity.ActorID != snap.Scope.ActorID || identity.MemberID != snap.MemberID {
		return agent.Record{}, false, agentconfig.ErrForbidden
	}
	mode, e := g.config.LoadModeSnapshot(ctx, identity, command.ModeSnapshotRef)
	if e != nil || mode.Subject.Subject.Kind != agentconfig.RegisteredAgentSubject || mode.Subject.Subject.ID != snap.AgentID || mode.Subject.Definition.Version != snap.AgentVersion || mode.Binding.RequestKey != command.Key || mode.Binding.ContextKind != command.Binding.ContextKind || mode.Binding.ContextID != command.Binding.ContextID {
		return agent.Record{}, false, agentconfig.ErrConflict
	}
	switch command.RuntimeVersion {
	case "", agent.RuntimeADKV2:
	case agent.RuntimeADKFixedReadV1, agent.RuntimeADKFixedReadV2:
		if mode.Mode != agent.ModeDefault || expected != 0 {
			return agent.Record{}, false, agentconfig.ErrConflict
		}
	case agent.RuntimeADKNativeTitleV1, agent.RuntimeADKNativeContentV1:
		if mode.Mode != agent.ModeDefault {
			return agent.Record{}, false, agentconfig.ErrConflict
		}
	case agent.RuntimeADKV1:
		if snap.AgentID != agentconfig.ContentAgentID || mode.Mode != agent.ModeDefault ||
			!agentconfig.ProjectContentADKEligible(command) {
			return agent.Record{}, false, agentconfig.ErrConflict
		}
	default:
		return agent.Record{}, false, agentconfig.ErrConflict
	}
	if command.ScriptSelected() && mode.Mode != agent.ModeDefault && mode.Mode != agent.ModeReadOnly {
		return agent.Record{}, false, agent.ErrManualReviewRequired
	}
	var result agent.Record
	acquired := false
	e = g.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var a agentRow
		var ae error
		if snap.ImageAnalysis != nil {
			a, ae = lockVisualConfigurationAgent(tx, snap.Scope.OrganizationID, productImageProfile)
		} else {
			a, ae = findAgent(tx, snap.Scope.OrganizationID, snap.AgentID, true)
		}
		// Return an existing exact receipt before activation/template/ceiling checks.
		// This lookup shares the lock and transaction used for new acquisition.
		existing, found, re := g.runs.LookupInTransaction(ctx, tx, initial.State.Scope, initial.State.Request.Binding, initial.State.Request.Key)
		if re != nil {
			return re
		}
		if found && expected == 0 {
			if existing.State.Request != initial.State.Request || existing.State.Fingerprint != initial.State.Fingerprint {
				return agent.ErrConflict
			}
			result = existing
			return nil
		}
		if snap.AgentID == agentconfig.MaterialsAgentID && !validMaterialsTextConfiguration(snap.AgentID, snap.AgentVersion, snap.KnowledgeBaseID, snap.ExecutionModelProfile) {
			return agentconfig.ErrConflict
		}
		if snap.AgentID == agentconfig.TitleAgentID && (snap.AgentVersion != agentconfig.TitleAgentVersion || !agentconfig.CurrentTitleRequest(snap.Request.PolicyVersion, snap.Request.PromptVersion)) {
			return agentconfig.ErrConflict
		}
		if errors.Is(ae, agentconfig.ErrNotFound) || ae == nil && a.Activation != "ENABLED" {
			return agentconfig.ErrNotEnabled
		}
		if ae != nil {
			return ae
		}
		if e := checkModeInTransaction(tx, mode); e != nil {
			return e
		}
		if expected == 0 {
			if decimal(a.ActivationEpoch) != snap.Epoch {
				return agentconfig.ErrChanged
			}
			if snap.Template != nil {
				t, e := findTemplate(tx, snap.Scope.OrganizationID, snap.AgentID, snap.Template.TemplateID, true)
				if e != nil {
					return e
				}
				if t.Lifecycle != "ACTIVE" {
					return agentconfig.ErrArchived
				}
			}
		}
		ceiling, e := g.ceilings(snap.AgentID, snap.AgentVersion)
		if e != nil {
			return e
		}
		limits := snap.Request.Limits
		admissible := false
		if command.RuntimeVersion.UsesNativeContentADK() {
			admissible = limits.Steps <= ceiling.Steps && limits.Runtime <= ceiling.Runtime
		} else {
			admissible = agentconfig.LimitsAdmissible(limits, ceiling)
		}
		if !admissible {
			return agentconfig.ErrChanged
		}
		if !command.SkillVersionRef.Absent() {
			if g.skillCheck == nil {
				return agentconfig.ErrUnavailable
			}
			if e := g.skillCheck(ctx, tx, identity, command.SkillVersionRef); e != nil {
				return e
			}
		}
		result, acquired, e = g.runs.ClaimInTransaction(ctx, tx, initial, expected)
		return e
	})
	if e != nil {
		return agent.Record{}, false, e
	}
	return result, acquired, nil
}
func (g *Guard) Commit(ctx context.Context, r agent.Record, expected uint64) (agent.Record, error) {
	return g.runs.Commit(ctx, r, expected)
}

var _ agent.Store = (*Guard)(nil)
