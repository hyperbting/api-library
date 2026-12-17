package user

import (
	"testing"
	"time"
)

func TestFirestoreDocRoundTrip(t *testing.T) {
	u, err := NewEmailPasswordUser("player@example.com", "password123")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	u.EmailVerifiedAt = &now
	u.Status = AccountStatusActive

	doc := toDoc(u)
	// Firestore returns arrays as []any
	doc[fRoles] = []any{"player", "admin"}
	got := fromDoc(doc)

	if got.Email == nil || *got.Email != "player@example.com" || got.Platform != DevicePlatformEMAIL {
		t.Fatalf("identity lost: %+v", got)
	}
	if ok, _ := got.VerifyPassword("password123"); !ok {
		t.Fatal("password hash lost")
	}
	if !got.Roles.IsAdmin() || !got.Roles.IsPlayer() {
		t.Fatalf("roles lost: %v", got.Roles)
	}
	if got.EmailVerifiedAt == nil || got.Status != AccountStatusActive {
		t.Fatalf("status/verified lost: %+v", got)
	}
}

func TestDocIDMatchesAccessTokenIdentity(t *testing.T) {
	if got := docID(DevicePlatformEMAIL, "player@example.com"); got != "e|player@example.com" {
		t.Fatalf("got %q", got)
	}
}

func TestRowFromDoc(t *testing.T) {
	u, err := NewEmailPasswordUser("player@example.com", "password123")
	if err != nil {
		t.Fatal(err)
	}
	u.Name = "Tortoise"
	doc := toDoc(u)
	doc[fRoles] = []any{"player", "admin"} // Firestore returns arrays as []any
	row := rowFromDoc("e|player@example.com", doc)
	if row.UID != "e|player@example.com" || len(row.Providers) != 1 || row.CreatedAt == nil {
		t.Fatalf("email row: %+v", row)
	}
	p := row.Providers[0]
	if p.ProviderID != "email" || p.Label != "Email" || p.PlatformUID != "player@example.com" || p.DisplayName != "Tortoise" {
		t.Fatalf("email provider: %+v", p)
	}
	if len(row.Roles) != 2 || row.Roles[1] != "admin" {
		t.Fatalf("roles: %v", row.Roles)
	}

	// A player whose users/{uid} document does not exist (only sub-collections): listed, nothing linked.
	missing := rowFromDoc("AbC123", nil)
	if missing.UID != "AbC123" || missing.Providers == nil || len(missing.Providers) != 0 || missing.Roles == nil || missing.CreatedAt != nil {
		t.Fatalf("missing row: %+v", missing)
	}
}

func TestValidDocID(t *testing.T) {
	for id, want := range map[string]bool{"AbC123": true, "e|a@b.c": true, "": false, "a/b": false, ".": false, "..": false} {
		if got := validDocID(id); got != want {
			t.Errorf("validDocID(%q) = %v", id, got)
		}
	}
}
