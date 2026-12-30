package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ResetCodeLife is how long a password reset code works.
const ResetCodeLife = 15 * time.Minute

// Errors for password resets.
var (
	ErrBadResetCode = errors.New("wrong or expired reset code")
	ErrNotSetUp     = errors.New("this server is not set up yet")
)

// NewResetCode makes a one-time code for choosing a new household password,
// replacing any earlier one. The caller must show it only to someone at the
// computer itself, since the code is the proof of being there: never send it
// over the network or write it to the log.
func (s *Store) NewResetCode(ctx context.Context) (string, error) {
	id, ok, err := s.OnlyHousehold(ctx)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrNotSetUp
	}
	// 40 random bits: with the limit on tries, far too many to guess in the
	// minutes a code works, and still short enough to type.
	code := rand.Text()[:8]
	_, err = s.db.ExecContext(ctx, `INSERT INTO password_resets (household_id, code_hash, expires_at) VALUES (?, ?, ?)
		ON CONFLICT (household_id) DO UPDATE SET code_hash = excluded.code_hash, expires_at = excluded.expires_at`,
		id, hashToken(code), fmtTime(s.now().Add(ResetCodeLife)))
	if err != nil {
		return "", err
	}
	return code[:4] + "-" + code[4:], nil
}

// CheckResetCode reports whether a code would work now, without using it up.
// It returns the code's household, or ErrBadResetCode.
func (s *Store) CheckResetCode(ctx context.Context, code string) (household int64, err error) {
	var expires string
	err = s.db.QueryRowContext(ctx, `SELECT household_id, expires_at FROM password_resets WHERE code_hash = ?`,
		hashToken(cleanResetCode(code))).Scan(&household, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrBadResetCode
	}
	if err != nil {
		return 0, err
	}
	if !s.now().Before(parseTime(expires)) {
		return 0, ErrBadResetCode
	}
	return household, nil
}

// ResetPassword uses up a code to set a new household password. With
// signOutAll, every device signed in so far is signed out too. It returns
// the household, for signing in the device that did it.
func (s *Store) ResetPassword(ctx context.Context, code, password string, signOutAll bool) (int64, error) {
	// Checked before the slow password hash, so wrong codes stay cheap.
	id, err := s.CheckResetCode(ctx, code)
	if err != nil {
		return 0, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// Deleting the code first makes it work once, even if two requests race.
	res, err := tx.ExecContext(ctx, `DELETE FROM password_resets WHERE household_id = ? AND code_hash = ?`,
		id, hashToken(cleanResetCode(code)))
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrBadResetCode
	}
	if _, err := tx.ExecContext(ctx, `UPDATE households SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
		return 0, err
	}
	if signOutAll {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE household_id = ?`, id); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

// cleanResetCode forgives how a code is typed: small letters, spaces, a
// missing dash, and the digits that look like letters. Codes use only A-Z
// and 2-7, so 0, 1 and 8 can only be misread letters.
func cleanResetCode(code string) string {
	return strings.NewReplacer("-", "", " ", "", "0", "O", "1", "I", "8", "B").Replace(strings.ToUpper(code))
}
