package grocery

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"time"
	"unicode/utf8"
)

// ErrBadList means a list or item key the app would never make.
var ErrBadList = errors.New("unknown grocery list")

var listKeyRe = regexp.MustCompile(`^(plan:\d{4}-\d{2}-\d{2}|plan:anytime|recipe:[1-9]\d{0,18})$`)

// maxItemKey matches the longest ingredient line the app accepts.
const maxItemKey = 1000

// Checks stores which items are ticked off, per household.
type Checks struct {
	db  *sql.DB
	now func() time.Time
}

// NewChecks returns a Checks using db.
func NewChecks(db *sql.DB) *Checks {
	return &Checks{db: db, now: time.Now}
}

// PlanList names the ticks of the meal board's list for the week starting
// on a day, or for "anytime" meals.
func PlanList(day string) string { return "plan:" + day }

// RecipeList names the ticks of one recipe's list.
func RecipeList(id int64) string { return "recipe:" + strconv.FormatInt(id, 10) }

func validKeys(list, item string) bool {
	return listKeyRe.MatchString(list) && item != "" && len(item) <= maxItemKey && utf8.ValidString(item)
}

// Set ticks an item, or unticks it.
func (c *Checks) Set(ctx context.Context, household int64, list, item string, checked bool) error {
	if !validKeys(list, item) {
		return ErrBadList
	}
	var err error
	if checked {
		_, err = c.db.ExecContext(ctx, `INSERT INTO grocery_checks (household_id, list_key, item_key, checked_at) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, household, list, item, c.now().UTC().Format(time.RFC3339))
	} else {
		_, err = c.db.ExecContext(ctx, `DELETE FROM grocery_checks WHERE household_id = ? AND list_key = ? AND item_key = ?`, household, list, item)
	}
	return err
}

// Clear unticks everything on a list.
func (c *Checks) Clear(ctx context.Context, household int64, list string) error {
	if !listKeyRe.MatchString(list) {
		return ErrBadList
	}
	_, err := c.db.ExecContext(ctx, `DELETE FROM grocery_checks WHERE household_id = ? AND list_key = ?`, household, list)
	return err
}

// Mark sets Checked on the items that are ticked on list.
func (c *Checks) Mark(ctx context.Context, household int64, list string, items []Item) error {
	rows, err := c.db.QueryContext(ctx, `SELECT item_key FROM grocery_checks WHERE household_id = ? AND list_key = ?`, household, list)
	if err != nil {
		return err
	}
	defer rows.Close()
	ticked := map[string]bool{}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return err
		}
		ticked[k] = true
	}
	for i := range items {
		items[i].Checked = ticked[items[i].Key]
	}
	return rows.Err()
}
