package routeconfig

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"strings"
)

// The opaque id binds all eligibility facts, including the tested credential
// generation. The version locates the account for requalification and locking.
// v1 bindings keep using the existing single-model binding table.
func OwnedTextReference(org, conn, model, version, proof string) ModelBindingReference {
	if !credential.ValidID(org) || org == credential.PlatformOwner || !credential.IsRegisteredConnection(conn) || !ai.ValidRegisteredPlatformTextModel(model) || !ValidFact(version, 79) || !ValidFact(proof, 128) {
		return ModelBindingReference{}
	}
	return ModelBindingReference{ID: ai.ScopedCommandID("um-", "owned-text-v1", org, conn, model+"\x00"+version+"\x00"+proof), Version: "owned-v1-" + conn + "." + version}
}
func OwnedTextConnection(ref ModelBindingReference) string {
	conn, _ := OwnedTextRegistration(ref)
	return conn
}

// OwnedTextRegistration identifies a candidate, never proof of its current eligibility.
func OwnedTextRegistration(ref ModelBindingReference) (string, string) {
	conn, ok := strings.CutPrefix(ref.Version, "owned-v1-")
	conn, version, hasVersion := strings.Cut(conn, ".")
	if !ok || !hasVersion || !ValidFact(version, 79) || !IsManagedBindingID(ref.ID) || !credential.IsRegisteredConnection(conn) {
		return "", ""
	}
	return conn, version
}

const ownedDraftPrefix = "ai.models.enterprise-text-drafts."

// Keep the original enterprise workspace's drafts in their sole owner.
// All other registered text channels use the same validated record shape.
func OwnedTextDraftScope(org, conn, template string) Scope {
	if template == credential.EnterpriseBailianCatalog {
		return EnterpriseBailianCatalogDraftScope(org, conn)
	}
	return Scope{OrganizationID: org, Capability: ownedDraftPrefix + conn}
}
func IsOwnedTextDraftScope(scope Scope) bool {
	child, ok := strings.CutPrefix(scope.Capability, ownedDraftPrefix)
	return IsEnterpriseBailianCatalogDraftScope(scope) || ok && scope.OrganizationID != credential.PlatformOwner && credential.IsRegisteredConnection(child)
}
