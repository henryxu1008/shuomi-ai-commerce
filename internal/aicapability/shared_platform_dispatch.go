package aicapability

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	ErrSharedPlatformSendStopped = errors.New("shared platform model send is stopped")
	// ErrSharedPlatformSendPending means an original claim or settlement is
	// unresolved. Existing workers may wait within their original deadline.
	ErrSharedPlatformSendPending = fmt.Errorf("shared platform payer has an unresolved invocation: %w", ErrSharedPlatformSendStopped)
)

// ErrPlatformVerificationPayerBusy means the original probe attempt did not
// acquire a claim because the account has an in-flight or unsettled call.
var ErrPlatformVerificationPayerBusy = errors.New("shared payer is busy before platform verification claim")

// SharedPlatformSendPolicy is supplied by the current trusted route owner.
// Account identifies the same payer across connection aliases and replicas.
type SharedPlatformSendPolicy struct {
	Account                string
	Window                 time.Duration
	ActualLimitMicropoints int64
	MaxInFlight            int
}

func (p SharedPlatformSendPolicy) Valid() bool {
	return validTextFact(p.Account, 128) && p.Window > 0 && p.ActualLimitMicropoints > 0 && p.MaxInFlight > 0
}

// SharedPlatformDispatchClaimer grants at most one network attempt for the
// exact fact after committing the original claim under the payer's lock.
type SharedPlatformDispatchClaimer interface {
	ClaimSharedPlatformDispatch(context.Context, InvocationRecord, SharedPlatformSendPolicy, func(context.Context) (SharedPlatformSendPolicy, error)) (bool, error)
}
