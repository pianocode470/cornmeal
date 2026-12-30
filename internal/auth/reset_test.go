package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestResetPassword(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if _, err := s.NewResetCode(ctx); !errors.Is(err, ErrNotSetUp) {
		t.Fatalf("before setup: %v", err)
	}
	id, err := s.CreateHousehold(ctx, "Home", "the-old-password")
	if err != nil {
		t.Fatal(err)
	}
	phone, _, err := s.SignIn(ctx, "the-old-password", "phone")
	if err != nil {
		t.Fatal(err)
	}

	first, err := s.NewResetCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	code, err := s.NewResetCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "-", "AAAA-AAAA", first} {
		if _, err := s.ResetPassword(ctx, bad, "the-new-password", true); !errors.Is(err, ErrBadResetCode) {
			t.Fatalf("code %q: %v", bad, err)
		}
	}

	// Typed carelessly it still works, and other devices stay signed in.
	typed := strings.ToLower(strings.NewReplacer("-", " ", "O", "0", "I", "1", "B", "8").Replace(code))
	if got, err := s.ResetPassword(ctx, typed, "the-new-password", false); err != nil || got != id {
		t.Fatalf("reset = %d, %v", got, err)
	}
	if _, err := s.SessionFromToken(ctx, phone); err != nil {
		t.Fatalf("phone was signed out: %v", err)
	}
	if _, _, err := s.SignIn(ctx, "the-old-password", "x"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("old password: %v", err)
	}
	if _, _, err := s.SignIn(ctx, "the-new-password", "x"); err != nil {
		t.Fatalf("new password: %v", err)
	}
	if _, err := s.ResetPassword(ctx, code, "another-password", false); !errors.Is(err, ErrBadResetCode) {
		t.Fatalf("a code worked twice: %v", err)
	}

	code, err = s.NewResetCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword(ctx, code, "a-third-password", true); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionFromToken(ctx, phone); !errors.Is(err, ErrNoSession) {
		t.Fatalf("phone still signed in: %v", err)
	}
}

func TestResetCodeExpires(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if _, err := s.CreateHousehold(ctx, "Home", "the-old-password"); err != nil {
		t.Fatal(err)
	}
	code, err := s.NewResetCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Now().Add(ResetCodeLife + time.Second) }
	if _, err := s.ResetPassword(ctx, code, "the-new-password", false); !errors.Is(err, ErrBadResetCode) {
		t.Fatalf("expired code: %v", err)
	}
}

func TestResetStaysInItsHousehold(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if _, err := s.CreateHousehold(ctx, "Home", "the-old-password"); err != nil {
		t.Fatal(err)
	}
	// Installs have one household today, so the second is added directly.
	res, err := s.db.ExecContext(ctx, `INSERT INTO households (name, password_hash, created_at) VALUES ('Other', 'untouched', '')`)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := res.LastInsertId()
	theirs, _, err := s.StartSession(ctx, other, "theirs")
	if err != nil {
		t.Fatal(err)
	}
	code, err := s.NewResetCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ResetPassword(ctx, code, "the-new-password", true); err != nil {
		t.Fatal(err)
	}
	var hash string
	s.db.QueryRowContext(ctx, `SELECT password_hash FROM households WHERE id = ?`, other).Scan(&hash)
	if hash != "untouched" {
		t.Fatal("another household's password changed")
	}
	if _, err := s.SessionFromToken(ctx, theirs); err != nil {
		t.Fatalf("another household's device was signed out: %v", err)
	}
}
