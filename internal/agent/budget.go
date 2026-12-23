package agent

import (
	"math"
	"time"
)

type Limits struct {
	Steps, ModelCalls  int
	Tokens, CostMicros int64
	Currency           string
	Runtime            time.Duration
}

func (l Limits) Valid() bool {
	return l.Steps > 0 && l.ModelCalls > 0 && l.Tokens > 0 && l.CostMicros > 0 &&
		l.Runtime > 0 && len(l.Currency) == 3 && l.Currency[0] >= 'A' && l.Currency[0] <= 'Z' &&
		l.Currency[1] >= 'A' && l.Currency[1] <= 'Z' && l.Currency[2] >= 'A' && l.Currency[2] <= 'Z'
}

// ValidExecutionLimits separates execution safety bounds from old task budgets.
func (request Request) ValidExecutionLimits() bool {
	l := request.Limits
	if request.RuntimeVersion != RuntimeADKNativeTitleV1 && request.RuntimeVersion != RuntimeADKNativeContentV1 {
		return l.Valid()
	}
	return l.Steps > 0 && l.Runtime > 0 && l.ModelCalls == 0 && l.Tokens == 0 && l.CostMicros == 0 && l.Currency == ""
}

type Usage struct {
	Steps, ModelCalls  int
	Tokens, CostMicros int64
}

func (u *Usage) Step(l Limits) StopReason {
	if u.Steps >= l.Steps {
		return StopSteps
	}
	u.Steps++
	return ""
}

// Reserve uses subtraction to avoid overflow and changes nothing on refusal.
func (u *Usage) Reserve(l Limits, q Quote) StopReason {
	if u.Steps >= l.Steps {
		return StopSteps
	}
	if u.ModelCalls >= l.ModelCalls {
		return StopModelCalls
	}
	if !q.Known || q.Tokens <= 0 || q.CostMicros < 0 ||
		q.UsageOnly && (q.CostMicros != 0 || q.Currency != "" || q.EstimatedSettlement) || !q.UsageOnly && q.Currency != l.Currency {
		return StopUsageUnknown
	}
	if q.Tokens > l.Tokens-u.Tokens {
		return StopTokens
	}
	if !q.UsageOnly && q.CostMicros > l.CostMicros-u.CostMicros {
		return StopCost
	}
	u.Steps++
	u.ModelCalls++
	u.Tokens += q.Tokens
	u.CostMicros += q.CostMicros
	return ""
}

func (u *Usage) Settle(q Quote, observed ObservedUsage) StopReason {
	if !observed.Known || observed.UsageOnly != q.UsageOnly || observed.Currency != q.Currency ||
		q.UsageOnly && (q.CostMicros != 0 || observed.CostMicros != 0 || q.Currency != "" || q.EstimatedSettlement) ||
		observed.Tokens < 0 || observed.CostMicros < 0 {
		return StopUsageUnknown
	}
	if q.EstimatedSettlement {
		// The reservation is an admission estimate. Keep the observed amount
		// for subsequent Run checks, leaving point settlement to Resource.
		return u.replaceRoundEstimate(q, observed)
	}
	if observed.Tokens > q.Tokens || observed.CostMicros > q.CostMicros {
		return StopUsageUnknown
	}
	u.Tokens -= q.Tokens - observed.Tokens
	u.CostMicros -= q.CostMicros - observed.CostMicros
	return ""
}

// RecordTaskOverrun records the actual supplier usage on a terminal run.
// It is not a wallet operation or permission to execute an over-budget action.
func (u *Usage) RecordTaskOverrun(q Quote, o ObservedUsage) StopReason {
	if !q.Known || !o.Known || o.UsageOnly != q.UsageOnly || o.Currency != q.Currency || o.Tokens < 0 || o.CostMicros < 0 || q.EstimatedSettlement || q.UsageOnly && (q.CostMicros != 0 || o.CostMicros != 0 || q.Currency != "") {
		return StopUsageUnknown
	}
	if reason := u.replaceRoundEstimate(q, o); reason != "" {
		return reason
	}
	return StopTaskUsageExceeded
}

func (u *Usage) replaceRoundEstimate(q Quote, observed ObservedUsage) StopReason {
	if q.Tokens <= 0 || q.CostMicros < 0 || u.Tokens < q.Tokens || u.CostMicros < q.CostMicros {
		return StopUsageUnknown
	}
	tokensBefore := u.Tokens - q.Tokens
	costBefore := u.CostMicros - q.CostMicros
	if observed.Tokens > math.MaxInt64-tokensBefore || observed.CostMicros > math.MaxInt64-costBefore {
		return StopUsageUnknown
	}
	u.Tokens = tokensBefore + observed.Tokens
	u.CostMicros = costBefore + observed.CostMicros
	return ""
}
