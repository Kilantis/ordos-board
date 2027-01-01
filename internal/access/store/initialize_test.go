//go:build integration

package store_test

import (
	"testing"
	"time"

	"code.kilantis.com/ordos-board/internal/access"
)

func TestInitializationPreservesAccountChanges(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if err := s.InitializeAdministrator(ctx, "admin", "short"); err == nil {
		t.Fatal("accepted invalid initial password")
	}
	if err := s.InitializeAdministrator(ctx, "admin", password); err != nil {
		t.Fatal(err)
	}
	signIn(t, s, "admin")
	if err := s.RecoverAdministrator(ctx, "admin", "replacement private password", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.InitializeAdministrator(ctx, "admin", password); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Login(ctx, "admin", password, time.Now()); err == nil {
		t.Fatal("initial password restored")
	}
	if _, err := s.Login(ctx, "admin", "replacement private password", time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryKeepsDisplayName(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if err := s.InitializeAdministrator(ctx, "ana", password); err != nil {
		t.Fatal(err)
	}
	name := "Ana Example"
	if _, err := s.PatchIdentity(ctx, "ana", access.OfUser, &name, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverAdministrator(ctx, "ana", "replacement-password", time.Now()); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetIdentity(ctx, "ana", access.OfUser)
	if err != nil || got.Name != name {
		t.Fatalf("display name = %q, err = %v", got.Name, err)
	}
}
