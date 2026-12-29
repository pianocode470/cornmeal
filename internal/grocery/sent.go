package grocery

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// ErrNotSent means the sent list doesn't exist, or a newer one replaced it.
var ErrNotSent = errors.New("no such sent list")

// sentFor is how long a sent list waits for a phone. After that it is most
// likely forgotten, and offering it would only confuse.
const sentFor = 7 * 24 * time.Hour

// SentList is a list sent from one device for a phone to pick up.
type SentList struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Items    []Item `json:"items"`
	SentFrom string `json:"sent_from"`
	// SavedOn is the device that picked it up, "" while it waits.
	SavedOn string `json:"saved_on"`
}

// Sent holds the list each household last sent to a phone.
type Sent struct {
	db  *sql.DB
	now func() time.Time
}

// NewSent returns a Sent using db.
func NewSent(db *sql.DB) *Sent {
	return &Sent{db: db, now: time.Now}
}

// Send replaces the household's sent list and returns the new one's id.
func (s *Sent) Send(ctx context.Context, household int64, title, from string, items []Item) (int64, error) {
	data, err := json.Marshal(items)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT OR REPLACE INTO sent_lists (household_id, title, items, sent_from, sent_at) VALUES (?, ?, ?, ?, ?)`,
		household, title, string(data), from, s.now().UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Latest returns the household's sent list, or ErrNotSent.
func (s *Sent) Latest(ctx context.Context, household int64) (SentList, error) {
	var l SentList
	var items string
	var savedOn sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, title, items, sent_from, saved_on FROM sent_lists WHERE household_id = ? AND sent_at > ?`,
		household, s.now().Add(-sentFor).UTC().Format(time.RFC3339)).Scan(&l.ID, &l.Title, &items, &l.SentFrom, &savedOn)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotSent
	}
	if err != nil {
		return l, err
	}
	l.SavedOn = savedOn.String
	return l, json.Unmarshal([]byte(items), &l.Items)
}

// MarkSaved records which device picked the list up.
func (s *Sent) MarkSaved(ctx context.Context, household, id int64, device string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE sent_lists SET saved_on = ? WHERE household_id = ? AND id = ?`, device, household, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotSent)
	}
	return nil
}
