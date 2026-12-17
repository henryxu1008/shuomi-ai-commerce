package pod

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// ConfirmStoredFinished reconstructs a qualified handoff only from the original
// trusted execution attempt and the scoped finished operation. No SDS request.
func ConfirmStoredFinished(scope collection.Scope, o Operation, a submission.ExecutionAttempt) (QualifiedFinished, error) {
	if scope != o.Plan.Scope || o.Finished == nil || o.Intent == nil ||
		submission.ValidatePersistedExecutionAttempt(a) != nil || a.Status != submission.ExecutionSucceeded || a.Evidence == nil ||
		a.Evidence.Kind != submission.EvidenceProviderReadBack ||
		a.Evidence.Outcome != submission.ExecutionSucceeded ||
		a.Evidence.Reference != o.Finished.ID || a.Evidence.Fingerprint != o.Finished.EvidenceDigest ||
		a.FinishedAt == nil {
		return QualifiedFinished{}, ErrConflict
	}
	cmd, err := StepCommand(o, StepSync, a.ClaimOwnerID)
	if err != nil {
		return QualifiedFinished{}, ErrConflict
	}
	expected, err := submission.NewExecutionReservation(cmd, a.AttemptID, "validation-only", a.CreatedAt)
	if err != nil || submission.ValidateExecutionReplay(a, expected.Attempt) != nil {
		return QualifiedFinished{}, ErrConflict
	}
	if _, err = FinishedEnvelope(scope, o.Plan.OperationID, o.Plan, *o.Finished); err != nil {
		return QualifiedFinished{}, err
	}
	f := *o.Finished
	f.RenderURLs = append([]string(nil), f.RenderURLs...)
	raw, err := json.Marshal(o.Intent)
	if err != nil {
		return QualifiedFinished{}, ErrConflict
	}
	h := sha256.Sum256(raw)
	return QualifiedFinished{reference: f, intentDigest: hex.EncodeToString(h[:])}, nil
}
