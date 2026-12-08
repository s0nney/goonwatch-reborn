package bot

import (
	"strings"

	"github.com/bwmarrin/discordgo"
)

// helpSection is one group of commands in /helpwatch.
type helpSection struct {
	title string
	lines []string // each line documents one command; must start with "`/command ..."
}

var helpSections = []helpSection{
	{"📋 Habits", []string{
		"`/habits` — list every habit on this server",
		"`/habit create name [description]` — create a public habit (you become its creator)",
		"`/habit info habit` — description, creator, trackers and ranks",
		"`/habit rename habit name` — rename a habit · *creator or mod*",
		"`/habit edit habit [name] [description]` — change name or description · *creator or mod*",
		"`/habit delete habit` — delete a habit and all its data (asks to confirm) · *creator or mod*",
		"`/habit transfer habit user` — hand a habit to a new creator · *mod*",
	}},
	{"🎯 Tracking", []string{
		"`/habit adopt habit mode [start]` — start tracking. Add `start:YYYY-MM-DD` if you've already been doing it, so those days count",
		"`/habit since habit date` — set the date you started; every day since counts",
		"`/habit mode habit mode` — switch between manual and auto any time (streak kept)",
		"`/habit leave habit` — stop tracking (your history is kept)",
		"`/log habit [note]` — log today for a **manual** habit",
		"`/relapse habit [note]` — burn your streak and leave a relapse mark (both modes)",
	}},
	{"🏅 Ranks", []string{
		"`/rank set habit days name` — name the rank reached at a streak length (max 10 per habit) · *creator*",
		"`/rank delete habit days` — delete the rank at that streak length · *creator or mod*",
	}},
	{"📊 Stats", []string{
		"`/leaderboard habit` — standings by current streak, with rank, best and mode",
		"`/streak view [user]` — someone's habits, streaks and ranks",
		"`/history habit [user]` — recent logs, notes, relapses, missed days and adjustments",
	}},
	{"🛠️ Moderators", []string{
		"`/streak set user habit days|start [best]` — set anyone's streak (including your own); `best` corrects a mistaken best",
	}},
	{"❓ Help", []string{
		"`/helpwatch` — this message",
	}},
}

const helpModes = "**Manual** — `/log` once per day. Consecutive days build your streak; missing a day breaks it.\n" +
	"**Auto** — your streak counts up by itself until you `/relapse`.\n" +
	"Days roll over at **00:00 UTC**. Streaks count completed days, so an auto habit shows 0 on day one and 1 the next day."

func helpEmbed() *discordgo.MessageEmbed {
	e := &discordgo.MessageEmbed{
		Title:       "goonwatch — commands",
		Description: "Track habits publicly with your server. Pick a mode per habit:\n\n" + helpModes,
		Color:       colorPrimary,
		Footer:      &discordgo.MessageEmbedFooter{Text: "Mods = Manage Server permission or a configured moderator role"},
	}
	for _, s := range helpSections {
		e.Fields = append(e.Fields, &discordgo.MessageEmbedField{Name: s.title, Value: strings.Join(s.lines, "\n")})
	}
	return e
}

func (b *Bot) cmdHelp(i *discordgo.InteractionCreate) {
	b.respond(i, &discordgo.InteractionResponseData{
		Embeds: []*discordgo.MessageEmbed{helpEmbed()},
		Flags:  discordgo.MessageFlagsEphemeral,
	})
}
