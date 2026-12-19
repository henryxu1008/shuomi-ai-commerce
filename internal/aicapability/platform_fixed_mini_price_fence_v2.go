package aicapability

// The v2 price fence is a separately reviewed fixed-Mini Responses capability,
// not a wire protocol, a price approval, or an automatic alternative to v1.
const OpenAIFixedMiniPriceFenceV2 = "fixed-mini-price-fence-v2"
const OpenAIFixedMiniPriceFenceV2LimitUSDMicros = 240

// FixedMiniPriceFenceV2Seal pins the database objects and role identities of
// one independently prepared installation. Startup never infers this seal.
type FixedMiniPriceFenceV2Seal struct {
	NamespaceOID, ViewOID, FunctionOID, CurrentOID, RevisionsOID uint32
	SchemaOwnerOID, FunctionOwnerOID, PriceOwnerOID, RuntimeOID  uint32
}

func (s FixedMiniPriceFenceV2Seal) DefinitionReady() bool {
	return s.NamespaceOID != 0 && s.ViewOID != 0 && s.CurrentOID != 0 && s.RevisionsOID != 0 &&
		s.ViewOID != s.CurrentOID && s.ViewOID != s.RevisionsOID && s.CurrentOID != s.RevisionsOID &&
		s.SchemaOwnerOID != 0 && s.FunctionOwnerOID != 0 && s.PriceOwnerOID != 0 && s.RuntimeOID != 0 &&
		s.SchemaOwnerOID != s.FunctionOwnerOID && s.SchemaOwnerOID != s.PriceOwnerOID && s.SchemaOwnerOID != s.RuntimeOID &&
		s.FunctionOwnerOID != s.PriceOwnerOID && s.FunctionOwnerOID != s.RuntimeOID && s.PriceOwnerOID != s.RuntimeOID
}

func (s FixedMiniPriceFenceV2Seal) Valid() bool {
	return s.DefinitionReady() && s.FunctionOID != 0
}
