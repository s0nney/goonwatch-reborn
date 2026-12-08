package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"goonwatch-reborn/internal/store"
	"goonwatch-reborn/internal/tracker"
)

type fakeClock struct{ now time.Time }

func (f *fakeClock) clock() tracker.Clock { return func() time.Time { return f.now } }
func (f *fakeClock) advance(days int)     { f.now = f.now.AddDate(0, 0, days) }

func setup(t *testing.T) (*Service, *fakeClock) {
	t.Helper()
	st, err := store.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	fc := &fakeClock{now: time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)}
	return New(st, fc.clock(), Options{MaxRanksPerHabit: 10, LeaderboardSize: 15, HistorySize: 15, AllowSelfBackdate: true}), fc
}

var (
	ctx   = context.Background()
	alice = Actor{GuildID: "g1", UserID: "alice"}
	bob   = Actor{GuildID: "g1", UserID: "bob"}
	mod   = Actor{GuildID: "g1", UserID: "mod", IsMod: true}
	other = Actor{GuildID: "g2", UserID: "alice"}
)

// must panics on error; the test fails with the error and a stack trace.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func wantUserErr(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil || !IsUserError(err) || !strings.Contains(err.Error(), substr) {
		t.Fatalf("want user error containing %q, got %v", substr, err)
	}
}

func TestHabitLifecycleAndGuildIsolation(t *testing.T) {
	s, _ := setup(t)
	must(s.CreateHabit(ctx, alice, "No Soda", "skip the soda"))
	_, err := s.CreateHabit(ctx, bob, "no soda", "")
	wantUserErr(t, err, "already exists")

	// Same name is fine on another server; servers don't see each other's habits.
	must(s.CreateHabit(ctx, other, "No Soda", ""))
	_, err = s.HabitInfo(ctx, "g2", "No Soda")
	if err != nil {
		t.Fatal(err)
	}
	list := must(s.ListHabits(ctx, "g1"))
	if len(list) != 1 {
		t.Fatalf("g1 should see 1 habit, got %d", len(list))
	}

	_, err = s.EditHabit(ctx, bob, "No Soda", nil, ptr("hacked"))
	wantUserErr(t, err, "creator or a moderator")
	must(s.EditHabit(ctx, mod, "No Soda", ptr("No Pop"), nil))
	// Renaming to another habit's name (any case) is rejected; changing only case is fine.
	must(s.CreateHabit(ctx, bob, "Gym", ""))
	_, err = s.EditHabit(ctx, alice, "No Pop", ptr("gym"), nil)
	wantUserErr(t, err, "already exists")
	must(s.EditHabit(ctx, alice, "No Pop", ptr("NO POP"), nil))
	_, err = s.EditHabit(ctx, alice, "No Pop", ptr("   "), nil)
	wantUserErr(t, err, "can't be empty")
	must(s.DeleteHabit(ctx, bob, must(s.CheckDelete(ctx, bob, "Gym")).ID))

	_, err = s.CheckDelete(ctx, bob, "No Pop")
	wantUserErr(t, err, "creator or a moderator")
	h := must(s.CheckDelete(ctx, alice, "No Pop"))
	// Deleting via an ID from another guild must fail.
	_, err = s.DeleteHabit(ctx, other, h.ID)
	wantUserErr(t, err, "no longer exists")
	must(s.DeleteHabit(ctx, alice, h.ID))
	if len(must(s.ListHabits(ctx, "g1"))) != 0 {
		t.Fatal("habit should be gone")
	}
}

func ptr[T any](v T) *T { return &v }

func TestManualLoggingFlow(t *testing.T) {
	s, fc := setup(t)
	must(s.CreateHabit(ctx, alice, "Gym", ""))
	must(s.Adopt(ctx, alice, "gym", tracker.ModeManual, nil))
	_, err := s.Adopt(ctx, alice, "Gym", tracker.ModeAuto, nil)
	wantUserErr(t, err, "already tracking")

	r := must(s.Log(ctx, alice, "Gym", "leg day"))
	if r.Current != 1 {
		t.Fatalf("want 1, got %d", r.Current)
	}
	_, err = s.Log(ctx, alice, "Gym", "")
	wantUserErr(t, err, "already logged")

	fc.advance(1)
	if r = must(s.Log(ctx, alice, "Gym", "")); r.Current != 2 {
		t.Fatalf("want 2, got %d", r.Current)
	}
	fc.advance(3) // missed two days
	r = must(s.Log(ctx, alice, "Gym", ""))
	if r.Current != 1 || r.Broken != 2 {
		t.Fatalf("after miss: %+v", r)
	}
	hist := must(s.History(ctx, "g1", "Gym", "alice"))
	found := false
	for _, e := range hist.Events {
		if e.Type == store.EventMissed {
			found = true
		}
	}
	if !found {
		t.Fatal("history should contain a missed-day entry")
	}

	// Relapse blocks logging for the rest of the day.
	fc.advance(1)
	rr := must(s.Relapse(ctx, alice, "Gym", "skipped"))
	if rr.Burned != 1 {
		t.Fatalf("burned %d", rr.Burned)
	}
	_, err = s.Log(ctx, alice, "Gym", "")
	wantUserErr(t, err, "relapsed")
	fc.advance(1)
	must(s.Log(ctx, alice, "Gym", ""))
}

func TestAutoModeAndLeaderboard(t *testing.T) {
	s, fc := setup(t)
	must(s.CreateHabit(ctx, alice, "NoFap", ""))
	must(s.Adopt(ctx, alice, "NoFap", tracker.ModeAuto, nil))
	must(s.Adopt(ctx, bob, "NoFap", tracker.ModeManual, nil))
	_, err := s.Log(ctx, alice, "NoFap", "")
	wantUserErr(t, err, "auto mode")

	must(s.SetRank(ctx, alice, "NoFap", 5, "Noob"))
	fc.advance(6)
	must(s.Log(ctx, bob, "NoFap", ""))

	lb := must(s.Leaderboard(ctx, "g1", "NoFap"))
	if lb.Total != 2 || lb.Rows[0].UserID != "alice" || lb.Rows[0].Current != 6 || lb.Rows[0].Rank != "Noob" {
		t.Fatalf("leaderboard: %+v", lb.Rows)
	}
	if lb.Rows[1].Current != 1 || lb.Rows[1].Rank != "" {
		t.Fatalf("bob row: %+v", lb.Rows[1])
	}

	rr := must(s.Relapse(ctx, alice, "NoFap", ""))
	if rr.Burned != 6 {
		t.Fatalf("burned %d", rr.Burned)
	}
	lb = must(s.Leaderboard(ctx, "g1", "NoFap"))
	if lb.Rows[0].UserID != "bob" {
		t.Fatal("bob should lead after alice relapsed")
	}
	if lb.Rows[1].Best != 6 {
		t.Fatalf("alice best should be 6, got %d", lb.Rows[1].Best)
	}
}

func TestModeSwitchLoopholeClosed(t *testing.T) {
	s, _ := setup(t)
	must(s.CreateHabit(ctx, alice, "Read", ""))
	must(s.Adopt(ctx, alice, "Read", tracker.ModeManual, nil))
	must(s.Log(ctx, alice, "Read", ""))
	must(s.SwitchMode(ctx, alice, "Read", tracker.ModeAuto))
	must(s.SwitchMode(ctx, alice, "Read", tracker.ModeManual))
	_, err := s.Log(ctx, alice, "Read", "")
	wantUserErr(t, err, "already logged")
}

func TestRanks(t *testing.T) {
	s, _ := setup(t)
	must(s.CreateHabit(ctx, alice, "Meditate", ""))
	_, err := s.SetRank(ctx, mod, "Meditate", 5, "Noob")
	wantUserErr(t, err, "Only the creator")
	for i := 1; i <= 10; i++ {
		must(s.SetRank(ctx, alice, "Meditate", i*5, "Rank"+string(rune('A'+i))))
	}
	_, err = s.SetRank(ctx, alice, "Meditate", 100, "Overflow")
	wantUserErr(t, err, "maximum of 10")
	// Renaming an existing threshold is allowed at the limit.
	must(s.SetRank(ctx, alice, "Meditate", 5, "Noob"))
	_, err = s.SetRank(ctx, alice, "Meditate", 10, "noob")
	wantUserErr(t, err, "already has a rank")
	_, err = s.DeleteRank(ctx, bob, "Meditate", 50)
	wantUserErr(t, err, "or a moderator")
	must(s.DeleteRank(ctx, alice, "Meditate", 50))
	_, err = s.DeleteRank(ctx, alice, "Meditate", 50)
	wantUserErr(t, err, "no rank at 50")
	must(s.SetRank(ctx, alice, "Meditate", 100, "Master"))
	// Moderators may delete ranks (but still can't set them).
	must(s.DeleteRank(ctx, mod, "Meditate", 100))

	// Transfer hands rank control to the new owner.
	_, err = s.TransferHabit(ctx, alice, "Meditate", "bob")
	wantUserErr(t, err, "Only moderators")
	must(s.TransferHabit(ctx, mod, "Meditate", "bob"))
	_, err = s.SetRank(ctx, alice, "Meditate", 5, "Nope")
	wantUserErr(t, err, "Only the creator")
	must(s.SetRank(ctx, bob, "Meditate", 5, "Beginner"))
}

func TestAdjustAndHistory(t *testing.T) {
	s, _ := setup(t)
	must(s.CreateHabit(ctx, alice, "NoFap", ""))
	must(s.Adopt(ctx, alice, "NoFap", tracker.ModeAuto, nil))

	_, err := s.Adjust(ctx, alice, AdjustRequest{TargetID: "alice", HabitName: "NoFap", Days: ptr(30)})
	wantUserErr(t, err, "Only moderators")
	_, err = s.Adjust(ctx, mod, AdjustRequest{TargetID: "bob", HabitName: "NoFap", Days: ptr(3)})
	wantUserErr(t, err, "isn't tracking")
	_, err = s.Adjust(ctx, mod, AdjustRequest{TargetID: "alice", HabitName: "NoFap"})
	wantUserErr(t, err, "exactly one")
	_, err = s.Adjust(ctx, mod, AdjustRequest{TargetID: "alice", HabitName: "NoFap", Start: ptr("2027-01-01")})
	wantUserErr(t, err, "future")

	r := must(s.Adjust(ctx, mod, AdjustRequest{TargetID: "alice", HabitName: "NoFap", Days: ptr(300)}))
	if r.Current != 300 || r.Best != 300 {
		t.Fatalf("%+v", r)
	}
	// Correct the typo, lowering best too.
	r = must(s.Adjust(ctx, mod, AdjustRequest{TargetID: "alice", HabitName: "NoFap", Start: ptr("2026-11-07"), Best: ptr(30)}))
	if r.Current != 30 || r.Best != 30 {
		t.Fatalf("%+v", r)
	}
	hist := must(s.History(ctx, "g1", "NoFap", ""))
	e := hist.Events[0]
	if e.Type != store.EventAdjust || e.ActorID != "mod" || e.Before == "" || !strings.Contains(e.After, `"best":30`) {
		t.Fatalf("adjust event not recorded properly: %+v", e)
	}

	// Mods can adjust themselves.
	must(s.Adopt(ctx, mod, "NoFap", tracker.ModeManual, nil))
	must(s.Adjust(ctx, mod, AdjustRequest{TargetID: "mod", HabitName: "NoFap", Days: ptr(10)}))
}

func TestLeaveKeepsHistory(t *testing.T) {
	s, fc := setup(t)
	must(s.CreateHabit(ctx, alice, "NoFap", ""))
	must(s.Adopt(ctx, alice, "NoFap", tracker.ModeAuto, nil))
	fc.advance(10)
	must(s.Relapse(ctx, alice, "NoFap", ""))
	must(s.Leave(ctx, alice, "NoFap"))
	if lb := must(s.Leaderboard(ctx, "g1", "NoFap")); lb.Total != 0 {
		t.Fatal("left user should not be on the leaderboard")
	}
	must(s.Adopt(ctx, alice, "NoFap", tracker.ModeAuto, nil))
	hist := must(s.History(ctx, "g1", "NoFap", "alice"))
	relapses := 0
	for _, e := range hist.Events {
		if e.Type == store.EventRelapse {
			relapses++
		}
	}
	if relapses != 1 {
		t.Fatal("relapse mark must survive leave + re-adopt")
	}
	lb := must(s.Leaderboard(ctx, "g1", "NoFap"))
	if lb.Rows[0].Current != 0 || lb.Rows[0].Best != 10 {
		t.Fatalf("re-adopt should start fresh but keep best: %+v", lb.Rows[0])
	}
}

func TestBackdating(t *testing.T) {
	s, fc := setup(t) // today = 2026-12-07
	must(s.CreateHabit(ctx, alice, "NoFap", ""))

	// Adopt with a start date in July: every day since counts.
	r := must(s.Adopt(ctx, alice, "NoFap", tracker.ModeAuto, ptr("2026-07-01")))
	if r.Current != 159 || r.Since == nil || r.Since.String() != "2026-07-01" {
		t.Fatalf("auto adopt backdated: %+v", r)
	}
	fc.advance(1)
	if lb := must(s.Leaderboard(ctx, "g1", "NoFap")); lb.Rows[0].Current != 160 {
		t.Fatalf("should keep counting: %d", lb.Rows[0].Current)
	}

	// Manual: backdated days count, today stays pending.
	r = must(s.Adopt(ctx, bob, "NoFap", tracker.ModeManual, ptr("2026-12-01")))
	if r.Current != 7 {
		t.Fatalf("manual adopt backdated: want 7, got %d", r.Current)
	}
	if lr := must(s.Log(ctx, bob, "NoFap", "")); lr.Current != 8 {
		t.Fatalf("log after backdate: want 8, got %d", lr.Current)
	}

	// /habit since on an existing tracking, moving earlier then later.
	a := must(s.SetStartDate(ctx, alice, "NoFap", "2026-01-01"))
	if a.Current != 341 || a.Best != 341 {
		t.Fatalf("since: %+v", a)
	}
	a = must(s.SetStartDate(ctx, alice, "NoFap", "2026-12-01"))
	if a.Current != 7 || a.Best != 341 {
		t.Fatalf("moving later keeps best: %+v", a)
	}
	hist := must(s.History(ctx, "g1", "NoFap", "alice"))
	if hist.Events[0].Type != store.EventAdjust || hist.Events[0].ActorID != "alice" || !strings.Contains(hist.Events[0].Note, "2026-12-01") {
		t.Fatalf("self backdate must be recorded: %+v", hist.Events[0])
	}

	// Validation.
	_, err := s.SetStartDate(ctx, alice, "NoFap", "2099-01-01")
	wantUserErr(t, err, "future")
	_, err = s.SetStartDate(ctx, alice, "NoFap", "July 1")
	wantUserErr(t, err, "YYYY-MM-DD")
	_, err = s.SetStartDate(ctx, mod, "NoFap", "2026-07-01")
	wantUserErr(t, err, "not tracking")
	_, err = s.Adopt(ctx, mod, "NoFap", tracker.ModeAuto, ptr("bad"))
	wantUserErr(t, err, "YYYY-MM-DD")
	if _, err := s.Leaderboard(ctx, "g1", "NoFap"); err != nil {
		t.Fatal(err)
	}
	// A rejected adopt must not leave a tracking behind.
	if us := must(s.UserStreaks(ctx, "g1", "mod")); len(us) != 0 {
		t.Fatal("failed adopt should not create a tracking")
	}
}

func TestBackdatingDisabled(t *testing.T) {
	s, _ := setup(t)
	s.opts.AllowSelfBackdate = false
	must(s.CreateHabit(ctx, alice, "NoFap", ""))
	_, err := s.Adopt(ctx, alice, "NoFap", tracker.ModeAuto, ptr("2026-07-01"))
	wantUserErr(t, err, "turned off")
	must(s.Adopt(ctx, alice, "NoFap", tracker.ModeAuto, nil))
	_, err = s.SetStartDate(ctx, alice, "NoFap", "2026-07-01")
	wantUserErr(t, err, "turned off")
	// Moderators can still do it.
	must(s.Adjust(ctx, mod, AdjustRequest{TargetID: "alice", HabitName: "NoFap", Start: ptr("2026-07-01")}))
}
