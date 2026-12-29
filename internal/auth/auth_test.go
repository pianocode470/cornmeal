package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pianocode470/cornmeal/internal/db"
)

func TestPasswordRoundTrip(t *testing.T) {
	h, err := HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected encoding %q", h)
	}
	if ok, err := VerifyPassword(h, "correct horse battery"); !ok || err != nil {
		t.Fatalf("right password rejected: %v", err)
	}
	if ok, _ := VerifyPassword(h, "correct horse batterY"); ok {
		t.Fatal("wrong password accepted")
	}
	h2, _ := HashPassword("correct horse battery")
	if h == h2 {
		t.Fatal("two hashes of the same password are identical: salt missing")
	}
	if _, err := VerifyPassword("$2a$10$bcrypt", "x"); err == nil {
		t.Fatal("expected an error for a non-argon2 hash")
	}
}

func newStore(t *testing.T) (*Store, *db.DB) {
	t.Helper()
	d, err := db.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return NewStore(d.DB), d
}

func TestSetupOnlyOnce(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if need, _ := s.SetupNeeded(ctx); !need {
		t.Fatal("new database should need setup")
	}
	// Two setups racing: exactly one wins.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.CreateHousehold(ctx, "Home", "password-123")
		}()
	}
	wg.Wait()
	wins := 0
	for _, err := range errs {
		if err == nil {
			wins++
		} else if !errors.Is(err, ErrAlreadySetUp) {
			t.Fatalf("unexpected error %v", err)
		}
	}
	if wins != 1 {
		t.Fatalf("%d setups succeeded, want 1", wins)
	}
	if need, _ := s.SetupNeeded(ctx); need {
		t.Fatal("still needs setup after creating a household")
	}
}

func TestSignInAndSessions(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if _, _, err := s.SignIn(ctx, "anything", "phone"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("sign-in before setup: %v", err)
	}
	hh, _ := s.CreateHousehold(ctx, "Home", "password-123")

	if _, _, err := s.SignIn(ctx, "nope-nope-nope", "phone"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password: %v", err)
	}
	token, sess, err := s.SignIn(ctx, "password-123", "phone")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.SessionFromToken(ctx, token)
	if err != nil || got.ID != sess.ID || got.HouseholdID != hh {
		t.Fatalf("session lookup: %+v, %v", got, err)
	}
	if _, err := s.SessionFromToken(ctx, token+"x"); !errors.Is(err, ErrNoSession) {
		t.Fatal("altered token accepted")
	}

	list, _ := s.Sessions(ctx, hh)
	if len(list) != 1 || list[0].DeviceName != "phone" {
		t.Fatalf("sessions = %+v", list)
	}

	if err := s.SignOut(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionFromToken(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatal("token still works after sign-out")
	}
}

func TestTokenNotStoredInPlainText(t *testing.T) {
	ctx := context.Background()
	s, d := newStore(t)
	hh, _ := s.CreateHousehold(ctx, "Home", "password-123")
	token, _, _ := s.StartSession(ctx, hh, "laptop")
	var n int
	d.QueryRowContext(ctx, `SELECT COUNT(*) FROM sessions WHERE token_hash = ? OR id = ?`, []byte(token), token).Scan(&n)
	if n != 0 {
		t.Fatal("raw token found in the database")
	}
}

func TestIdleSessionExpires(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	hh, _ := s.CreateHousehold(ctx, "Home", "password-123")
	start := time.Now()
	s.now = func() time.Time { return start }
	token, _, _ := s.StartSession(ctx, hh, "tablet")

	s.now = func() time.Time { return start.Add(IdleTimeout - time.Hour) }
	if _, err := s.SessionFromToken(ctx, token); err != nil {
		t.Fatalf("session should still be valid: %v", err)
	}
	// Using it refreshed last_seen, so another almost-full period is fine.
	s.now = func() time.Time { return start.Add(2*IdleTimeout - 3*time.Hour) }
	if _, err := s.SessionFromToken(ctx, token); err != nil {
		t.Fatalf("session should have been refreshed: %v", err)
	}
	s.now = func() time.Time { return start.Add(4 * IdleTimeout) }
	if _, err := s.SessionFromToken(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatal("idle session should have expired")
	}
}

// A household must never see or sign out another household's devices.
func TestHouseholdIsolation(t *testing.T) {
	ctx := context.Background()
	s, d := newStore(t)
	a, _ := s.CreateHousehold(ctx, "A", "password-aaa")
	// Setup allows only one household, so add the second one directly.
	res, err := d.ExecContext(ctx, `INSERT INTO households (name, password_hash, created_at) VALUES ('B', 'x', '2026-01-01T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := res.LastInsertId()
	_, sessB, _ := s.StartSession(ctx, b, "b-phone")
	s.StartSession(ctx, a, "a-phone")

	listA, _ := s.Sessions(ctx, a)
	for _, x := range listA {
		if x.ID == sessB.ID {
			t.Fatal("household A can see household B's device")
		}
	}
	if err := s.RevokeSession(ctx, a, sessB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("household A revoked B's device: %v", err)
	}
	if listB, _ := s.Sessions(ctx, b); len(listB) != 1 {
		t.Fatal("household B's device was removed")
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3, 5, time.Minute)
	now := time.Now()
	l.now = func() time.Time { return now }
	for range 3 {
		if !l.Allow("ip1") {
			t.Fatal("blocked too early")
		}
		l.Fail("ip1")
	}
	if l.Allow("ip1") {
		t.Fatal("not blocked after 3 failures")
	}
	if !l.Allow("ip2") {
		t.Fatal("another address should still be allowed")
	}
	l.Fail("ip2")
	l.Fail("ip3")
	if l.Allow("ip4") {
		t.Fatal("global limit not applied")
	}
	now = now.Add(time.Minute)
	if !l.Allow("ip1") {
		t.Fatal("still blocked after the window")
	}
	l.Fail("ip5")
	l.Succeed("ip5")
	if !l.Allow("ip5") {
		t.Fatal("success should clear failures")
	}
}

func TestOnlyHousehold(t *testing.T) {
	ctx := context.Background()
	s, _ := newStore(t)
	if _, ok, err := s.OnlyHousehold(ctx); ok || err != nil {
		t.Fatalf("before setup: ok=%v err=%v, want false, nil", ok, err)
	}
	id, err := s.CreateHousehold(ctx, "Home", "password-123")
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.OnlyHousehold(ctx)
	if !ok || err != nil || got != id {
		t.Fatalf("got %d %v %v, want %d", got, ok, err, id)
	}
}
