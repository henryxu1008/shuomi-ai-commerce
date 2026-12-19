package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
)

func TestOwnedDirectoryCandidateScope(t *testing.T) {
	d := newDirectoryChoices()
	id := authidentity.AuthenticatedIdentity{EffectiveOrganizationID: "tenant", EffectiveMemberID: "member", UserID: "actor"}
	d.begin(id, enterpriseUnified, "account", 1, 0)("partial", []string{"exact"})
	if !d.contains(id, enterpriseUnified, "account", 1, "exact") || d.contains(id, platformUnified, "account", 1, "exact") || d.contains(id, enterpriseUnified, "account", 2, "exact") || d.contains(id, enterpriseUnified, "account", 1, "other") {
		t.Fatal("directory gate mismatch")
	}
	id.EffectiveOrganizationID = "other"
	if d.contains(id, enterpriseUnified, "account", 1, "exact") {
		t.Fatal("tenant leak")
	}
}
