package tracker

import "sort"

type Mode string

const (
	ModeManual Mode = "manual"
	ModeAuto   Mode = "auto"
)

func (m Mode) Valid() bool { return m == ModeManual || m == ModeAuto }

// State is the streak-relevant part of a user's tracking of a habit.
//
// Streaks count completed days with today pending:
//   - auto:   current = today - StreakStart
//   - manual: current = LastLog - StreakStart + 1, provided LastLog is today or yesterday
type State struct {
	Mode        Mode
	StreakStart *Day
	LastLog     *Day // manual only
	Best        int
}

func dayPtr(d Day) *Day { return &d }

// Current returns the live streak length on the given day.
func (s State) Current(today Day) int {
	if s.StreakStart == nil {
		return 0
	}
	switch s.Mode {
	case ModeAuto:
		if n := int(today - *s.StreakStart); n > 0 {
			return n
		}
		return 0
	case ModeManual:
		if s.LastLog == nil || *s.LastLog < today-1 {
			return 0
		}
		if n := int(*s.LastLog-*s.StreakStart) + 1; n > 0 {
			return n
		}
	}
	return 0
}

// BestEver is the best streak including the one in progress.
func (s State) BestEver(today Day) int { return max(s.Best, s.Current(today)) }

// LoggedOn reports whether a manual tracker has logged on the given day.
func (s State) LoggedOn(d Day) bool { return s.LastLog != nil && *s.LastLog == d }

// LogResult describes what a manual log did.
type LogResult struct {
	State State
	// MissedFrom is set when the previous streak had lapsed: the first day that was missed.
	MissedFrom *Day
	// BrokenLength is the length of the lapsed streak when MissedFrom is set.
	BrokenLength int
}

// ApplyLog performs a manual daily log. The caller must check the user hasn't already
// logged today and hasn't relapsed today.
func ApplyLog(s State, today Day) LogResult {
	res := LogResult{}
	if s.LastLog != nil && *s.LastLog == today-1 && s.StreakStart != nil {
		s.LastLog = dayPtr(today)
	} else {
		if s.LastLog != nil && s.StreakStart != nil {
			res.BrokenLength = int(*s.LastLog-*s.StreakStart) + 1
			res.MissedFrom = dayPtr(*s.LastLog + 1)
			s.Best = max(s.Best, res.BrokenLength)
		}
		s.StreakStart = dayPtr(today)
		s.LastLog = dayPtr(today)
	}
	s.Best = max(s.Best, s.Current(today))
	res.State = s
	return res
}

// ApplyRelapse burns the current streak. Returns the new state and the burned length.
func ApplyRelapse(s State, today Day) (State, int) {
	burned := s.Current(today)
	s.Best = max(s.Best, burned)
	switch s.Mode {
	case ModeAuto:
		s.StreakStart = dayPtr(today)
		s.LastLog = nil
	default:
		s.StreakStart = nil
		s.LastLog = nil
	}
	return s, burned
}

// ApplyModeSwitch moves a tracking to a new mode, preserving its current streak.
// loggedToday must be true if the tracking has a manual log event dated today
// (it closes the manual→auto→manual double-log loophole).
func ApplyModeSwitch(s State, to Mode, today Day, loggedToday bool) State {
	cur := s.Current(today)
	s.Best = max(s.Best, cur)
	s.Mode = to
	switch to {
	case ModeAuto:
		s.StreakStart = dayPtr(today - Day(cur))
		s.LastLog = nil
	case ModeManual:
		switch {
		case cur >= 1 && loggedToday:
			s.LastLog = dayPtr(today)
			s.StreakStart = dayPtr(today - Day(cur-1))
		case cur >= 1:
			s.LastLog = dayPtr(today - 1)
			s.StreakStart = dayPtr(today - 1 - Day(cur-1))
		default:
			s.LastLog = nil
			s.StreakStart = nil
		}
	}
	return s
}

// ApplyAdjust sets the streak to n completed days as of yesterday (today pending).
// If best is non-nil it overrides the best streak (allowing corrections downward);
// otherwise best becomes max(best, n).
func ApplyAdjust(s State, n int, today Day, best *int) State {
	switch s.Mode {
	case ModeAuto:
		s.StreakStart = dayPtr(today - Day(n))
		s.LastLog = nil
	default:
		if n == 0 {
			s.StreakStart, s.LastLog = nil, nil
		} else {
			s.LastLog = dayPtr(today - 1)
			s.StreakStart = dayPtr(today - Day(n))
		}
	}
	if best != nil {
		s.Best = *best
	} else {
		s.Best = max(s.Best, n)
	}
	return s
}

// FreshState is the state of a brand-new (or re-adopted) tracking.
func FreshState(mode Mode, today Day, best int) State {
	s := State{Mode: mode, Best: best}
	if mode == ModeAuto {
		s.StreakStart = dayPtr(today)
	}
	return s
}

type Rank struct {
	Days int
	Name string
}

// RankFor returns the highest rank whose threshold the streak has reached, or "" if none.
func RankFor(ranks []Rank, streak int) string {
	sorted := append([]Rank(nil), ranks...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Days < sorted[j].Days })
	name := ""
	for _, r := range sorted {
		if streak >= r.Days {
			name = r.Name
		}
	}
	return name
}
