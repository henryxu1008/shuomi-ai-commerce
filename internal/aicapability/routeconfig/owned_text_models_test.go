package routeconfig

import "testing"

func TestOwnedTextBindingVersionCarriesOnlyRegisteredConnection(t *testing.T) {
	conn := "uc-82002760-53fd-83b6-bde6-3776beddc558"
	ref := OwnedTextReference("team", conn, "model", "version", "proof")
	if !IsManagedBindingID(ref.ID) || OwnedTextConnection(ref) != conn || ref == OwnedTextReference("other", conn, "model", "version", "proof") || ref == OwnedTextReference("team", conn, "model", "version", "next") {
		t.Fatal("wrong binding domain")
	}
	ref.Version = ManagedTextBindingVersion
	if OwnedTextConnection(ref) != "" {
		t.Fatal("ordinary binding treated as owned registration")
	}
}
