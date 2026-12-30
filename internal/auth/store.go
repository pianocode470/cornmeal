package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"
)

// Errors returned by the store.
var (
	ErrAlreadySetUp  = errors.New("this server is already set up")
	ErrWrongPassword = errors.New("wrong password")
	ErrNoSession     = errors.New("not signed in")
	ErrNotFound      = errors.New("not found")
)

// Session lifetime: a device is signed out after 90 days without use.
const (
	IdleTimeout      = 90 * 24 * time.Hour
	lastSeenInterval = time.Hour // how often last_seen_at is refreshed
)

// Session is one signed-in device.
type Session struct {
	ID          string
	HouseholdID int64
	DeviceName  string
	CreatedAt   time.Time
	LastSeenAt  time.Time
}

// Household is a shared recipe library and its password.
type Household struct {
	ID   int64
	Name string
}

// Store reads and writes households and sessions. Every method that touches
// household data takes the household id, so one household can never reach
// another's rows.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore returns a Store using db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db, now: time.Now}
}

// SetupNeeded reports whether no household exists yet.
func (s *Store) SetupNeeded(ctx context.Context) (bool, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM households`).Scan(&n)
	return n == 0, err
}

// CreateHousehold creates the first household. It fails with ErrAlreadySetUp
// if one exists, even when two setup requests race.
func (s *Store) CreateHousehold(ctx context.Context, name, password string) (int64, error) {
	hash, err := HashPassword(password)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO households (name, password_hash, created_at)
		SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM households)`, name, hash, s.stamp())
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrAlreadySetUp
	}
	return res.LastInsertId()
}

// OnlyHousehold returns the install's household, for work that isn't tied
// to a signed-in device, such as the recipes folder. ok is false before
// first-time setup. Each install has exactly one household today; when that
// changes, each recipes folder will need an owner instead.
func (s *Store) OnlyHousehold(ctx context.Context) (id int64, ok bool, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT id FROM households ORDER BY id LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// Household returns a household by id.
func (s *Store) Household(ctx context.Context, id int64) (Household, error) {
	h := Household{ID: id}
	err := s.db.QueryRowContext(ctx, `SELECT name FROM households WHERE id = ?`, id).Scan(&h.Name)
	if errors.Is(err, sql.ErrNoRows) {
		return h, ErrNotFound
	}
	return h, err
}

// RenameHousehold changes the household's (kitchen's) name.
func (s *Store) RenameHousehold(ctx context.Context, id int64, name string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE households SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SignIn checks the household password and starts a session for a device.
// It returns the token to put in the cookie.
func (s *Store) SignIn(ctx context.Context, password, deviceName string) (token string, sess Session, err error) {
	// One household per install for now, so the password alone identifies it.
	var id int64
	var hash string
	err = s.db.QueryRowContext(ctx, `SELECT id, password_hash FROM households ORDER BY id LIMIT 1`).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", Session{}, ErrWrongPassword
	}
	if err != nil {
		return "", Session{}, err
	}
	ok, err := VerifyPassword(hash, password)
	if err != nil {
		return "", Session{}, err
	}
	if !ok {
		return "", Session{}, ErrWrongPassword
	}
	return s.StartSession(ctx, id, deviceName)
}

// StartSession creates a session for a household without a password check.
// Only setup and a password reset (which just set the password) and SignIn
// call it.
func (s *Store) StartSession(ctx context.Context, householdID int64, deviceName string) (string, Session, error) {
	token := rand.Text() + rand.Text() // two 26-char values: 256 bits
	now := s.now().UTC()
	sess := Session{ID: rand.Text(), HouseholdID: householdID, DeviceName: deviceName, CreatedAt: now, LastSeenAt: now}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sessions (id, household_id, token_hash, device_name, created_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?)`, sess.ID, householdID, hashToken(token), deviceName, fmtTime(now), fmtTime(now))
	if err != nil {
		return "", Session{}, err
	}
	return token, sess, nil
}

// SessionFromToken returns the session for a cookie token, ending it if it
// has been idle too long.
func (s *Store) SessionFromToken(ctx context.Context, token string) (Session, error) {
	if token == "" {
		return Session{}, ErrNoSession
	}
	var sess Session
	var created, seen string
	err := s.db.QueryRowContext(ctx, `SELECT id, household_id, device_name, created_at, last_seen_at
		FROM sessions WHERE token_hash = ?`, hashToken(token)).Scan(&sess.ID, &sess.HouseholdID, &sess.DeviceName, &created, &seen)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, err
	}
	sess.CreatedAt, sess.LastSeenAt = parseTime(created), parseTime(seen)

	now := s.now().UTC()
	if now.Sub(sess.LastSeenAt) > IdleTimeout {
		s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sess.ID)
		return Session{}, ErrNoSession
	}
	if now.Sub(sess.LastSeenAt) > lastSeenInterval {
		sess.LastSeenAt = now
		if _, err := s.db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, fmtTime(now), sess.ID); err != nil {
			return Session{}, err
		}
	}
	return sess, nil
}

// SignOut ends the session for a token.
func (s *Store) SignOut(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, hashToken(token))
	return err
}

// Sessions lists a household's signed-in devices, most recently used first.
func (s *Store) Sessions(ctx context.Context, householdID int64) ([]Session, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, device_name, created_at, last_seen_at
		FROM sessions WHERE household_id = ? ORDER BY last_seen_at DESC`, householdID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Session
	for rows.Next() {
		sess := Session{HouseholdID: householdID}
		var created, seen string
		if err := rows.Scan(&sess.ID, &sess.DeviceName, &created, &seen); err != nil {
			return nil, err
		}
		sess.CreatedAt, sess.LastSeenAt = parseTime(created), parseTime(seen)
		out = append(out, sess)
	}
	return out, rows.Err()
}

// RevokeSession signs out one device of a household.
func (s *Store) RevokeSession(ctx context.Context, householdID int64, sessionID string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE household_id = ? AND id = ?`, householdID, sessionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) stamp() string { return fmtTime(s.now().UTC()) }

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func fmtTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// parseTime reads a stored timestamp. A damaged value becomes the zero time,
// which makes the session count as expired rather than crash the server.
func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}
