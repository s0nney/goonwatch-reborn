package tracker

import (
	"testing"
	"time"
)

const d0 Day = 20000 // arbitrary "today" base

func TestDayRoundTrip(t *testing.T) {
	d, err := ParseDay("2026-12-07")
	if err != nil {
		t.Fatal(err)
	}
	if d.String() != "2026-12-07" {
		t.Fatalf("got %s", d)
	}
	late := time.Date(2026, 12, 7, 23, 59, 59, 0, time.FixedZone("x", -5*3600)) // 04:59 UTC on the 8th
	if DayOf(late) != d+1 {
		t.Fatalf("day boundary should be UTC")
	}
	if _, err := ParseDay("12/07/2026"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestAutoStreak(t *testing.T) {
	s := FreshState(ModeAuto, d0, 0)
	if got := s.Current(d0); got != 0 {
		t.Fatalf("adoption day: want 0, got %d", got)
	}
	if got := s.Current(d0 + 1); got != 1 {
		t.Fatalf("next day: want 1, got %d", got)
	}
	if got := s.Current(d0 + 30); got != 30 {
		t.Fatalf("want 30, got %d", got)
	}
	s, burned := ApplyRelapse(s, d0+30)
	if burned != 30 || s.Best != 30 {
		t.Fatalf("burned=%d best=%d", burned, s.Best)
	}
	if s.Current(d0+30) != 0 || s.Current(d0+31) != 1 {
		t.Fatal("new auto streak should restart from relapse day")
	}
}

func TestManualConsecutiveAndMiss(t *testing.T) {
	s := FreshState(ModeManual, d0, 0)
	if s.Current(d0) != 0 {
		t.Fatal("fresh manual should be 0")
	}
	for i := 0; i < 3; i++ {
		r := ApplyLog(s, d0+Day(i))
		if r.MissedFrom != nil {
			t.Fatalf("day %d: unexpected miss", i)
		}
		s = r.State
	}
	if got := s.Current(d0 + 2); got != 3 {
		t.Fatalf("want 3, got %d", got)
	}
	// Next day not yet logged: still alive (today pending).
	if got := s.Current(d0 + 3); got != 3 {
		t.Fatalf("pending day: want 3, got %d", got)
	}
	// Two days later without a log: broken.
	if got := s.Current(d0 + 4); got != 0 {
		t.Fatalf("broken: want 0, got %d", got)
	}
	r := ApplyLog(s, d0+5)
	if r.MissedFrom == nil || *r.MissedFrom != d0+3 || r.BrokenLength != 3 {
		t.Fatalf("miss not reported correctly: %+v", r)
	}
	if r.State.Current(d0+5) != 1 || r.State.Best != 3 {
		t.Fatalf("after restart: cur=%d best=%d", r.State.Current(d0+5), r.State.Best)
	}
}

func TestManualRelapse(t *testing.T) {
	s := ApplyLog(FreshState(ModeManual, d0, 0), d0).State
	s = ApplyLog(s, d0+1).State
	s, burned := ApplyRelapse(s, d0+2)
	if burned != 2 || s.Best != 2 || s.Current(d0+2) != 0 {
		t.Fatalf("burned=%d best=%d", burned, s.Best)
	}
	r := ApplyLog(s, d0+3)
	if r.MissedFrom != nil {
		t.Fatal("log after relapse must not report a missed day")
	}
	if r.State.Current(d0+3) != 1 {
		t.Fatal("should restart at 1")
	}
}

func TestModeSwitchPreservesStreak(t *testing.T) {
	// Manual, logged days 0..2, switch on day 2 (already logged).
	s := FreshState(ModeManual, d0, 0)
	for i := 0; i < 3; i++ {
		s = ApplyLog(s, d0+Day(i)).State
	}
	a := ApplyModeSwitch(s, ModeAuto, d0+2, true)
	if got := a.Current(d0 + 2); got != 3 {
		t.Fatalf("manual->auto: want 3, got %d", got)
	}
	// Loophole: switching straight back the same day must not allow another log.
	m := ApplyModeSwitch(a, ModeManual, d0+2, true)
	if got := m.Current(d0 + 2); got != 3 {
		t.Fatalf("auto->manual: want 3, got %d", got)
	}
	if !m.LoggedOn(d0 + 2) {
		t.Fatal("switch back same day must count today as logged")
	}
	// Switching back on a later day without a log today: today pending.
	m2 := ApplyModeSwitch(a, ModeManual, d0+5, false)
	if got := m2.Current(d0 + 5); got != 6 {
		t.Fatalf("auto grew to 6, manual should keep 6, got %d", got)
	}
	if m2.LoggedOn(d0 + 5) {
		t.Fatal("today should be pending")
	}
	if got := ApplyLog(m2, d0+5).State.Current(d0 + 5); got != 7 {
		t.Fatalf("log after switch: want 7, got %d", got)
	}
	// Auto at 0 -> manual: no streak.
	z := ApplyModeSwitch(FreshState(ModeAuto, d0, 0), ModeManual, d0, false)
	if z.StreakStart != nil || z.Current(d0) != 0 {
		t.Fatal("zero auto streak should become empty manual state")
	}
}

func TestAdjust(t *testing.T) {
	for _, mode := range []Mode{ModeAuto, ModeManual} {
		s := ApplyAdjust(FreshState(mode, d0, 0), 30, d0, nil)
		if got := s.Current(d0); got != 30 {
			t.Fatalf("%s: want 30, got %d", mode, got)
		}
		if s.Best != 30 {
			t.Fatalf("%s: best should rise to 30", mode)
		}
		lower := 12
		s = ApplyAdjust(s, 5, d0, &lower)
		if s.Current(d0) != 5 || s.Best != 12 {
			t.Fatalf("%s: cur=%d best=%d", mode, s.Current(d0), s.Best)
		}
		s = ApplyAdjust(s, 0, d0, nil)
		if s.Current(d0) != 0 || s.Best != 12 {
			t.Fatalf("%s: zero adjust cur=%d best=%d", mode, s.Current(d0), s.Best)
		}
	}
	// Manual adjust leaves today pending.
	m := ApplyAdjust(FreshState(ModeManual, d0, 0), 4, d0, nil)
	if m.LoggedOn(d0) {
		t.Fatal("today should be pending after manual adjust")
	}
	if ApplyLog(m, d0).State.Current(d0) != 5 {
		t.Fatal("log after adjust should extend")
	}
}

func TestRankFor(t *testing.T) {
	ranks := []Rank{{30, "Veteran"}, {5, "Noob"}, {10, "Regular"}}
	cases := map[int]string{0: "", 4: "", 5: "Noob", 9: "Noob", 10: "Regular", 29: "Regular", 400: "Veteran"}
	for streak, want := range cases {
		if got := RankFor(ranks, streak); got != want {
			t.Errorf("streak %d: want %q, got %q", streak, want, got)
		}
	}
}
