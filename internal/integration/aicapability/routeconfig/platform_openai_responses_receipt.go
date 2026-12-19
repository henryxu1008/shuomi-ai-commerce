package routeconfiguration

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

type originalOpenAIResponsesReceiptReader interface {
	OpenAIResponsesSolSlotClaimed(context.Context, string) (bool, error)
	FindOpenAIResponsesOriginalReceipt(context.Context, string, string, string, string, string, string) (aicapability.InvocationRecord, bool, error)
}

// A historical receipt does not require the present key/model generation to
// equal the old generation. Authorization is rechecked but the original
// identity comes from the immutable claim; this read cannot act on the key.
func (s *PlatformChannels) OpenAIResponsesOriginalReceipt(ctx context.Context, op PlatformOpenAITextProbeOperator, connection, key string, authorize func(context.Context) bool) (PlatformOpenAITextProbeView, error) {
	var z PlatformOpenAITextProbeView
	if !s.openAIProbeActor(op, authorize, ctx) {
		return z, ErrModelQueryForbidden
	}
	if !credential.IsRegisteredConnection(connection) || !aicapability.ValidOpenAIResponsesRequestKey(key) {
		return z, d.ErrInvalid
	}
	p := s.OpenAITextProbe
	if p == nil || !p.OriginalResponsesReceipts || p.purpose() != "" {
		return z, d.ErrNotFound
	}
	ledger, ok := p.Ledger.(originalOpenAIResponsesReceiptReader)
	if !ok {
		return z, d.ErrUnavailable
	}
	fact, found, err := ledger.FindOpenAIResponsesOriginalReceipt(ctx, op.Organization, op.Actor, op.Member, op.Project, connection, key)
	if err != nil {
		return z, err
	}
	if !found {
		return z, d.ErrNotFound
	}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return z, ErrModelQueryForbidden
	}
	evidence := fact.PlatformVerification
	if evidence == nil || evidence.OpenAI == nil || evidence.OpenAI.Confirmation == nil || evidence.ConnectionID != connection ||
		evidence.OpenAI.Confirmation.Project != op.Project || evidence.OpenAI.Confirmation.RequestKey != key ||
		fact.TenantID != op.Organization || fact.UserID != op.Actor || fact.MemberID != op.Member || fact.ModelID != governed.OpenAISolCountModel {
		return z, d.ErrNotFound
	}
	view, _, err := renderOpenAITextFact(PlatformOpenAITextProbeView{OriginalReceipt: true, ConnectionID: connection, Model: fact.ModelID,
		ModelVersion: evidence.OpenAI.ModelRevision, CredentialRevision: evidence.OpenAI.CredentialRevision}, fact, nil, false)
	return view, err
}
