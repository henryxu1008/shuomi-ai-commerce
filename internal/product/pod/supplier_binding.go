package pod

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

const (
	SupplierPrintify     = "printify"
	SupplierPrintKK      = "printkk"
	SupplierTestChecking = "checking"
	SupplierTestFailed   = "failed"
	SupplierTestVerified = "verified"
)

func ValidCatalogProvider(p string) bool { return p == SupplierPrintify || p == SupplierPrintKK }

// SupplierBinding is enterprise-local connection identity, not a verified
// merchant identity, a store, an order permission or a product source.
type SupplierBinding struct {
	OrganizationID, Provider, AccountID                        string
	Revision                                                   int64
	Configured                                                 bool
	KeyID                                                      string `json:"-"`
	Ciphertext                                                 string `json:"-"`
	UpdatedAt                                                  time.Time
	ConfigOperationID, ConfigAction, ConfigActor, ConfigMember string
	ConfigExpectedRevision                                     int64
	TestOperationID, TestActor, TestMember, TestState          string
	TestRevision, TestGeneration                               int64
	TestStartedAt                                              time.Time
	VerifiedRevision                                           int64
	VerifiedAt                                                 time.Time
	EvidenceSHA256                                             string
}

func (b SupplierBinding) Connection() SupplierConnection {
	return SupplierConnection{OrganizationID: b.OrganizationID, Provider: b.Provider, AccountID: b.AccountID, Revision: strconv.FormatInt(b.Revision, 10)}
}
func (b SupplierBinding) Verified() bool {
	return b.Configured && b.Revision > 0 && b.VerifiedRevision == b.Revision && !b.VerifiedAt.IsZero() && hexDigest(b.EvidenceSHA256)
}
func (b SupplierBinding) ValidateMetadata() error {
	c := collection.Scope{OrganizationID: b.OrganizationID, ActorID: b.ConfigActor, MemberID: b.ConfigMember}
	if c.Validate() != nil || !ValidCatalogProvider(b.Provider) || !collection.ValidID(b.AccountID) || b.Revision <= 0 || b.UpdatedAt.IsZero() || !collection.ValidID(b.ConfigOperationID) || b.ConfigExpectedRevision != b.Revision-1 ||
		(b.ConfigAction != "save" && b.ConfigAction != "disconnect") || (b.ConfigAction == "disconnect" && b.Revision < 2) || b.Configured != (b.ConfigAction == "save") {
		return ErrUnavailable
	}
	if b.VerifiedRevision == 0 {
		if !b.VerifiedAt.IsZero() || b.EvidenceSHA256 != "" {
			return ErrUnavailable
		}
	} else if !b.Verified() || b.TestState != SupplierTestVerified || b.VerifiedAt.Before(b.TestStartedAt) {
		return ErrUnavailable
	}
	if b.TestState == "" {
		if b.TestOperationID != "" || b.TestActor != "" || b.TestMember != "" || b.TestRevision != 0 || b.TestGeneration != 0 || !b.TestStartedAt.IsZero() || b.VerifiedRevision != 0 {
			return ErrUnavailable
		}
	} else {
		scope := collection.Scope{OrganizationID: b.OrganizationID, ActorID: b.TestActor, MemberID: b.TestMember}
		if !b.Configured || scope.Validate() != nil || !collection.ValidID(b.TestOperationID) || b.TestRevision != b.Revision || b.TestGeneration < 1 || b.TestStartedAt.IsZero() ||
			(b.TestState != SupplierTestChecking && b.TestState != SupplierTestFailed && b.TestState != SupplierTestVerified) || b.TestState == SupplierTestVerified && !b.Verified() {
			return ErrUnavailable
		}
	}
	return nil
}
func (b SupplierBinding) ValidateSealed() error {
	if b.ValidateMetadata() != nil || (b.Configured && (b.KeyID == "" || len(b.KeyID) > 128 || b.Ciphertext == "" || len(b.Ciphertext) > 16384)) ||
		(!b.Configured && (b.KeyID != "" || b.Ciphertext != "")) {
		return ErrUnavailable
	}
	return nil
}
func (b SupplierBinding) AssociatedData() []byte {
	// Closed array and canonical revision bind sealed credentials to only this
	// enterprise, provider, connection and revision for catalog reads.
	data, _ := json.Marshal([]string{"pod-catalog-credential-v1", b.OrganizationID, b.Provider, b.AccountID, strconv.FormatInt(b.Revision, 10)})
	return data
}

// Metadata never contains either plaintext or protected credentials. Command
// identity is visible only to the original member for bounded readback.
type SupplierBindingMetadata struct {
	Provider          string     `json:"provider"`
	AccountID         string     `json:"accountId"`
	Revision          string     `json:"revision"`
	Configured        bool       `json:"configured"`
	Verified          bool       `json:"verified"`
	VerifiedAt        *time.Time `json:"verifiedAt,omitempty"`
	ConfigOperationID string     `json:"configOperationId,omitempty"`
	TestOperationID   string     `json:"testOperationId,omitempty"`
	TestState         string     `json:"testState"`
	TestGeneration    string     `json:"testGeneration"`
}

func EmptySupplierBinding(provider string) SupplierBindingMetadata {
	return SupplierBindingMetadata{Provider: provider, Revision: "0", TestState: "unverified", TestGeneration: "0"}
}
func (b SupplierBinding) Metadata(s collection.Scope, now time.Time) SupplierBindingMetadata {
	m := SupplierBindingMetadata{Provider: b.Provider, AccountID: b.AccountID, Revision: strconv.FormatInt(b.Revision, 10), Configured: b.Configured, Verified: b.Verified(), TestState: "unverified", TestGeneration: strconv.FormatInt(b.TestGeneration, 10)}
	if b.Verified() {
		v := b.VerifiedAt
		m.VerifiedAt = &v
	}
	if b.TestState != "" {
		m.TestState = b.TestState
		if b.TestState == SupplierTestChecking && !now.Before(b.TestStartedAt.Add(30*time.Second)) {
			m.TestState = "unknown"
		}
	}
	if s.OrganizationID == b.OrganizationID && s.ActorID == b.ConfigActor && s.MemberID == b.ConfigMember {
		m.ConfigOperationID = b.ConfigOperationID
	}
	if s.OrganizationID == b.OrganizationID && s.ActorID == b.TestActor && s.MemberID == b.TestMember {
		m.TestOperationID = b.TestOperationID
	}
	return m
}

type SupplierBindingCommand struct {
	Provider         string `json:"provider"`
	AccountID        string `json:"accountId"`
	ExpectedRevision string `json:"expectedRevision"`
	OperationID      string `json:"operationId"`
	Action           string `json:"action"`
	Token            string `json:"token,omitempty"`
	APIKey           string `json:"apiKey,omitempty"`
	Secret           string `json:"secret,omitempty"`
}

func strictCredential(s string) bool {
	return s != "" && len(s) <= 4096 && strings.IndexFunc(s, func(r rune) bool { return r <= 32 || r >= 127 }) < 0
}

type SupplierCatalogSecret struct{ Token, APIKey, Secret string }

func (s SupplierCatalogSecret) Valid(provider string) bool {
	return provider == SupplierPrintify && strictCredential(s.Token) && s.APIKey == "" && s.Secret == "" ||
		provider == SupplierPrintKK && s.Token == "" && strictCredential(s.APIKey) && strictCredential(s.Secret)
}
func ParseSupplierRevision(s string) (int64, error) {
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || n < 0 || strconv.FormatInt(n, 10) != s {
		return 0, ErrInvalid
	}
	return n, nil
}
func (c SupplierBindingCommand) Validate() (int64, SupplierCatalogSecret, error) {
	n, e := ParseSupplierRevision(c.ExpectedRevision)
	secret := SupplierCatalogSecret{c.Token, c.APIKey, c.Secret}
	if e != nil || !ValidCatalogProvider(c.Provider) || !collection.ValidID(c.OperationID) ||
		n == 0 && c.AccountID != "" || n > 0 && !collection.ValidID(c.AccountID) ||
		c.Action == "save" && !secret.Valid(c.Provider) ||
		c.Action == "disconnect" && (n == 0 || secret != (SupplierCatalogSecret{})) ||
		c.Action != "save" && c.Action != "disconnect" {
		return 0, SupplierCatalogSecret{}, ErrInvalid
	}
	return n, secret, nil
}
