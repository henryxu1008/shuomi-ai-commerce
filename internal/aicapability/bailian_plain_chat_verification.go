package aicapability

import "time"

const (
	BailianPlainChatVerificationVersion         = "bailian-platform-ordinary-chat-v1"
	BailianPlainChatVerificationPriceChannel    = "bailian-ordinary-chat-verification"
	BailianPlainChatVerificationOutputTolerance = 10
)

// Bailian uses its own authorized price and CNY ledger evidence. It never
// carries the OpenAI USD diagnostic quote.
type BailianPlainChatVerificationEvidence struct {
	CredentialRevision     int64     `json:"credentialRevision"`
	PriceHead              string    `json:"priceHead"`
	PriceFrom              time.Time `json:"priceFrom"`
	PriceUntil             time.Time `json:"priceUntil"`
	AuthorizationUntil     time.Time `json:"authorizationUntil"`
	MaximumRequestedOutput int64     `json:"maximumRequestedOutput"`
	WorstCaseMicropoints   int64     `json:"worstCaseMicropoints"`
}

func BailianPlainChatProofReference(connection, reference, endpoint, model, version string) string {
	return ScopedCommandID("bpc-ref-", BailianPlainChatVerificationVersion, connection,
		ScopedCommandID("", "bailian-chat-target", reference, endpoint, model), version)
}
