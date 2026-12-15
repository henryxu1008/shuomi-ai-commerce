package aiworkbenchpersistence

import (
	"context"
	"encoding/hex"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

// Only the explicit Workbench schema preparer calls this. Existing manual-only
// installations do not need to install proposal storage to keep saving.
func InstallOwnDrafts(db *gorm.DB) error {
	raw, err := schemaFiles.ReadFile("own_draft.sql")
	if err != nil {
		return err
	}
	return db.Exec(string(raw)).Error
}

type OwnDraftCard struct {
	Scope                         aiworkbench.Scope
	Conversation, Message, Member string
}

type OwnDraftAction struct {
	Key, Kind                        string
	Expected                         int64
	CommandHash, ModelHash, SaveHash string
	// Data is the recoverable working copy. Receipt records only the exact
	// adoption choices and original Run reference, never the model output.
	Data, Receipt string
}

type OwnDraft struct {
	Analysis                *aiworkbench.OwnAnalysis `gorm:"-"`
	OwnDraftAction          `gorm:"embedded"`
	Revision, ModelRevision int64
	Request                 string
	MemberID                string
}

func (c OwnDraftCard) valid() bool {
	return validScope(c.Scope) && validKey(c.Message) && validKey(c.Conversation) && c.Member != "" && len(c.Member) <= 128
}

const draftTable = "ai_workbench.own_product_intake_draft_revisions"

func readDraft(db *gorm.DB, c OwnDraftCard, key string) (OwnDraft, error) {
	var row OwnDraft
	q := db.Table(draftTable).Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND message_id=?", c.Scope.OrganizationID, c.Scope.ActorID, c.Conversation, c.Message)
	if key != "" {
		q = q.Where("key=?", key)
	}
	if err := q.Order("revision DESC").Limit(1).Find(&row).Error; err != nil {
		return OwnDraft{}, unavailable(err)
	}
	if row.Revision != 0 && row.MemberID != c.Member {
		return OwnDraft{}, aiworkbench.ErrNotFound
	}
	if row.Request != "" {
		claim := row
		if row.Kind != "claim" {
			var err error
			claim, err = readDraftClaim(db, c, row.Request)
			if err != nil {
				return OwnDraft{}, err
			}
		}
		if claim.Key != row.Request || claim.Request != claim.Key || claim.ModelHash != row.ModelHash || claim.ModelRevision != row.ModelRevision {
			return OwnDraft{}, aiworkbench.ErrUnavailable
		}
		if claim.Receipt != "" {
			a, err := aiworkbench.ParseOwnAnalysis(claim.Receipt, row.ModelHash)
			if err != nil {
				return OwnDraft{}, err
			}
			row.Analysis = a
		}
	}
	return row, nil
}

func readDraftClaim(db *gorm.DB, c OwnDraftCard, key string) (OwnDraft, error) {
	var claim OwnDraft
	if err := db.Table(draftTable).Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND message_id=? AND member_id=? AND kind='claim' AND key=?", c.Scope.OrganizationID, c.Scope.ActorID, c.Conversation, c.Message, c.Member, key).Take(&claim).Error; err != nil {
		return OwnDraft{}, unavailable(err)
	}
	return claim, nil
}

func (s *Store) HasOwnDraft(ctx context.Context, c OwnDraftCard) (bool, error) {
	if !c.valid() {
		return false, aiworkbench.ErrInvalid
	}
	db := s.db.WithContext(ctx)
	var installed bool
	if err := db.Raw("SELECT to_regclass(?) IS NOT NULL", draftTable).Scan(&installed).Error; err != nil {
		return false, unavailable(err)
	}
	if !installed {
		return false, nil
	}
	d, err := readDraft(db, c, "")
	return d.Revision > 0, err
}

func (s *Store) OwnDraft(ctx context.Context, c OwnDraftCard) (OwnDraft, error) {
	if !c.valid() {
		return OwnDraft{}, aiworkbench.ErrInvalid
	}
	db := s.db.WithContext(ctx)
	if err := verifyOwnIntakeMessage(db, c.Scope, c.Conversation, c.Message); err != nil {
		return OwnDraft{}, err
	}
	return readDraft(db, c, "")
}

func (s *Store) OwnDraftByKey(ctx context.Context, c OwnDraftCard, key string) (OwnDraft, error) {
	if !c.valid() || !validKey(key) {
		return OwnDraft{}, aiworkbench.ErrInvalid
	}
	return readDraft(s.db.WithContext(ctx), c, key)
}

// DispatchableOwnDraft orders the send decision with edits, archival and
// FreezeOwnIntakeRevision. Do not hold the conversation lock over network I/O.
func (s *Store) DispatchableOwnDraft(ctx context.Context, c OwnDraftCard) (OwnDraft, error) {
	if !c.valid() {
		return OwnDraft{}, aiworkbench.ErrInvalid
	}
	var latest OwnDraft
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := s.lockOwnIntakeConversation(tx, c.Scope, c.Conversation); err != nil {
			return err
		}
		if err := verifyOwnIntakeMessage(tx, c.Scope, c.Conversation, c.Message); err != nil {
			return err
		}
		frozen, err := readOwnIntakeRecord(tx, c.Scope, c.Conversation, c.Message, c.Member)
		if err != nil {
			return err
		}
		if frozen != nil {
			return aiworkbench.ErrIdempotencyConflict
		}
		latest, err = readDraft(tx, c, "")
		return err
	})
	return latest, err
}

func validDraftHash(h string) bool {
	if len(h) != 64 {
		return false
	}
	raw, err := hex.DecodeString(h)
	return err == nil && hex.EncodeToString(raw) == h
}

// Only the transaction winning the claim may start a Run. A missing Run is
// not evidence of a failed dispatch, even if a reader arrives immediately.
func (s *Store) AppendOwnDraft(ctx context.Context, c OwnDraftCard, in OwnDraftAction) (OwnDraft, bool, error) {
	if !c.valid() || !validKey(in.Key) || in.Expected < 0 || !validDraftHash(in.CommandHash) || !validDraftHash(in.ModelHash) || in.SaveHash != "" && !validDraftHash(in.SaveHash) ||
		len(in.Data) < 2 || len(in.Data) > MaxOwnIntakeBytes || in.Data[0] != '{' || !json.Valid([]byte(in.Data)) || len(in.Receipt) > 16384 ||
		in.Kind != "claim" && (in.Kind == "adopt") != (in.Receipt != "") {
		return OwnDraft{}, false, aiworkbench.ErrInvalid
	}
	var out OwnDraft
	var inserted bool
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := s.lockOwnIntakeConversation(tx, c.Scope, c.Conversation); err != nil {
			return err
		}
		if err := verifyOwnIntakeMessage(tx, c.Scope, c.Conversation, c.Message); err != nil {
			return err
		}
		existing, err := readDraft(tx, c, in.Key)
		if err != nil {
			return err
		}
		if existing.Revision != 0 {
			if in.Kind != "claim" && existing.Analysis != nil && existing.Analysis.Material == in.ModelHash {
				in.ModelHash = existing.ModelHash
			}
			if existing.OwnDraftAction != in {
				return aiworkbench.ErrIdempotencyConflict
			}
			out = existing
			return nil
		}
		frozen, err := readOwnIntakeRecord(tx, c.Scope, c.Conversation, c.Message, c.Member)
		if err != nil {
			return err
		}
		if frozen != nil {
			return aiworkbench.ErrIdempotencyConflict
		}
		prev, err := readDraft(tx, c, "")
		if err != nil {
			return err
		}
		if prev.Revision != in.Expected {
			return aiworkbench.ErrIdempotencyConflict
		}
		out = OwnDraft{OwnDraftAction: in, Revision: prev.Revision + 1, MemberID: c.Member, ModelRevision: prev.ModelRevision, Request: prev.Request}
		out.Analysis = prev.Analysis
		if in.Kind != "claim" && prev.Analysis != nil && prev.Analysis.Material == in.ModelHash {
			out.ModelHash = prev.ModelHash
		} else if in.Kind != "claim" && prev.ModelHash != in.ModelHash {
			out.Analysis = nil
			out.ModelRevision = out.Revision
			// A -> B -> A must resume the original attempt, including UNKNOWN.
			v2 := aiworkbench.OwnAnalysisHash(in.ModelHash)
			var prior OwnDraft
			if err := tx.Table(draftTable).Where("organization_id=? AND owner_user_id=? AND conversation_id=? AND message_id=? AND member_id=? AND kind='claim' AND model_hash IN ?", c.Scope.OrganizationID, c.Scope.ActorID, c.Conversation, c.Message, c.Member, []string{in.ModelHash, v2, aiworkbench.OwnManualRetryHash(v2)}).Order("revision DESC").Limit(1).Find(&prior).Error; err != nil {
				return unavailable(err)
			}
			out.Request = prior.Request
			if prior.Revision > 0 {
				out.ModelRevision = prior.ModelRevision
				out.ModelHash = prior.ModelHash
				if prior.Receipt != "" {
					out.Analysis, err = aiworkbench.ParseOwnAnalysis(prior.Receipt, prior.ModelHash)
					if err != nil {
						return err
					}
				}
			}
		}
		switch in.Kind {
		case "claim":
			if in.Receipt != "" {
				proof, err := aiworkbench.ParseOwnAnalysis(in.Receipt, in.ModelHash)
				if err != nil || prev.Request != proof.Previous || in.Data != prev.Data || in.SaveHash != "" {
					return aiworkbench.ErrIdempotencyConflict
				}
				if proof.ManualRetry {
					if prev.Analysis == nil || prev.Analysis.ManualRetry || prev.Analysis.Material != proof.Material || prev.ModelHash != aiworkbench.OwnAnalysisHash(proof.Material) {
						return aiworkbench.ErrIdempotencyConflict
					}
				} else if prev.Analysis != nil || prev.ModelHash != proof.Material {
					return aiworkbench.ErrIdempotencyConflict
				}
				out.Analysis = proof
			} else if prev.ModelHash != in.ModelHash || out.Request != "" || in.Data != prev.Data {
				return aiworkbench.ErrIdempotencyConflict
			}
			out.Request = in.Key
		case "adopt":
			if out.Request == "" {
				return aiworkbench.ErrIdempotencyConflict
			}
		case "edit", "reference":
		default:
			return aiworkbench.ErrInvalid
		}
		res := tx.Exec(`INSERT INTO ai_workbench.own_product_intake_draft_revisions
 (organization_id,owner_user_id,conversation_id,message_id,member_id,revision,expected,key,kind,command_hash,model_hash,model_revision,request,save_hash,data,receipt)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, c.Scope.OrganizationID, c.Scope.ActorID, c.Conversation, c.Message, c.Member, out.Revision, in.Expected, in.Key, in.Kind, in.CommandHash, out.ModelHash, out.ModelRevision, out.Request, in.SaveHash, in.Data, in.Receipt)
		if res.Error != nil {
			return unavailable(res.Error)
		}
		if res.RowsAffected != 1 {
			return aiworkbench.ErrIdempotencyConflict
		}
		inserted = true
		return nil
	})
	return out, inserted && err == nil, err
}

// Called under the same conversation lock as a draft append. Optional schema
// absence can only occur on installations that have never enabled drafts.
func checkDraftFreeze(tx *gorm.DB, c OwnDraftCard, expected int64, hash string) error {
	var installed bool
	if err := tx.Raw("SELECT to_regclass(?) IS NOT NULL", draftTable).Scan(&installed).Error; err != nil {
		return unavailable(err)
	}
	if !installed {
		if expected != 0 {
			return aiworkbench.ErrIdempotencyConflict
		}
		return nil
	}
	latest, err := readDraft(tx, c, "")
	if err != nil {
		return err
	}
	if latest.Revision != expected || expected > 0 && latest.SaveHash != hash {
		return aiworkbench.ErrIdempotencyConflict
	}
	return nil
}
