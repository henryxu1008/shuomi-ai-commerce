package agentpersistence

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"gorm.io/gorm"
)

//go:embed project_stops.sql
var projectStopsSchema string

func InstallProjectStops(tx *gorm.DB) error {
	return tx.Exec(projectStopsSchema).Error
}

type projectStopRow struct {
	Org, Actor, ContextKind, ContextID, RequestKey, RequestDigest string
	StoppedAt                                                     time.Time
}

func (projectStopRow) TableName() string { return "product_agent_project_stops" }

type ProjectStop struct {
	StoppedAt time.Time
	Run       *agent.State
}

func projectStopsInstalled(db *gorm.DB) (bool, error) {
	var installed bool
	err := db.Raw("SELECT to_regclass('product_agent_project_stops') IS NOT NULL").Scan(&installed).Error
	return installed, err
}

func (s *Store) ProjectStopsAvailable(ctx context.Context) bool {
	if s == nil || s.db == nil || ctx == nil {
		return false
	}
	installed, err := projectStopsInstalled(s.db.WithContext(ctx))
	return err == nil && installed
}

func (s *Store) ProjectExecutionStopped(ctx context.Context, scope agent.Scope, request agent.Request) (bool, error) {
	if s == nil || s.db == nil || ctx == nil {
		return false, agent.ErrUnavailable
	}
	_, found, err := projectStop(s.db.WithContext(ctx), scope, request)
	return found, err
}

func lockExecutionIdentity(tx *gorm.DB, scope agent.Scope, request agent.Request) error {
	identity, _ := json.Marshal([]string{"agent-run", scope.OrganizationID, scope.ActorID,
		request.Binding.ContextKind, request.Binding.ContextID, request.Key})
	return tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", string(identity)).Error
}

func executionIdentity(db *gorm.DB, scope agent.Scope, request agent.Request) *gorm.DB {
	return db.Where("org = ? AND actor = ? AND context_kind = ? AND context_id = ? AND request_key = ?",
		scope.OrganizationID, scope.ActorID, request.Binding.ContextKind, request.Binding.ContextID, request.Key)
}

func projectStop(tx *gorm.DB, scope agent.Scope, request agent.Request) (projectStopRow, bool, error) {
	var row projectStopRow
	err := executionIdentity(tx, scope, request).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, false, nil
	}
	return row, err == nil, err
}

// StopProjectExecution is used only with an authorized, confirmed project task.
// It prevents acquiring execution again and leaves an acquired run's state intact.
func (s *Store) StopProjectExecution(ctx context.Context, scope agent.Scope, request agent.Request) (ProjectStop, error) {
	return s.projectExecutionStop(ctx, scope, request, true)
}

func (s *Store) ReadProjectExecutionStop(ctx context.Context, scope agent.Scope, request agent.Request) (ProjectStop, error) {
	return s.projectExecutionStop(ctx, scope, request, false)
}

func (s *Store) projectExecutionStop(ctx context.Context, scope agent.Scope, request agent.Request, insert bool) (ProjectStop, error) {
	if s == nil || s.db == nil || ctx == nil {
		return ProjectStop{}, agent.ErrUnavailable
	}
	if !agent.ValidID(scope.OrganizationID) || !agent.ValidID(scope.ActorID) ||
		!request.Binding.Valid() || !agent.ValidID(request.Key) {
		return ProjectStop{}, agent.ErrInvalid
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return ProjectStop{}, agent.ErrInvalid
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	var result ProjectStop
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockExecutionIdentity(tx, scope, request); err != nil {
			return err
		}
		stop, found, err := projectStop(tx, scope, request)
		if err != nil {
			return err
		}
		if found && stop.RequestDigest != digest {
			return agent.ErrConflict
		}
		run, exists, err := s.LookupInTransaction(ctx, tx, scope, request.Binding, request.Key)
		if err != nil {
			return err
		}
		if exists {
			if run.State.Request != request {
				return agent.ErrConflict
			}
			result.Run = &run.State
		}
		if !found {
			if !insert {
				return agent.ErrUnavailable
			}
			stop = projectStopRow{Org: scope.OrganizationID, Actor: scope.ActorID,
				ContextKind: request.Binding.ContextKind, ContextID: request.Binding.ContextID,
				RequestKey: request.Key, RequestDigest: digest, StoppedAt: time.Now().UTC().Truncate(time.Microsecond)}
			if err := tx.Create(&stop).Error; err != nil {
				return err
			}
		}
		result.StoppedAt = stop.StoppedAt.UTC()
		return nil
	})
	if err != nil {
		return ProjectStop{}, err
	}
	return result, nil
}
