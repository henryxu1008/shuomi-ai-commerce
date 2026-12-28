package currentapplication

import (
	"context"
	"errors"
	"time"

	"github.com/sirupsen/logrus"
)

// LogStartupStage records only fixed stage names and reason codes. Driver
// errors can contain role names, SQL and connection details.
func LogStartupStage(ctx context.Context, logger *logrus.Logger, stage string, started time.Time, err error) {
	now := time.Now()
	fields := logrus.Fields{"stage": stage, "elapsed_ms": now.Sub(started).Milliseconds()}
	if deadline, ok := ctx.Deadline(); ok {
		fields["remaining_ms"] = max(0, deadline.Sub(now).Milliseconds())
	}
	if err == nil {
		logger.WithFields(fields).Info("application startup checkpoint")
		return
	}
	fields["reason"] = startupReason(ctx, stage, err)
	// A dependency may report only its domain error. Keep the observed
	// context state separate from the cause of that error.
	if state := ctx.Err(); state != nil {
		fields["context_state"] = state.Error()
	}
	logger.WithFields(fields).Warn("application startup failed")
}

func startupReason(ctx context.Context, stage string, err error) string {
	var dbErr interface{ SQLState() string }
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		if deadline, ok := ctx.Deadline(); stage == "referrals" && ok && ctx.Err() == nil && time.Until(deadline) < 3*time.Second {
			return "insufficient_time"
		}
		return "deadline"
	case errors.As(err, &dbErr):
		switch dbErr.SQLState() {
		case "42501":
			return "permission_denied"
		case "42P01", "42703":
			return "schema_mismatch"
		case "55P03":
			return "lock_unavailable"
		}
		return "database_error"
	}
	return "unavailable"
}
