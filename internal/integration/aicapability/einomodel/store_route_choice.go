package einomodel

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// StoreRouteChoiceAdmission is supplied by the authorized Workbench and
// route owners. It grants no access on its own. BeforeSend rechecks the frozen
// original command after the Invocation claim commits. Authorize checks live
// permissions, the enterprise balance, the member limit and that there is no
// additional spending limit outside this slice's settlement contract.
type StoreRouteChoiceAdmission struct {
	Resolve      func(context.Context) (QualifiedRoute, aicapability.SharedPlatformSendPolicy, error)
	Authorize    func(context.Context) error
	BeforeSend   func(context.Context) error
	OutputDigest func(aicapability.DecisionChoiceAnswer) (string, error)
}

func PrepareStoreRouteChoice(identity aicapability.DecisionChoiceIdentity, baseURL string) (string, error) {
	prepared, err := qualifyStoreRouteChoice(identity, baseURL)
	return prepared.inputHash, err
}

type preparedStoreRouteChoice struct {
	inputHash string
	wireSize  int
	run       func(context.Context, string, http.RoundTripper) (storeRouteChoiceOutcome, error)
}

func qualifyStoreRouteChoice(identity aicapability.DecisionChoiceIdentity, baseURL string) (preparedStoreRouteChoice, error) {
	p := identity.Profile
	var prepared preparedStoreRouteChoice
	if identity.Operation != aicapability.OperationAIWorkbenchStoreRoute ||
		p.BillingMode != aicapability.ModelPlatformPoints ||
		p.PromptVersion != aicapability.StoreRouteDecisionPromptVersion ||
		p.OutputSchemaVersion != aicapability.StoreRouteDecisionSchemaVersion ||
		!p.OfficialTariff.MatchesStoreRouteChoice(p.ProviderID, p.ModelID) ||
		p.UsageMappingVersion != p.OfficialTariff.UsageVersion ||
		p.Currency != p.OfficialTariff.Currency || p.CostPricingVersion != p.OfficialTariff.PriceVersion ||
		p.RoutingPolicyVersion == "" || p.CredentialVersion == "" || p.ConnectionID == "" ||
		p.MaximumPromptTokens <= 0 || p.MaximumPromptTokens > 1<<20 || p.MaximumCompletionTokens != 0 || p.MaximumInputBytes <= 0 ||
		p.MaximumInputBytes > 1<<20 || p.DeadlineBound <= 0 || p.DeadlineBound > 2*time.Minute ||
		p.MaximumOutputBytes <= 0 || p.MaximumOutputBytes > 1<<20 || p.EndpointIdentityDigest != EndpointIdentityDigest(baseURL) ||
		p.InputMicrosPerMillion != 0 || p.OutputMicrosPerMillion != 0 {
		return prepared, aicapability.ErrDecisionChoice
	}
	switch {
	case p.ProviderID == "openai" && baseURL == credential.OfficialOpenAIBaseURL:
		request, err := prepareOpenAIDecisionChoice(identity)
		if err != nil {
			return prepared, err
		}
		prepared = preparedStoreRouteChoice{request.inputHash, len(request.wire), request.run}
	case p.ProviderID == "bailian" && baseURL != "" && credential.BailianResponsesBaseURL(baseURL) == baseURL:
		request, err := prepareBailianSystemOneChoice(identity, baseURL)
		if err != nil {
			return prepared, err
		}
		prepared = preparedStoreRouteChoice{request.inputHash, len(request.wire), request.run}
	default:
		return prepared, aicapability.ErrDecisionChoice
	}
	// Bound the complete serialized request conservatively against the
	// qualified input capacity as well as its transport size. The framing
	// allowance follows the existing bounded OpenAI text path.
	const framingAllowance = 128
	if prepared.wireSize > p.MaximumInputBytes || int64(prepared.wireSize)+framingAllowance > p.MaximumPromptTokens {
		return preparedStoreRouteChoice{}, aicapability.ErrTextInputLimit
	}
	return prepared, nil
}

// GenerateStoreRouteChoice owns one B1 provider round for a newly created
// StoreRoute command. Callers must use original command/receipt reads on
// replay. This seam has no default route or transport installed.
func (e *Executor) GenerateStoreRouteChoice(ctx context.Context, identity aicapability.DecisionChoiceIdentity, frozenInputHash string,
	admission StoreRouteChoiceAdmission,
) (aicapability.DecisionChoiceAnswer, error) {
	empty := aicapability.DecisionChoiceAnswer{}
	if e == nil || e.Admission == nil || e.BaseTransport == nil || admission.Resolve == nil || admission.Authorize == nil ||
		admission.BeforeSend == nil || admission.OutputDigest == nil || !dispatchContextActive(ctx) {
		return empty, ErrNotDispatched
	}
	claimer, ok := e.Ledger.(aicapability.SharedPlatformDispatchClaimer)
	if !ok {
		return empty, ErrNotDispatched
	}
	ctx, cancel := context.WithTimeout(ctx, identity.Profile.DeadlineBound)
	defer cancel()
	route, policy, err := admission.Resolve(ctx)
	if err != nil || !policy.Valid() || !validStoreRouteChoiceRoute(route, identity.Profile) {
		return empty, errors.Join(ErrNotDispatched, err)
	}
	prepared, err := qualifyStoreRouteChoice(identity, route.Endpoint)
	if err != nil || prepared.inputHash != frozenInputHash {
		return empty, errors.Join(ErrNotDispatched, err)
	}
	release, err := e.Admission.Acquire(ctx, aicapability.TextInputIdentity{
		OrganizationID: identity.OrganizationID, ActorID: identity.ActorID, MemberID: identity.MemberID,
		InvocationID: identity.InvocationID, Operation: identity.Operation, Profile: identity.Profile,
	})
	if err != nil {
		return empty, errors.Join(ErrNotDispatched, err)
	}
	defer release()
	current := func(gateCtx context.Context) (aicapability.SharedPlatformSendPolicy, error) {
		live, livePolicy, liveErr := admission.Resolve(gateCtx)
		if liveErr != nil || !validStoreRouteChoiceRoute(live, identity.Profile) || !sameChoiceCredential(route.APIKey, live.APIKey) {
			return aicapability.SharedPlatformSendPolicy{}, errors.Join(aicapability.ErrSharedPlatformSendStopped, liveErr)
		}
		if authorizeErr := admission.Authorize(gateCtx); authorizeErr != nil {
			return aicapability.SharedPlatformSendPolicy{}, errors.Join(aicapability.ErrSharedPlatformSendStopped, authorizeErr)
		}
		return livePolicy, nil
	}
	fact := storeRouteChoiceFact(identity, prepared.inputHash)
	writer := terminalWriter{ctx: ctx}
	defer writer.close()
	var entered atomic.Bool
	var attempted, claimed, claimUncertain bool
	var reserveErr error
	transport := storeRouteChoiceTransport(func(request *http.Request) (*http.Response, error) {
		if !entered.CompareAndSwap(false, true) || !dispatchContextActive(request.Context()) {
			return nil, ErrNotDispatched
		}
		claimed, err = claimer.ClaimSharedPlatformDispatch(request.Context(), fact, policy, current)
		if !claimed {
			claimUncertain = !errors.Is(err, aicapability.ErrSharedPlatformSendStopped)
			return nil, ErrNotDispatched
		}
		livePolicy, liveErr := current(request.Context())
		if liveErr != nil || livePolicy != policy || !dispatchContextActive(request.Context()) {
			return nil, ErrNotDispatched
		}
		reserveErr = e.reserveClaimedUsage(request.Context(), fact)
		if reserveErr != nil || admission.BeforeSend(request.Context()) != nil || !dispatchContextActive(request.Context()) {
			return nil, ErrNotDispatched
		}
		if writer.reserve(request.Context(), e.Ledger, fact) != nil || !dispatchContextActive(ctx) {
			return nil, ErrNotDispatched
		}
		attempted = true
		return e.BaseTransport.RoundTrip(request)
	})
	outcome, runErr := prepared.run(ctx, route.APIKey, transport)
	if !attempted {
		if claimUncertain {
			return empty, errors.Join(ErrOutcomeUnknown, err)
		}
		if claimed {
			fact.Outcome, fact.UsageKnown, fact.FinishedAt = aicapability.InvocationFailed, true, time.Now().UTC()
			fact.ErrorCode = "rejected_before_dispatch"
			if reserveErr != nil {
				fact.ErrorCode = "reservation_failed_before_dispatch"
			}
			if err := e.terminal(writer.ctx, fact); err != nil {
				return empty, errors.Join(ErrOutcomeUnknown, err)
			}
		}
		return empty, errors.Join(ErrNotDispatched, reserveErr)
	}
	if !outcome.UsageKnown {
		return empty, ErrOutcomeUnknown
	}
	if runErr == nil {
		digest, digestErr := admission.OutputDigest(outcome.Answer)
		if decoded, hexErr := hex.DecodeString(digest); digestErr != nil || hexErr != nil ||
			len(decoded) != sha256.Size || hex.EncodeToString(decoded) != digest {
			runErr = ErrInvalid
		} else {
			fact.OutputHash = digest
		}
	}
	fact.Outcome = aicapability.InvocationSucceeded
	if runErr != nil {
		fact.Outcome = aicapability.InvocationUsageObservedFailed
		fact.ErrorCode = "invalid_model_output"
	}
	fact.UsageKnown, fact.FinishedAt, fact.ProviderRequestID = true, time.Now().UTC(), outcome.ProviderRequestID
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = int(outcome.Usage.InputText), int(outcome.Usage.OutputText), int(outcome.TotalTokens)
	fact.BillableUsage = &outcome.Usage
	if err := e.terminal(writer.ctx, fact); err != nil {
		return empty, errors.Join(ErrOutcomeUnknown, err)
	}
	if runErr != nil {
		return empty, errors.Join(ErrInvalid, runErr)
	}
	return outcome.Answer, nil
}

func storeRouteChoiceFact(identity aicapability.DecisionChoiceIdentity, digest string) aicapability.InvocationRecord {
	p := identity.Profile
	return aicapability.InvocationRecord{
		TenantID: identity.OrganizationID, UserID: identity.ActorID, MemberID: identity.MemberID,
		InvocationID: identity.InvocationID, Operation: identity.Operation, Capability: identity.Capability,
		BillingMode: p.BillingMode, OfficialTariff: p.OfficialTariff, Currency: p.Currency,
		ProviderID: p.ProviderID, ModelID: p.ModelID, PolicyVersion: p.UsageMappingVersion,
		ConfigurationVersion: p.RoutingPolicyVersion, CredentialReference: p.CredentialVersion, RoutingKey: p.ConnectionID,
		PromptKey: p.OutputSchemaVersion, PromptVersion: p.PromptVersion, InputHash: digest,
		MaximumPromptTokens: p.MaximumPromptTokens,
		Outcome:             aicapability.InvocationDispatched, StartedAt: time.Now().UTC(), SettlementVersion: aicapability.InvocationDirectSettlementV1, ReserveBeforeSend: true,
	}
}

func validStoreRouteChoiceRoute(route QualifiedRoute, expected aicapability.ModelProfile) bool {
	return route.CredentialOwner == credential.PlatformOwner && route.Endpoint != "" && EndpointIdentityDigest(route.Endpoint) == expected.EndpointIdentityDigest &&
		route.APIKey != "" && route.Profile == expected &&
		route.TextPurposeSpendLimits == (aicapability.TextPurposeSpendLimits{})
}

func sameChoiceCredential(a, b string) bool {
	first, second := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(first[:], second[:]) == 1
}

type storeRouteChoiceTransport func(*http.Request) (*http.Response, error)

func (f storeRouteChoiceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
