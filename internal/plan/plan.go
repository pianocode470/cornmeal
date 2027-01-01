// Package plan stores the meal board: recipes placed on days (or on
// "anytime", for meals with no date), in order, each with how much to make. Every method takes the household id, so one
// household can never see or change another's board.
package plan

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/pianocode470/cornmeal/internal/grocery"
	"github.com/pianocode470/cornmeal/internal/recipes"
)

// Anytime is the day of meals planned without a date.
const Anytime = "anytime"

// DayLayout is how days are written: 2026-12-17.
const DayLayout = time.DateOnly

// Limits that keep requests reasonable.
const (
	MaxDays    = 31  // the most days one request can show
	MaxPerDay  = 20  // planned recipes on one day
	MaxAnytime = 100 // anytime meals
	MinScale   = 0.25
	MaxScale   = 12
)

// Errors returned by the store.
var (
	ErrNotFound       = errors.New("not on the board")
	ErrRecipeNotFound = errors.New("recipe not found")
	ErrBadDay         = errors.New("day must look like 2026-12-17")
	ErrBadScale       = errors.New("scale must be ¼ to 12")
	ErrDayFull        = errors.New("that day is full")
	ErrAnytimeFull    = errors.New("anytime meals are full")
	ErrBadSpan        = errors.New("a board shows 1 to 31 days")
)

// Item is one recipe placed on a day, or on Anytime.
type Item struct {
	ID       int64   `json:"id"`
	Day      string  `json:"day"`
	RecipeID int64   `json:"recipe_id"`
	Title    string  `json:"title"`
	Servings string  `json:"servings"`
	AI       bool    `json:"ai"`
	Scale    float64 `json:"scale"`
	Photo    string  `json:"photo,omitempty"` // names the photo to show
}

// Day is a date and what is planned for it, in order.
type Day struct {
	Date  string `json:"date"`
	Items []Item `json:"items"`
}

// Store reads and writes the board.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// NewStore returns a Store using db.
func NewStore(db *sql.DB) *Store {
	return &Store{db: db, now: time.Now}
}

// ParseDay checks a day written as 2026-12-17.
func ParseDay(s string) (time.Time, error) {
	t, err := time.Parse(DayLayout, s)
	if err != nil || t.Year() < 2000 || t.Year() > 2200 {
		return time.Time{}, ErrBadDay
	}
	return t, nil
}

// checkDay checks where a meal is being put: a date, or Anytime.
func checkDay(s string) error {
	if s == Anytime {
		return nil
	}
	_, err := ParseDay(s)
	return err
}

func checkScale(s float64) error {
	if !(s >= MinScale && s <= MaxScale) {
		return ErrBadScale
	}
	return nil
}

// Week returns days from..from+n-1, each with its planned recipes.
func (s *Store) Week(ctx context.Context, household int64, from string, n int) ([]Day, error) {
	start, err := ParseDay(from)
	if err != nil {
		return nil, err
	}
	if n < 1 || n > MaxDays {
		return nil, ErrBadSpan
	}
	end := start.AddDate(0, 0, n-1).Format(DayLayout)
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.day, p.recipe_id, r.title, r.servings, `+recipes.UsedAI+`, p.scale, `+recipes.PhotoColumn+`
		FROM meal_plan p JOIN recipes r ON r.household_id = p.household_id AND r.id = p.recipe_id AND r.deleted_at = ''
		WHERE p.household_id = ? AND p.day BETWEEN ? AND ?
		ORDER BY p.day, p.position, p.id`, household, from, end)
	if err != nil {
		return nil, err
	}
	items, err := scanItems(rows)
	if err != nil {
		return nil, err
	}
	byDay := map[string][]Item{}
	for _, it := range items {
		byDay[it.Day] = append(byDay[it.Day], it)
	}
	days := make([]Day, n)
	for i := range days {
		d := start.AddDate(0, 0, i).Format(DayLayout)
		days[i] = Day{Date: d, Items: byDay[d]}
		if days[i].Items == nil {
			days[i].Items = []Item{}
		}
	}
	return days, nil
}

// Anytime returns the meals planned without a date, in order.
func (s *Store) Anytime(ctx context.Context, household int64) ([]Item, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id, p.day, p.recipe_id, r.title, r.servings, `+recipes.UsedAI+`, p.scale, `+recipes.PhotoColumn+`
		FROM meal_plan p JOIN recipes r ON r.household_id = p.household_id AND r.id = p.recipe_id AND r.deleted_at = ''
		WHERE p.household_id = ? AND p.day = ?
		ORDER BY p.position, p.id`, household, Anytime)
	if err != nil {
		return nil, err
	}
	return scanItems(rows)
}

// ClearAnytime removes every meal planned without a date.
func (s *Store) ClearAnytime(ctx context.Context, household int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM meal_plan WHERE household_id = ? AND day = ?`, household, Anytime)
	return err
}

// scanItems reads and closes rows. It returns an empty list, never nil.
func scanItems(rows *sql.Rows) ([]Item, error) {
	defer rows.Close()
	items := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Day, &it.RecipeID, &it.Title, &it.Servings, &it.AI, &it.Scale, &it.Photo); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// Add puts a recipe on a day (or Anytime) at position (or at the end when position is
// past the end or negative) and returns the new item's id.
func (s *Store) Add(ctx context.Context, household int64, day string, recipeID int64, scale float64, position int) (int64, error) {
	if err := checkDay(day); err != nil {
		return 0, err
	}
	if err := checkScale(scale); err != nil {
		return 0, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var ok bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM recipes WHERE household_id = ? AND id = ? AND deleted_at = '')`, household, recipeID).Scan(&ok); err != nil {
		return 0, err
	}
	if !ok {
		return 0, ErrRecipeNotFound
	}
	ids, err := dayIDs(ctx, tx, household, day)
	if err != nil {
		return 0, err
	}
	if err := makeRoom(ctx, tx, household, day, len(ids)); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO meal_plan (household_id, day, position, recipe_id, scale, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, household, day, len(ids), recipeID, scale, s.now().UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := place(ctx, tx, household, day, insertAt(ids, id, position)); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// Move puts an item on another day (or Anytime, or the same one) at position.
func (s *Store) Move(ctx context.Context, household, id int64, day string, position int) error {
	if err := checkDay(day); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var from string
	err = tx.QueryRowContext(ctx, `SELECT day FROM meal_plan WHERE household_id = ? AND id = ?`, household, id).Scan(&from)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	ids, err := dayIDs(ctx, tx, household, day)
	if err != nil {
		return err
	}
	ids = without(ids, id)
	if from != day {
		if err := makeRoom(ctx, tx, household, day, len(ids)); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE meal_plan SET day = ? WHERE household_id = ? AND id = ?`, day, household, id); err != nil {
		return err
	}
	if err := place(ctx, tx, household, day, insertAt(ids, id, position)); err != nil {
		return err
	}
	if from != day {
		rest, err := dayIDs(ctx, tx, household, from)
		if err != nil {
			return err
		}
		if err := place(ctx, tx, household, from, rest); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SetScale changes how much of a planned recipe to make.
func (s *Store) SetScale(ctx context.Context, household, id int64, scale float64) error {
	if err := checkScale(scale); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE meal_plan SET scale = ? WHERE household_id = ? AND id = ?`, scale, household, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Remove takes an item off the board.
func (s *Store) Remove(ctx context.Context, household, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM meal_plan WHERE household_id = ? AND id = ?`, household, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Get returns one item.
func (s *Store) Get(ctx context.Context, household, id int64) (Item, error) {
	var it Item
	err := s.db.QueryRowContext(ctx, `SELECT p.id, p.day, p.recipe_id, r.title, r.servings, `+recipes.UsedAI+`, p.scale, `+recipes.PhotoColumn+`
		FROM meal_plan p JOIN recipes r ON r.household_id = p.household_id AND r.id = p.recipe_id AND r.deleted_at = ''
		WHERE p.household_id = ? AND p.id = ?`, household, id).
		Scan(&it.ID, &it.Day, &it.RecipeID, &it.Title, &it.Servings, &it.AI, &it.Scale, &it.Photo)
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	return it, err
}

// makeRoom checks that a day already holding n meals can take one more.
func makeRoom(ctx context.Context, tx *sql.Tx, household int64, day string, n int) error {
	if day != Anytime {
		if n >= MaxPerDay {
			return ErrDayFull
		}
		return nil
	}
	if n >= MaxAnytime {
		return ErrAnytimeFull
	}
	if n > 0 {
		return nil
	}
	// The first anytime meal starts a new shopping trip. This list has no
	// date to tell it from the last one, so without this, an onion ticked
	// off last month would look already bought.
	_, err := tx.ExecContext(ctx, `DELETE FROM grocery_checks WHERE household_id = ? AND list_key = ?`, household, grocery.PlanList(Anytime))
	return err
}

// dayIDs returns the item ids on a day, in order. Like everywhere on the
// board, recipes in the trash are left out.
func dayIDs(ctx context.Context, tx *sql.Tx, household int64, day string) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT p.id FROM meal_plan p JOIN recipes r ON r.household_id = p.household_id AND r.id = p.recipe_id AND r.deleted_at = ''
		WHERE p.household_id = ? AND p.day = ? ORDER BY p.position, p.id`, household, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// place numbers a day's items 0, 1, 2… in the given order.
func place(ctx context.Context, tx *sql.Tx, household int64, day string, ids []int64) error {
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE meal_plan SET position = ? WHERE household_id = ? AND day = ? AND id = ?`,
			i, household, day, id); err != nil {
			return err
		}
	}
	return nil
}

func without(ids []int64, id int64) []int64 {
	out := ids[:0:0]
	for _, x := range ids {
		if x != id {
			out = append(out, x)
		}
	}
	return out
}

// insertAt puts id at position in ids (which must not hold it yet);
// a position out of range means the end.
func insertAt(ids []int64, id int64, position int) []int64 {
	ids = without(ids, id)
	if position < 0 || position > len(ids) {
		position = len(ids)
	}
	out := make([]int64, 0, len(ids)+1)
	out = append(out, ids[:position]...)
	out = append(out, id)
	return append(out, ids[position:]...)
}
