package aiworkbench

import (
	"context"
	"errors"
)

var (
	ErrProjectStepApprovalRequired = errors.New("project step approval required")
	ErrProjectStepSealed           = errors.New("project step proposal sealed")
)

type ProjectStep struct {
	ProjectID string
	RoundID   string
	StepID    string
	MemberID  string
	Version   uint64
}

type ProjectStepConfirmation struct {
	Step           ProjectStep
	ConversationID string
	ProposalID     string
	ProposalDigest string
	Key            string
}

type ProjectStepSeal struct {
	Sealed bool
	Task   *BusinessTask
}

type projectStepConfirmationKey struct{}

// WithProjectStepConfirmation is for the server after it has accepted the exact
// confirmation in the project owner. Request fields cannot supply this value.
func WithProjectStepConfirmation(ctx context.Context, approval ProjectStepConfirmation) context.Context {
	return context.WithValue(ctx, projectStepConfirmationKey{}, approval)
}

func ProjectStepConfirmationFrom(ctx context.Context) (ProjectStepConfirmation, bool) {
	approval, ok := ctx.Value(projectStepConfirmationKey{}).(ProjectStepConfirmation)
	return approval, ok
}
