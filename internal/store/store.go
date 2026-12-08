// Package store persists habits, ranks, trackings and history events in SQLite.
package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"goonwatch-reborn/internal/tracker"

	_ "modernc.org/sqlite"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("already exists")
)

//go:embed migrations/*.sql
var migrations embed.FS

type dbtx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type Store struct {
	db *sql.DB
	q  dbtx
}

// Open opens (creating if needed) the SQLite database at path and applies migrations.
// Use ":memory:" for tests.
func Open(ctx context.Context, path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// One connection: SQLite has a single writer anyway, and it keeps :memory: databases coherent.
	db.SetMaxOpenConns(1)
	s := &Store{db: db, q: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL)`); err != nil {
		return err
	}
	var current int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_version`).Scan(&current); err != nil {
		return err
	}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)
	for i, f := range files {
		version := i + 1
		if version <= current {
			continue
		}
		body, err := migrations.ReadFile(f)
		if err != nil {
			return err
		}
		err = s.InTx(ctx, func(tx *Store) error {
			if _, err := tx.q.ExecContext(ctx, string(body)); err != nil {
				return fmt.Errorf("migration %s: %w", f, err)
			}
			_, err := tx.q.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (?)`, version)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// InTx runs fn inside a transaction, committing if it returns nil.
func (s *Store) InTx(ctx context.Context, fn func(tx *Store) error) error {
	if _, ok := s.q.(*sql.Tx); ok {
		return fn(s) // already in a transaction
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&Store{db: s.db, q: tx}); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// ---- habits ----

type Habit struct {
	ID          int64
	GuildID     string
	Name        string
	Description string
	CreatorID   string
	CreatedAt   time.Time
}

func NameKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

func isUnique(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}

func (s *Store) CreateHabit(ctx context.Context, h Habit) (Habit, error) {
	res, err := s.q.ExecContext(ctx,
		`INSERT INTO habits (guild_id, name, name_key, description, creator_id, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		h.GuildID, h.Name, NameKey(h.Name), h.Description, h.CreatorID, h.CreatedAt.Unix())
	if isUnique(err) {
		return h, ErrDuplicate
	}
	if err != nil {
		return h, err
	}
	h.ID, err = res.LastInsertId()
	return h, err
}

const habitCols = `id, guild_id, name, description, creator_id, created_at`

func scanHabit(row interface{ Scan(...any) error }) (Habit, error) {
	var h Habit
	var created int64
	err := row.Scan(&h.ID, &h.GuildID, &h.Name, &h.Description, &h.CreatorID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return h, ErrNotFound
	}
	h.CreatedAt = time.Unix(created, 0).UTC()
	return h, err
}

func (s *Store) HabitByName(ctx context.Context, guildID, name string) (Habit, error) {
	return scanHabit(s.q.QueryRowContext(ctx,
		`SELECT `+habitCols+` FROM habits WHERE guild_id = ? AND name_key = ?`, guildID, NameKey(name)))
}

func (s *Store) HabitByID(ctx context.Context, id int64) (Habit, error) {
	return scanHabit(s.q.QueryRowContext(ctx, `SELECT `+habitCols+` FROM habits WHERE id = ?`, id))
}

type HabitSummary struct {
	Habit
	Trackers int
}

// ListHabits returns the guild's habits with their active tracker counts, most-tracked first.
func (s *Store) ListHabits(ctx context.Context, guildID string) ([]HabitSummary, error) {
	rows, err := s.q.QueryContext(ctx, `
		SELECT h.id, h.guild_id, h.name, h.description, h.creator_id, h.created_at,
		       (SELECT COUNT(*) FROM trackings t WHERE t.habit_id = h.id AND t.active = 1)
		FROM habits h WHERE h.guild_id = ?
		ORDER BY 7 DESC, h.name_key`, guildID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HabitSummary
	for rows.Next() {
		var hs HabitSummary
		var created int64
		if err := rows.Scan(&hs.ID, &hs.GuildID, &hs.Name, &hs.Description, &hs.CreatorID, &created, &hs.Trackers); err != nil {
			return nil, err
		}
		hs.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, hs)
	}
	return out, rows.Err()
}

// SearchHabitNames returns up to limit habit names in the guild containing query (case-insensitive).
func (s *Store) SearchHabitNames(ctx context.Context, guildID, query string, limit int) ([]string, error) {
	q := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(NameKey(query)) + "%"
	rows, err := s.q.QueryContext(ctx,
		`SELECT name FROM habits WHERE guild_id = ? AND name_key LIKE ? ESCAPE '\' ORDER BY name_key LIMIT ?`,
		guildID, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) UpdateHabit(ctx context.Context, h Habit) error {
	_, err := s.q.ExecContext(ctx,
		`UPDATE habits SET name = ?, name_key = ?, description = ?, creator_id = ? WHERE id = ?`,
		h.Name, NameKey(h.Name), h.Description, h.CreatorID, h.ID)
	if isUnique(err) {
		return ErrDuplicate
	}
	return err
}

func (s *Store) DeleteHabit(ctx context.Context, id int64) error {
	_, err := s.q.ExecContext(ctx, `DELETE FROM habits WHERE id = ?`, id)
	return err
}

// ---- ranks ----

func (s *Store) Ranks(ctx context.Context, habitID int64) ([]tracker.Rank, error) {
	rows, err := s.q.QueryContext(ctx, `SELECT days, name FROM ranks WHERE habit_id = ? ORDER BY days`, habitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []tracker.Rank
	for rows.Next() {
		var r tracker.Rank
		if err := rows.Scan(&r.Days, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpsertRank sets the rank name at a day threshold, replacing any existing name there.
func (s *Store) UpsertRank(ctx context.Context, habitID int64, r tracker.Rank) error {
	_, err := s.q.ExecContext(ctx,
		`INSERT INTO ranks (habit_id, days, name) VALUES (?, ?, ?)
		 ON CONFLICT (habit_id, days) DO UPDATE SET name = excluded.name`, habitID, r.Days, r.Name)
	return err
}

// DeleteRank removes the rank at a threshold; ErrNotFound if there was none.
func (s *Store) DeleteRank(ctx context.Context, habitID int64, days int) error {
	res, err := s.q.ExecContext(ctx, `DELETE FROM ranks WHERE habit_id = ? AND days = ?`, habitID, days)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- trackings ----

type Tracking struct {
	ID        int64
	HabitID   int64
	UserID    string
	State     tracker.State
	AdoptedAt time.Time
	Active    bool
}

func dayOrNil(d *tracker.Day) any {
	if d == nil {
		return nil
	}
	return int64(*d)
}

func dayFromNull(n sql.NullInt64) *tracker.Day {
	if !n.Valid {
		return nil
	}
	d := tracker.Day(n.Int64)
	return &d
}

const trackingCols = `id, habit_id, user_id, mode, streak_start, last_log, best_streak, adopted_at, active`

func scanTracking(row interface{ Scan(...any) error }) (Tracking, error) {
	var t Tracking
	var mode string
	var start, last sql.NullInt64
	var adopted int64
	err := row.Scan(&t.ID, &t.HabitID, &t.UserID, &mode, &start, &last, &t.State.Best, &adopted, &t.Active)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	t.State.Mode = tracker.Mode(mode)
	t.State.StreakStart = dayFromNull(start)
	t.State.LastLog = dayFromNull(last)
	t.AdoptedAt = time.Unix(adopted, 0).UTC()
	return t, err
}

// Tracking returns a user's tracking of a habit, active or not.
func (s *Store) Tracking(ctx context.Context, habitID int64, userID string) (Tracking, error) {
	return scanTracking(s.q.QueryRowContext(ctx,
		`SELECT `+trackingCols+` FROM trackings WHERE habit_id = ? AND user_id = ?`, habitID, userID))
}

func (s *Store) InsertTracking(ctx context.Context, t Tracking) (Tracking, error) {
	res, err := s.q.ExecContext(ctx,
		`INSERT INTO trackings (habit_id, user_id, mode, streak_start, last_log, best_streak, adopted_at, active)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		t.HabitID, t.UserID, string(t.State.Mode), dayOrNil(t.State.StreakStart), dayOrNil(t.State.LastLog),
		t.State.Best, t.AdoptedAt.Unix(), t.Active)
	if isUnique(err) {
		return t, ErrDuplicate
	}
	if err != nil {
		return t, err
	}
	t.ID, err = res.LastInsertId()
	return t, err
}

func (s *Store) UpdateTracking(ctx context.Context, t Tracking) error {
	_, err := s.q.ExecContext(ctx,
		`UPDATE trackings SET mode = ?, streak_start = ?, last_log = ?, best_streak = ?, adopted_at = ?, active = ? WHERE id = ?`,
		string(t.State.Mode), dayOrNil(t.State.StreakStart), dayOrNil(t.State.LastLog), t.State.Best,
		t.AdoptedAt.Unix(), t.Active, t.ID)
	return err
}

// ActiveTrackings lists everyone actively tracking a habit.
func (s *Store) ActiveTrackings(ctx context.Context, habitID int64) ([]Tracking, error) {
	return s.trackings(ctx, `SELECT `+trackingCols+` FROM trackings WHERE habit_id = ? AND active = 1`, habitID)
}

type UserTracking struct {
	Tracking
	Habit Habit
}

// UserTrackings lists a user's active trackings within a guild.
func (s *Store) UserTrackings(ctx context.Context, guildID, userID string) ([]UserTracking, error) {
	rows, err := s.q.QueryContext(ctx, `
		SELECT t.id, t.habit_id, t.user_id, t.mode, t.streak_start, t.last_log, t.best_streak, t.adopted_at, t.active,
		       h.id, h.guild_id, h.name, h.description, h.creator_id, h.created_at
		FROM trackings t JOIN habits h ON h.id = t.habit_id
		WHERE h.guild_id = ? AND t.user_id = ? AND t.active = 1
		ORDER BY h.name_key`, guildID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UserTracking
	for rows.Next() {
		var ut UserTracking
		var mode string
		var start, last sql.NullInt64
		var adopted, created int64
		h := &ut.Habit
		if err := rows.Scan(&ut.ID, &ut.HabitID, &ut.UserID, &mode, &start, &last, &ut.State.Best, &adopted, &ut.Active,
			&h.ID, &h.GuildID, &h.Name, &h.Description, &h.CreatorID, &created); err != nil {
			return nil, err
		}
		ut.State.Mode = tracker.Mode(mode)
		ut.State.StreakStart = dayFromNull(start)
		ut.State.LastLog = dayFromNull(last)
		ut.AdoptedAt = time.Unix(adopted, 0).UTC()
		h.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, ut)
	}
	return out, rows.Err()
}

func (s *Store) trackings(ctx context.Context, query string, args ...any) ([]Tracking, error) {
	rows, err := s.q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tracking
	for rows.Next() {
		t, err := scanTracking(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- events ----

type EventType string

const (
	EventAdopt      EventType = "adopt"
	EventLeave      EventType = "leave"
	EventLog        EventType = "log"
	EventRelapse    EventType = "relapse"
	EventMissed     EventType = "missed"
	EventAdjust     EventType = "adjust"
	EventModeChange EventType = "mode_change"
)

type Event struct {
	ID         int64
	TrackingID int64
	UserID     string // filled on reads
	Type       EventType
	Day        tracker.Day
	Note       string
	ActorID    string
	Before     string // JSON, optional
	After      string // JSON, optional
	CreatedAt  time.Time
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) AddEvent(ctx context.Context, e Event) error {
	_, err := s.q.ExecContext(ctx,
		`INSERT INTO events (tracking_id, type, day, note, actor_id, before, after, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		e.TrackingID, string(e.Type), int64(e.Day), e.Note, e.ActorID, nullStr(e.Before), nullStr(e.After), e.CreatedAt.Unix())
	return err
}

// HasEvent reports whether the tracking has an event of the given type on the given day.
func (s *Store) HasEvent(ctx context.Context, trackingID int64, typ EventType, day tracker.Day) (bool, error) {
	var n int
	err := s.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM events WHERE tracking_id = ? AND type = ? AND day = ?`, trackingID, string(typ), int64(day)).Scan(&n)
	return n > 0, err
}

// HabitEvents returns the newest events for a habit, optionally for one user ("" = everyone).
func (s *Store) HabitEvents(ctx context.Context, habitID int64, userID string, limit int) ([]Event, error) {
	rows, err := s.q.QueryContext(ctx, `
		SELECT e.id, e.tracking_id, t.user_id, e.type, e.day, e.note, e.actor_id,
		       COALESCE(e.before, ''), COALESCE(e.after, ''), e.created_at
		FROM events e JOIN trackings t ON t.id = e.tracking_id
		WHERE t.habit_id = ? AND (? = '' OR t.user_id = ?)
		ORDER BY e.id DESC LIMIT ?`, habitID, userID, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var typ string
		var day, created int64
		if err := rows.Scan(&e.ID, &e.TrackingID, &e.UserID, &typ, &day, &e.Note, &e.ActorID, &e.Before, &e.After, &created); err != nil {
			return nil, err
		}
		e.Type = EventType(typ)
		e.Day = tracker.Day(day)
		e.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}
