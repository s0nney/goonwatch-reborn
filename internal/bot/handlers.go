package bot

import (
	"context"
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"

	"goonwatch-reborn/internal/service"
	"goonwatch-reborn/internal/store"
	"goonwatch-reborn/internal/tracker"
)

const (
	colorPrimary = 0x5865F2
	colorSuccess = 0x57F287
	colorRelapse = 0xED4245
	colorError   = 0xED4245
	colorNeutral = 0x99AAB5
	colorGold    = 0xF1C40F
)

func (b *Bot) handleCommand(ctx context.Context, i *discordgo.InteractionCreate) {
	data := i.ApplicationCommandData()
	a := parseArgs(data)
	actor := b.actor(i)
	var err error
	switch data.Name {
	case "habit":
		err = b.cmdHabit(ctx, i, actor, a)
	case "habits":
		err = b.cmdHabits(ctx, i, actor)
	case "helpwatch":
		b.cmdHelp(i)
	case "log":
		err = b.cmdLog(ctx, i, actor, a)
	case "relapse":
		err = b.cmdRelapse(ctx, i, actor, a)
	case "rank":
		err = b.cmdRank(ctx, i, actor, a)
	case "streak":
		err = b.cmdStreak(ctx, i, actor, a)
	case "leaderboard":
		err = b.cmdLeaderboard(ctx, i, actor, a)
	case "history":
		err = b.cmdHistory(ctx, i, actor, a)
	default:
		err = &service.UserError{Msg: "Unknown command."}
	}
	if err != nil {
		b.respondError(i, err)
	}
}

func (b *Bot) cmdHabit(ctx context.Context, i *discordgo.InteractionCreate, actor service.Actor, a args) error {
	switch a.sub {
	case "create":
		h, err := b.svc.CreateHabit(ctx, actor, a.str("name"), a.str("description"))
		if err != nil {
			return err
		}
		desc := fmt.Sprintf("<@%s> created a new habit.", actor.UserID)
		if h.Description != "" {
			desc += "\n> " + h.Description
		}
		desc += "\n\nTrack it with `/habit adopt`. The creator can add ranks with `/rank set`."
		b.respondEmbed(i, &discordgo.MessageEmbed{Title: "✨ " + h.Name, Description: desc, Color: colorPrimary})
	case "adopt":
		mode := tracker.Mode(a.str("mode"))
		r, err := b.svc.Adopt(ctx, actor, a.str("habit"), mode, a.strPtr("start"))
		if err != nil {
			return err
		}
		how := "Log it each day with `/log`. Miss a day and the streak breaks."
		if mode == tracker.ModeAuto {
			how = "Your streak counts up on its own. Use `/relapse` if you slip."
		}
		desc := fmt.Sprintf("<@%s> is now tracking **%s** in **%s** mode.", actor.UserID, r.Habit.Name, mode)
		if r.Since != nil {
			desc += fmt.Sprintf("\nBackdated to **%s**: streak starts at **%s** 🔥", r.Since, days(r.Current))
		}
		b.respondEmbed(i, &discordgo.MessageEmbed{Description: desc + "\n" + how, Color: colorSuccess})
	case "since":
		r, err := b.svc.SetStartDate(ctx, actor, a.str("habit"), a.str("date"))
		if err != nil {
			return err
		}
		desc := fmt.Sprintf("🗓️ <@%s> set their **%s** start date to **%s**. Streak: **%s** (best %d).",
			actor.UserID, r.Habit.Name, strings.TrimSpace(a.str("date")), days(r.Current), r.Best)
		b.respondEmbed(i, &discordgo.MessageEmbed{Description: desc, Color: colorGold})
	case "leave":
		h, err := b.svc.Leave(ctx, actor, a.str("habit"))
		if err != nil {
			return err
		}
		b.respondEmbed(i, &discordgo.MessageEmbed{
			Description: fmt.Sprintf("<@%s> stopped tracking **%s**. Their history is kept.", actor.UserID, h.Name),
			Color:       colorNeutral,
		})
	case "mode":
		mode := tracker.Mode(a.str("mode"))
		r, err := b.svc.SwitchMode(ctx, actor, a.str("habit"), mode)
		if err != nil {
			return err
		}
		b.respondEmbed(i, &discordgo.MessageEmbed{
			Description: fmt.Sprintf("<@%s> switched **%s** to **%s** mode. Streak kept at **%s**.", actor.UserID, r.Habit.Name, mode, days(r.Current)),
			Color:       colorPrimary,
		})
	case "edit":
		h, err := b.svc.EditHabit(ctx, actor, a.str("habit"), a.strPtr("name"), a.strPtr("description"))
		if err != nil {
			return err
		}
		b.respondEmbed(i, &discordgo.MessageEmbed{Description: fmt.Sprintf("Updated **%s**.", h.Name), Color: colorPrimary})
	case "rename":
		old := a.str("habit")
		if info, err := b.svc.HabitInfo(ctx, actor.GuildID, old); err == nil {
			old = info.Habit.Name // show the stored spelling
		}
		h, err := b.svc.EditHabit(ctx, actor, a.str("habit"), a.strPtr("name"), nil)
		if err != nil {
			return err
		}
		b.respondEmbed(i, &discordgo.MessageEmbed{
			Description: fmt.Sprintf("✏️ <@%s> renamed **%s** to **%s**. Streaks, ranks and history are unchanged.", actor.UserID, old, h.Name),
			Color:       colorPrimary,
		})
	case "delete":
		h, err := b.svc.CheckDelete(ctx, actor, a.str("habit"))
		if err != nil {
			return err
		}
		b.respond(i, &discordgo.InteractionResponseData{
			Flags: discordgo.MessageFlagsEphemeral,
			Embeds: []*discordgo.MessageEmbed{{
				Description: fmt.Sprintf("Delete **%s**? This removes its ranks, everyone's streaks and all history. It can't be undone.", h.Name),
				Color:       colorError,
			}},
			Components: []discordgo.MessageComponent{discordgo.ActionsRow{Components: []discordgo.MessageComponent{
				discordgo.Button{Label: "Delete", Style: discordgo.DangerButton, CustomID: deleteButtonID(h.ID, actor.UserID, true)},
				discordgo.Button{Label: "Cancel", Style: discordgo.SecondaryButton, CustomID: deleteButtonID(h.ID, actor.UserID, false)},
			}}},
		})
	case "info":
		info, err := b.svc.HabitInfo(ctx, actor.GuildID, a.str("habit"))
		if err != nil {
			return err
		}
		b.respondEmbed(i, habitInfoEmbed(info))
	case "transfer":
		h, err := b.svc.TransferHabit(ctx, actor, a.str("habit"), a.userID("user"))
		if err != nil {
			return err
		}
		b.respondEmbed(i, &discordgo.MessageEmbed{
			Description: fmt.Sprintf("**%s** now belongs to <@%s>.", h.Name, h.CreatorID), Color: colorPrimary,
		})
	default:
		return &service.UserError{Msg: "Unknown subcommand."}
	}
	return nil
}

func habitInfoEmbed(info service.HabitInfo) *discordgo.MessageEmbed {
	h := info.Habit
	desc := h.Description
	if desc == "" {
		desc = "*No description.*"
	}
	ranks := "*None yet — the creator can add them with `/rank set`.*"
	if len(info.Ranks) > 0 {
		var sb strings.Builder
		for _, r := range info.Ranks {
			fmt.Fprintf(&sb, "**%s** — %s\n", r.Name, days(r.Days))
		}
		ranks = sb.String()
	}
	return &discordgo.MessageEmbed{
		Title: h.Name, Description: desc, Color: colorPrimary,
		Fields: []*discordgo.MessageEmbedField{
			{Name: "Creator", Value: fmt.Sprintf("<@%s>", h.CreatorID), Inline: true},
			{Name: "Trackers", Value: fmt.Sprint(info.Trackers), Inline: true},
			{Name: "Created", Value: fmt.Sprintf("<t:%d:D>", h.CreatedAt.Unix()), Inline: true},
			{Name: "Ranks", Value: ranks},
		},
	}
}

func (b *Bot) cmdHabits(ctx context.Context, i *discordgo.InteractionCreate, actor service.Actor) error {
	list, err := b.svc.ListHabits(ctx, actor.GuildID)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		b.respondEmbed(i, &discordgo.MessageEmbed{Description: "No habits yet. Create one with `/habit create`.", Color: colorNeutral})
		return nil
	}
	var sb strings.Builder
	for n, h := range list {
		line := fmt.Sprintf("**%s** — %d tracking", h.Name, h.Trackers)
		if h.Description != "" {
			line += " · " + truncate(h.Description, 60)
		}
		if sb.Len()+len(line) > 3900 {
			fmt.Fprintf(&sb, "…and %d more", len(list)-n)
			break
		}
		sb.WriteString(line + "\n")
	}
	b.respondEmbed(i, &discordgo.MessageEmbed{Title: "Habits", Description: sb.String(), Color: colorPrimary})
	return nil
}

func (b *Bot) cmdLog(ctx context.Context, i *discordgo.InteractionCreate, actor service.Actor, a args) error {
	r, err := b.svc.Log(ctx, actor, a.str("habit"), a.str("note"))
	if err != nil {
		return err
	}
	desc := fmt.Sprintf("<@%s> logged **%s** — streak **%s** 🔥", actor.UserID, r.Habit.Name, days(r.Current))
	if r.Rank != "" {
		desc += fmt.Sprintf("\nRank: **%s**", r.Rank)
	}
	if r.Broken > 0 {
		desc += fmt.Sprintf("\n*Previous streak of %s was broken by a missed day.*", days(r.Broken))
	}
	if note := a.str("note"); strings.TrimSpace(note) != "" {
		desc += "\n> " + strings.TrimSpace(note)
	}
	b.respondEmbed(i, &discordgo.MessageEmbed{Description: desc, Color: colorSuccess})
	return nil
}

func (b *Bot) cmdRelapse(ctx context.Context, i *discordgo.InteractionCreate, actor service.Actor, a args) error {
	r, err := b.svc.Relapse(ctx, actor, a.str("habit"), a.str("note"))
	if err != nil {
		return err
	}
	desc := fmt.Sprintf("<@%s> relapsed on **%s**. A streak of **%s** was burned.", actor.UserID, r.Habit.Name, days(r.Burned))
	if note := a.str("note"); strings.TrimSpace(note) != "" {
		desc += "\n> " + strings.TrimSpace(note)
	}
	desc += "\nYour new streak starts tomorrow (UTC). You've got this."
	b.respondEmbed(i, &discordgo.MessageEmbed{Title: "💔 Relapse", Description: desc, Color: colorRelapse})
	return nil
}

func (b *Bot) cmdRank(ctx context.Context, i *discordgo.InteractionCreate, actor service.Actor, a args) error {
	var (
		h   store.Habit
		err error
		msg string
	)
	switch a.sub {
	case "set":
		h, err = b.svc.SetRank(ctx, actor, a.str("habit"), a.int("days"), a.str("name"))
		msg = fmt.Sprintf("Rank **%s** set at %s.", strings.TrimSpace(a.str("name")), days(a.int("days")))
	case "delete":
		h, err = b.svc.DeleteRank(ctx, actor, a.str("habit"), a.int("days"))
		msg = fmt.Sprintf("🗑️ Deleted the rank at %s.", days(a.int("days")))
	default:
		return &service.UserError{Msg: "Unknown subcommand."}
	}
	if err != nil {
		return err
	}
	info, err := b.svc.HabitInfo(ctx, actor.GuildID, h.Name)
	if err != nil {
		return err
	}
	e := habitInfoEmbed(info)
	e.Description = msg
	b.respondEmbed(i, e)
	return nil
}

func (b *Bot) cmdStreak(ctx context.Context, i *discordgo.InteractionCreate, actor service.Actor, a args) error {
	switch a.sub {
	case "view":
		uid := a.userID("user")
		if uid == "" {
			uid = actor.UserID
		}
		list, err := b.svc.UserStreaks(ctx, actor.GuildID, uid)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			b.respondEmbed(i, &discordgo.MessageEmbed{Description: fmt.Sprintf("<@%s> isn't tracking any habits.", uid), Color: colorNeutral})
			return nil
		}
		var sb strings.Builder
		for _, us := range list {
			fmt.Fprintf(&sb, "**%s** — %s", us.Habit.Name, days(us.Current))
			if us.Rank != "" {
				fmt.Fprintf(&sb, " · %s", us.Rank)
			}
			fmt.Fprintf(&sb, " · best %d · %s", us.Best, us.Mode)
			if us.Mode == tracker.ModeManual && !us.LoggedToday {
				sb.WriteString(" · ⏳ not logged today")
			}
			sb.WriteString("\n")
		}
		b.respondEmbed(i, &discordgo.MessageEmbed{
			Description: fmt.Sprintf("Streaks for <@%s>\n\n%s", uid, sb.String()), Color: colorPrimary,
		})
	case "set":
		req := service.AdjustRequest{
			TargetID: a.userID("user"), HabitName: a.str("habit"),
			Days: a.intPtr("days"), Start: a.strPtr("start"), Best: a.intPtr("best"),
		}
		r, err := b.svc.Adjust(ctx, actor, req)
		if err != nil {
			return err
		}
		b.log.Info("streak adjusted", "guild", actor.GuildID, "habit", r.Habit.Name, "target", req.TargetID, "by", actor.UserID, "days", r.Current)
		b.respondEmbed(i, &discordgo.MessageEmbed{
			Description: fmt.Sprintf("🛠️ <@%s> set <@%s>'s **%s** streak to **%s** (best %d).",
				actor.UserID, req.TargetID, r.Habit.Name, days(r.Current), r.Best),
			Color: colorGold,
		})
	default:
		return &service.UserError{Msg: "Unknown subcommand."}
	}
	return nil
}

func (b *Bot) cmdLeaderboard(ctx context.Context, i *discordgo.InteractionCreate, actor service.Actor, a args) error {
	lb, err := b.svc.Leaderboard(ctx, actor.GuildID, a.str("habit"))
	if err != nil {
		return err
	}
	if len(lb.Rows) == 0 {
		b.respondEmbed(i, &discordgo.MessageEmbed{
			Title: "🏆 " + lb.Habit.Name, Description: "Nobody is tracking this yet. Be the first with `/habit adopt`.", Color: colorNeutral,
		})
		return nil
	}
	var sb strings.Builder
	for n, r := range lb.Rows {
		place := fmt.Sprintf("`#%d`", n+1)
		switch n {
		case 0:
			place = "🥇"
		case 1:
			place = "🥈"
		case 2:
			place = "🥉"
		}
		fmt.Fprintf(&sb, "%s <@%s> — **%s**", place, r.UserID, days(r.Current))
		if r.Rank != "" {
			fmt.Fprintf(&sb, " · %s", r.Rank)
		}
		fmt.Fprintf(&sb, " · best %d · %s\n", r.Best, r.Mode)
	}
	footer := fmt.Sprintf("%d tracking · days roll over at 00:00 UTC", lb.Total)
	b.respondEmbed(i, &discordgo.MessageEmbed{
		Title: "🏆 " + lb.Habit.Name, Description: sb.String(), Color: colorGold,
		Footer: &discordgo.MessageEmbedFooter{Text: footer},
	})
	return nil
}

func (b *Bot) cmdHistory(ctx context.Context, i *discordgo.InteractionCreate, actor service.Actor, a args) error {
	uid := a.userID("user")
	hist, err := b.svc.History(ctx, actor.GuildID, a.str("habit"), uid)
	if err != nil {
		return err
	}
	title := "📜 " + hist.Habit.Name
	if len(hist.Events) == 0 {
		b.respondEmbed(i, &discordgo.MessageEmbed{Title: title, Description: "No history yet.", Color: colorNeutral})
		return nil
	}
	var sb strings.Builder
	if uid != "" {
		fmt.Fprintf(&sb, "History for <@%s>\n\n", uid)
	}
	for _, e := range hist.Events {
		line := eventLine(e, uid == "")
		if sb.Len()+len(line) > 3900 {
			break
		}
		sb.WriteString(line + "\n")
	}
	b.respondEmbed(i, &discordgo.MessageEmbed{Title: title, Description: sb.String(), Color: colorPrimary})
	return nil
}

func eventLine(e store.Event, showUser bool) string {
	who := ""
	if showUser {
		who = fmt.Sprintf("<@%s> ", e.UserID)
	}
	note := ""
	if e.Note != "" {
		note = " — " + truncate(e.Note, 120)
	}
	date := "`" + e.Day.String() + "`"
	switch e.Type {
	case store.EventLog:
		return fmt.Sprintf("%s ✅ %slogged%s", date, who, note)
	case store.EventRelapse:
		return fmt.Sprintf("%s ❌ %s**relapse**%s", date, who, note)
	case store.EventMissed:
		return fmt.Sprintf("%s ⛔ %s%s", date, who, strings.TrimPrefix(note, " — "))
	case store.EventAdjust:
		return fmt.Sprintf("%s 🛠️ %sadjusted by <@%s>%s", date, who, e.ActorID, note)
	case store.EventModeChange:
		return fmt.Sprintf("%s 🔁 %smode%s", date, who, note)
	case store.EventAdopt:
		return fmt.Sprintf("%s ➕ %sstarted tracking%s", date, who, note)
	case store.EventLeave:
		return fmt.Sprintf("%s ➖ %sstopped tracking%s", date, who, note)
	}
	return fmt.Sprintf("%s %s%s%s", date, who, e.Type, note)
}

func days(n int) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
