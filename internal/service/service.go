// Package service implements goonwatch's use cases: it applies the streak rules from
// package tracker, enforces permissions, and persists through package store.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"goonwatch-reborn/internal/store"
	"goonwatch-reborn/internal/tracker"
)

// UserError is a problem caused by the user's input; its message is safe to show them.
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

func userErr(format string, args ...any) error { return &UserError{Msg: fmt.Sprintf(format, args...)} }

// IsUserError reports whether err should be shown to the user verbatim.
func IsUserError(err error) bool {
	var ue *UserError
	return errors.As(err, &ue)
}

type Options struct {
	MaxRanksPerHabit int
	LeaderboardSize  int
	HistorySize      int
	// AllowSelfBackdate lets members set their own streak start date (/habit since, /habit adopt start:).
	AllowSelfBackdate bool
}

type Service struct {
	st    *store.Store
	clock tracker.Clock
	opts  Options
	mu    sync.Mutex // serializes writes; read-modify-write sequences stay consistent
}

func New(st *store.Store, clock tracker.Clock, opts Options) *Service {
	return &Service{st: st, clock: clock, opts: opts}
}

// Actor identifies who is invoking a command.
type Actor struct {
	GuildID string
	UserID  string
	IsMod   bool
}

const (
	maxNameLen = 50
	maxDescLen = 300
	maxNoteLen = 300
	maxRankLen = 40
	maxDays    = 36500
)

func cleanText(field, s string, maxLen int, required bool) (string, error) {
	s = strings.TrimSpace(s)
	if required && s == "" {
		return "", userErr("%s can't be empty.", field)
	}
	if utf8.RuneCountInString(s) > maxLen {
		return "", userErr("%s must be at most %d characters.", field, maxLen)
	}
	return s, nil
}

func (s *Service) habit(ctx context.Context, q *store.Store, guildID, name string) (store.Habit, error) {
	h, err := q.HabitByName(ctx, guildID, name)
	if errors.Is(err, store.ErrNotFound) {
		return h, userErr("There's no habit called **%s** on this server.", strings.TrimSpace(name))
	}
	return h, err
}

func (s *Service) activeTracking(ctx context.Context, q *store.Store, h store.Habit, userID string, self bool) (store.Tracking, error) {
	t, err := q.Tracking(ctx, h.ID, userID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !t.Active) {
		if self {
			return t, userErr("You're not tracking **%s**. Use `/habit adopt` first.", h.Name)
		}
		return t, userErr("<@%s> isn't tracking **%s**.", userID, h.Name)
	}
	return t, err
}

func (s *Service) write(ctx context.Context, fn func(q *store.Store) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.InTx(ctx, fn)
}

// ---- habits ----

func (s *Service) CreateHabit(ctx context.Context, a Actor, name, desc string) (store.Habit, error) {
	name, err := cleanText("Habit name", name, maxNameLen, true)
	if err != nil {
		return store.Habit{}, err
	}
	desc, err = cleanText("Description", desc, maxDescLen, false)
	if err != nil {
		return store.Habit{}, err
	}
	var h store.Habit
	err = s.write(ctx, func(q *store.Store) error {
		var err error
		h, err = q.CreateHabit(ctx, store.Habit{GuildID: a.GuildID, Name: name, Description: desc, CreatorID: a.UserID, CreatedAt: s.clock()})
		if errors.Is(err, store.ErrDuplicate) {
			return userErr("A habit called **%s** already exists.", name)
		}
		return err
	})
	return h, err
}

func (s *Service) canManage(a Actor, h store.Habit) bool { return a.IsMod || h.CreatorID == a.UserID }

func (s *Service) EditHabit(ctx context.Context, a Actor, habitName string, newName, newDesc *string) (store.Habit, error) {
	var h store.Habit
	err := s.write(ctx, func(q *store.Store) error {
		var err error
		if h, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		if !s.canManage(a, h) {
			return userErr("Only the habit's creator or a moderator can edit it.")
		}
		if newName == nil && newDesc == nil {
			return userErr("Give a new name or description.")
		}
		if newName != nil {
			if h.Name, err = cleanText("Habit name", *newName, maxNameLen, true); err != nil {
				return err
			}
		}
		if newDesc != nil {
			if h.Description, err = cleanText("Description", *newDesc, maxDescLen, false); err != nil {
				return err
			}
		}
		err = q.UpdateHabit(ctx, h)
		if errors.Is(err, store.ErrDuplicate) {
			return userErr("A habit called **%s** already exists.", h.Name)
		}
		return err
	})
	return h, err
}

// CheckDelete verifies the actor may delete the habit, without deleting it (used before asking to confirm).
func (s *Service) CheckDelete(ctx context.Context, a Actor, habitName string) (store.Habit, error) {
	h, err := s.habit(ctx, s.st, a.GuildID, habitName)
	if err != nil {
		return h, err
	}
	if !s.canManage(a, h) {
		return h, userErr("Only the habit's creator or a moderator can delete it.")
	}
	return h, nil
}

// DeleteHabit deletes a habit by ID (from a confirmation button), re-checking permission.
func (s *Service) DeleteHabit(ctx context.Context, a Actor, habitID int64) (store.Habit, error) {
	var h store.Habit
	err := s.write(ctx, func(q *store.Store) error {
		var err error
		h, err = q.HabitByID(ctx, habitID)
		if errors.Is(err, store.ErrNotFound) || (err == nil && h.GuildID != a.GuildID) {
			return userErr("That habit no longer exists.")
		}
		if err != nil {
			return err
		}
		if !s.canManage(a, h) {
			return userErr("Only the habit's creator or a moderator can delete it.")
		}
		return q.DeleteHabit(ctx, h.ID)
	})
	return h, err
}

func (s *Service) TransferHabit(ctx context.Context, a Actor, habitName, newOwnerID string) (store.Habit, error) {
	if !a.IsMod {
		return store.Habit{}, userErr("Only moderators can transfer a habit.")
	}
	var h store.Habit
	err := s.write(ctx, func(q *store.Store) error {
		var err error
		if h, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		if h.CreatorID == newOwnerID {
			return userErr("<@%s> already owns **%s**.", newOwnerID, h.Name)
		}
		h.CreatorID = newOwnerID
		return q.UpdateHabit(ctx, h)
	})
	return h, err
}

type HabitInfo struct {
	Habit    store.Habit
	Ranks    []tracker.Rank
	Trackers int
}

func (s *Service) HabitInfo(ctx context.Context, guildID, habitName string) (HabitInfo, error) {
	var info HabitInfo
	h, err := s.habit(ctx, s.st, guildID, habitName)
	if err != nil {
		return info, err
	}
	info.Habit = h
	if info.Ranks, err = s.st.Ranks(ctx, h.ID); err != nil {
		return info, err
	}
	ts, err := s.st.ActiveTrackings(ctx, h.ID)
	info.Trackers = len(ts)
	return info, err
}

func (s *Service) ListHabits(ctx context.Context, guildID string) ([]store.HabitSummary, error) {
	return s.st.ListHabits(ctx, guildID)
}

func (s *Service) SearchHabits(ctx context.Context, guildID, query string) ([]string, error) {
	return s.st.SearchHabitNames(ctx, guildID, query, 25)
}

// ---- tracking ----

type AdoptResult struct {
	Habit store.Habit
	// Current is the streak after adopting (non-zero only when backdated).
	Current int
	// Since is the backdated start date, if one was given.
	Since *tracker.Day
}

// Adopt starts tracking a habit. If start (YYYY-MM-DD) is given, the streak is backdated
// so that every day since then counts.
func (s *Service) Adopt(ctx context.Context, a Actor, habitName string, mode tracker.Mode, start *string) (AdoptResult, error) {
	var res AdoptResult
	if !mode.Valid() {
		return res, userErr("Mode must be manual or auto.")
	}
	today := s.clock.Today()
	if start != nil && strings.TrimSpace(*start) != "" {
		if !s.opts.AllowSelfBackdate {
			return res, userErr("Setting your own start date is turned off on this server. Ask a moderator to use `/streak set`.")
		}
		d, err := s.parseStart(*start, today)
		if err != nil {
			return res, err
		}
		res.Since = &d
	}
	err := s.write(ctx, func(q *store.Store) error {
		var err error
		if res.Habit, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		h := res.Habit
		t, err := q.Tracking(ctx, h.ID, a.UserID)
		switch {
		case err == nil && t.Active:
			return userErr("You're already tracking **%s** (%s mode).", h.Name, t.State.Mode)
		case err == nil: // re-adopting after leaving: keep history and best, fresh streak
			t.State = tracker.FreshState(mode, today, t.State.Best)
			t.Active = true
			t.AdoptedAt = s.clock()
			err = q.UpdateTracking(ctx, t)
		case errors.Is(err, store.ErrNotFound):
			t, err = q.InsertTracking(ctx, store.Tracking{
				HabitID: h.ID, UserID: a.UserID, State: tracker.FreshState(mode, today, 0), AdoptedAt: s.clock(), Active: true,
			})
		}
		if err != nil {
			return err
		}
		if err := s.event(ctx, q, t.ID, store.EventAdopt, today, string(mode)+" mode", a.UserID); err != nil {
			return err
		}
		if res.Since != nil {
			n := int(today - *res.Since)
			if err := s.applyAdjust(ctx, q, &t, n, nil, today, a.UserID, fmt.Sprintf("start date set to %s (%d days)", *res.Since, n)); err != nil {
				return err
			}
			res.Current = t.State.Current(today)
		}
		return nil
	})
	return res, err
}

// SetStartDate backdates (or moves) the actor's own streak start date for a habit
// they track, so every day since that date counts.
func (s *Service) SetStartDate(ctx context.Context, a Actor, habitName, start string) (AdjustResult, error) {
	var res AdjustResult
	if !s.opts.AllowSelfBackdate {
		return res, userErr("Setting your own start date is turned off on this server. Ask a moderator to use `/streak set`.")
	}
	today := s.clock.Today()
	d, err := s.parseStart(start, today)
	if err != nil {
		return res, err
	}
	n := int(today - d)
	err = s.write(ctx, func(q *store.Store) error {
		var err error
		if res.Habit, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		t, err := s.activeTracking(ctx, q, res.Habit, a.UserID, true)
		if err != nil {
			return err
		}
		if err := s.applyAdjust(ctx, q, &t, n, nil, today, a.UserID, fmt.Sprintf("start date set to %s (%d days)", d, n)); err != nil {
			return err
		}
		res.Current, res.Best = t.State.Current(today), t.State.Best
		return nil
	})
	return res, err
}

func (s *Service) parseStart(start string, today tracker.Day) (tracker.Day, error) {
	d, err := tracker.ParseDay(strings.TrimSpace(start))
	if err != nil {
		return 0, userErr("Start must be a date like 2026-07-01 (YYYY-MM-DD).")
	}
	if d > today {
		return 0, userErr("Start date can't be in the future.")
	}
	if int(today-d) > maxDays {
		return 0, userErr("Start date is too far in the past.")
	}
	return d, nil
}

// applyAdjust sets a tracking's streak to n completed days, saves it, and records an
// adjust event with before/after snapshots.
func (s *Service) applyAdjust(ctx context.Context, q *store.Store, t *store.Tracking, n int, best *int, today tracker.Day, actorID, note string) error {
	before := snap(t.State, today)
	t.State = tracker.ApplyAdjust(t.State, n, today, best)
	if err := q.UpdateTracking(ctx, *t); err != nil {
		return err
	}
	return q.AddEvent(ctx, store.Event{
		TrackingID: t.ID, Type: store.EventAdjust, Day: today, Note: note, ActorID: actorID,
		Before: before, After: snap(t.State, today), CreatedAt: s.clock(),
	})
}

func (s *Service) Leave(ctx context.Context, a Actor, habitName string) (store.Habit, error) {
	today := s.clock.Today()
	var h store.Habit
	err := s.write(ctx, func(q *store.Store) error {
		var err error
		if h, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		t, err := s.activeTracking(ctx, q, h, a.UserID, true)
		if err != nil {
			return err
		}
		cur := t.State.Current(today)
		t.State.Best = max(t.State.Best, cur)
		t.Active = false
		if err := q.UpdateTracking(ctx, t); err != nil {
			return err
		}
		return s.event(ctx, q, t.ID, store.EventLeave, today, fmt.Sprintf("left at %d days", cur), a.UserID)
	})
	return h, err
}

type ModeResult struct {
	Habit   store.Habit
	Current int
}

func (s *Service) SwitchMode(ctx context.Context, a Actor, habitName string, mode tracker.Mode) (ModeResult, error) {
	if !mode.Valid() {
		return ModeResult{}, userErr("Mode must be manual or auto.")
	}
	today := s.clock.Today()
	var res ModeResult
	err := s.write(ctx, func(q *store.Store) error {
		var err error
		if res.Habit, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		t, err := s.activeTracking(ctx, q, res.Habit, a.UserID, true)
		if err != nil {
			return err
		}
		if t.State.Mode == mode {
			return userErr("You're already tracking **%s** in %s mode.", res.Habit.Name, mode)
		}
		loggedToday, err := q.HasEvent(ctx, t.ID, store.EventLog, today)
		if err != nil {
			return err
		}
		from := t.State.Mode
		t.State = tracker.ApplyModeSwitch(t.State, mode, today, loggedToday)
		res.Current = t.State.Current(today)
		if err := q.UpdateTracking(ctx, t); err != nil {
			return err
		}
		return s.event(ctx, q, t.ID, store.EventModeChange, today, fmt.Sprintf("%s → %s", from, mode), a.UserID)
	})
	return res, err
}

type LogResult struct {
	Habit store.Habit
	// Current is the streak after the action.
	Current int
	// Broken is the length of a lapsed manual streak that this log replaced (0 if none).
	Broken int
	// Burned is the streak length a relapse destroyed.
	Burned int
	Rank   string
}

func (s *Service) Log(ctx context.Context, a Actor, habitName, note string) (LogResult, error) {
	note, err := cleanText("Note", note, maxNoteLen, false)
	if err != nil {
		return LogResult{}, err
	}
	today := s.clock.Today()
	var res LogResult
	err = s.write(ctx, func(q *store.Store) error {
		var err error
		if res.Habit, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		t, err := s.activeTracking(ctx, q, res.Habit, a.UserID, true)
		if err != nil {
			return err
		}
		if t.State.Mode != tracker.ModeManual {
			return userErr("You track **%s** in auto mode, so it counts itself. Use `/relapse` if you slip.", res.Habit.Name)
		}
		if t.State.LoggedOn(today) {
			return userErr("You've already logged **%s** today. Come back tomorrow (UTC).", res.Habit.Name)
		}
		relapsed, err := q.HasEvent(ctx, t.ID, store.EventRelapse, today)
		if err != nil {
			return err
		}
		if relapsed {
			return userErr("You relapsed on **%s** today. Your new streak starts tomorrow (UTC).", res.Habit.Name)
		}
		r := tracker.ApplyLog(t.State, today)
		if r.MissedFrom != nil {
			res.Broken = r.BrokenLength
			if err := s.event(ctx, q, t.ID, store.EventMissed, *r.MissedFrom,
				fmt.Sprintf("streak of %d broken (missed day)", r.BrokenLength), a.UserID); err != nil {
				return err
			}
		}
		t.State = r.State
		res.Current = t.State.Current(today)
		if err := q.UpdateTracking(ctx, t); err != nil {
			return err
		}
		ranks, err := q.Ranks(ctx, res.Habit.ID)
		if err != nil {
			return err
		}
		res.Rank = tracker.RankFor(ranks, res.Current)
		return s.event(ctx, q, t.ID, store.EventLog, today, note, a.UserID)
	})
	return res, err
}

func (s *Service) Relapse(ctx context.Context, a Actor, habitName, note string) (LogResult, error) {
	note, err := cleanText("Note", note, maxNoteLen, false)
	if err != nil {
		return LogResult{}, err
	}
	today := s.clock.Today()
	var res LogResult
	err = s.write(ctx, func(q *store.Store) error {
		var err error
		if res.Habit, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		t, err := s.activeTracking(ctx, q, res.Habit, a.UserID, true)
		if err != nil {
			return err
		}
		t.State, res.Burned = tracker.ApplyRelapse(t.State, today)
		if err := q.UpdateTracking(ctx, t); err != nil {
			return err
		}
		msg := fmt.Sprintf("streak of %d burned", res.Burned)
		if note != "" {
			msg += " — " + note
		}
		return s.event(ctx, q, t.ID, store.EventRelapse, today, msg, a.UserID)
	})
	return res, err
}

// AdjustRequest is a moderator's streak override. Exactly one of Days or Start must be set.
type AdjustRequest struct {
	TargetID  string
	HabitName string
	Days      *int
	Start     *string // YYYY-MM-DD
	Best      *int
}

type AdjustResult struct {
	Habit   store.Habit
	Current int
	Best    int
}

type snapshot struct {
	Mode        tracker.Mode `json:"mode"`
	StreakStart string       `json:"streak_start,omitempty"`
	LastLog     string       `json:"last_log,omitempty"`
	Best        int          `json:"best"`
	Current     int          `json:"current"`
}

func snap(st tracker.State, today tracker.Day) string {
	sn := snapshot{Mode: st.Mode, Best: st.Best, Current: st.Current(today)}
	if st.StreakStart != nil {
		sn.StreakStart = st.StreakStart.String()
	}
	if st.LastLog != nil {
		sn.LastLog = st.LastLog.String()
	}
	b, _ := json.Marshal(sn)
	return string(b)
}

func (s *Service) Adjust(ctx context.Context, a Actor, req AdjustRequest) (AdjustResult, error) {
	if !a.IsMod {
		return AdjustResult{}, userErr("Only moderators can set streaks.")
	}
	today := s.clock.Today()
	if (req.Days == nil) == (req.Start == nil) {
		return AdjustResult{}, userErr("Give exactly one of `days` or `start`.")
	}
	var n int
	if req.Days != nil {
		n = *req.Days
	} else {
		d, err := s.parseStart(*req.Start, today)
		if err != nil {
			return AdjustResult{}, err
		}
		n = int(today - d)
	}
	if n < 0 || n > maxDays {
		return AdjustResult{}, userErr("Days must be between 0 and %d.", maxDays)
	}
	if req.Best != nil && (*req.Best < n || *req.Best > maxDays) {
		return AdjustResult{}, userErr("Best must be at least the new streak (%d) and at most %d.", n, maxDays)
	}
	var res AdjustResult
	err := s.write(ctx, func(q *store.Store) error {
		var err error
		if res.Habit, err = s.habit(ctx, q, a.GuildID, req.HabitName); err != nil {
			return err
		}
		t, err := s.activeTracking(ctx, q, res.Habit, req.TargetID, req.TargetID == a.UserID)
		if err != nil {
			return err
		}
		note := fmt.Sprintf("set to %d days", n)
		if req.Best != nil {
			note += fmt.Sprintf(", best set to %d", *req.Best)
		}
		if err := s.applyAdjust(ctx, q, &t, n, req.Best, today, a.UserID, note); err != nil {
			return err
		}
		res.Current, res.Best = t.State.Current(today), t.State.Best
		return nil
	})
	return res, err
}

func (s *Service) event(ctx context.Context, q *store.Store, trackingID int64, typ store.EventType, day tracker.Day, note, actor string) error {
	return q.AddEvent(ctx, store.Event{TrackingID: trackingID, Type: typ, Day: day, Note: note, ActorID: actor, CreatedAt: s.clock()})
}

// ---- ranks ----

func (s *Service) SetRank(ctx context.Context, a Actor, habitName string, days int, name string) (store.Habit, error) {
	name, err := cleanText("Rank name", name, maxRankLen, true)
	if err != nil {
		return store.Habit{}, err
	}
	if days < 1 || days > maxDays {
		return store.Habit{}, userErr("Days must be between 1 and %d.", maxDays)
	}
	var h store.Habit
	err = s.write(ctx, func(q *store.Store) error {
		var err error
		if h, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		if h.CreatorID != a.UserID {
			return userErr("Only the creator of **%s** can set its ranks.", h.Name)
		}
		ranks, err := q.Ranks(ctx, h.ID)
		if err != nil {
			return err
		}
		exists := false
		for _, r := range ranks {
			if r.Days == days {
				exists = true
			}
			if r.Days != days && strings.EqualFold(r.Name, name) {
				return userErr("**%s** already has a rank called **%s** (at %d days).", h.Name, r.Name, r.Days)
			}
		}
		if !exists && len(ranks) >= s.opts.MaxRanksPerHabit {
			return userErr("**%s** already has the maximum of %d ranks. Remove one first.", h.Name, s.opts.MaxRanksPerHabit)
		}
		return q.UpsertRank(ctx, h.ID, tracker.Rank{Days: days, Name: name})
	})
	return h, err
}

// DeleteRank removes the rank at a day threshold. Allowed for the habit's creator or a moderator.
func (s *Service) DeleteRank(ctx context.Context, a Actor, habitName string, days int) (store.Habit, error) {
	var h store.Habit
	err := s.write(ctx, func(q *store.Store) error {
		var err error
		if h, err = s.habit(ctx, q, a.GuildID, habitName); err != nil {
			return err
		}
		if !s.canManage(a, h) {
			return userErr("Only the creator of **%s** or a moderator can delete its ranks.", h.Name)
		}
		err = q.DeleteRank(ctx, h.ID, days)
		if errors.Is(err, store.ErrNotFound) {
			return userErr("**%s** has no rank at %d days.", h.Name, days)
		}
		return err
	})
	return h, err
}

// ---- views ----

type Standing struct {
	UserID  string
	Mode    tracker.Mode
	Current int
	Best    int
	Rank    string
}

type Leaderboard struct {
	Habit store.Habit
	Rows  []Standing // already truncated to LeaderboardSize
	Total int        // number of active trackers
}

func (s *Service) Leaderboard(ctx context.Context, guildID, habitName string) (Leaderboard, error) {
	var lb Leaderboard
	h, err := s.habit(ctx, s.st, guildID, habitName)
	if err != nil {
		return lb, err
	}
	lb.Habit = h
	ts, err := s.st.ActiveTrackings(ctx, h.ID)
	if err != nil {
		return lb, err
	}
	ranks, err := s.st.Ranks(ctx, h.ID)
	if err != nil {
		return lb, err
	}
	today := s.clock.Today()
	for _, t := range ts {
		cur := t.State.Current(today)
		lb.Rows = append(lb.Rows, Standing{
			UserID: t.UserID, Mode: t.State.Mode, Current: cur, Best: t.State.BestEver(today), Rank: tracker.RankFor(ranks, cur),
		})
	}
	sort.SliceStable(lb.Rows, func(i, j int) bool {
		a, b := lb.Rows[i], lb.Rows[j]
		if a.Current != b.Current {
			return a.Current > b.Current
		}
		if a.Best != b.Best {
			return a.Best > b.Best
		}
		return a.UserID < b.UserID
	})
	lb.Total = len(lb.Rows)
	if len(lb.Rows) > s.opts.LeaderboardSize {
		lb.Rows = lb.Rows[:s.opts.LeaderboardSize]
	}
	return lb, nil
}

type UserStreak struct {
	Habit store.Habit
	Standing
	LoggedToday bool
}

func (s *Service) UserStreaks(ctx context.Context, guildID, userID string) ([]UserStreak, error) {
	uts, err := s.st.UserTrackings(ctx, guildID, userID)
	if err != nil {
		return nil, err
	}
	today := s.clock.Today()
	out := make([]UserStreak, 0, len(uts))
	for _, ut := range uts {
		ranks, err := s.st.Ranks(ctx, ut.Habit.ID)
		if err != nil {
			return nil, err
		}
		cur := ut.State.Current(today)
		out = append(out, UserStreak{
			Habit: ut.Habit,
			Standing: Standing{
				UserID: userID, Mode: ut.State.Mode, Current: cur, Best: ut.State.BestEver(today), Rank: tracker.RankFor(ranks, cur),
			},
			LoggedToday: ut.State.LoggedOn(today),
		})
	}
	return out, nil
}

type History struct {
	Habit  store.Habit
	Events []store.Event
}

func (s *Service) History(ctx context.Context, guildID, habitName, userID string) (History, error) {
	var hist History
	h, err := s.habit(ctx, s.st, guildID, habitName)
	if err != nil {
		return hist, err
	}
	hist.Habit = h
	hist.Events, err = s.st.HabitEvents(ctx, h.ID, userID, s.opts.HistorySize)
	return hist, err
}

// Today exposes the service clock's current day (for display).
func (s *Service) Today() tracker.Day { return s.clock.Today() }
