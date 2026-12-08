package bot

import "github.com/bwmarrin/discordgo"

func fptr(f float64) *float64 { return &f }
func bptr(b bool) *bool       { return &b }

func habitOpt(desc string) *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{
		Type: discordgo.ApplicationCommandOptionString, Name: "habit", Description: desc, Required: true, Autocomplete: true,
	}
}

func modeOpt(desc string) *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{
		Type: discordgo.ApplicationCommandOptionString, Name: "mode", Description: desc, Required: true,
		Choices: []*discordgo.ApplicationCommandOptionChoice{
			{Name: "manual — log it yourself every day", Value: "manual"},
			{Name: "auto — counts up until you relapse", Value: "auto"},
		},
	}
}

func noteOpt() *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{
		Type: discordgo.ApplicationCommandOptionString, Name: "note", Description: "Optional note", MaxLength: 300,
	}
}

func sub(name, desc string, opts ...*discordgo.ApplicationCommandOption) *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionSubCommand, Name: name, Description: desc, Options: opts}
}

// commands is the full slash-command set, registered per guild.
var commands = []*discordgo.ApplicationCommand{
	{
		Name: "habit", Description: "Create and manage habits", DMPermission: bptr(false),
		Options: []*discordgo.ApplicationCommandOption{
			sub("create", "Create a new public habit",
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "name", Description: "Habit name", Required: true, MaxLength: 50},
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "description", Description: "What the habit is", MaxLength: 300},
			),
			sub("adopt", "Start tracking a habit", habitOpt("Habit to track"), modeOpt("How you want to track it"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "start", Description: "Already doing it? Date you started, YYYY-MM-DD (UTC) — those days count"},
			),
			sub("since", "Set the date you started this habit — every day since counts", habitOpt("Habit"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "date", Description: "Start date, YYYY-MM-DD (UTC)", Required: true},
			),
			sub("leave", "Stop tracking a habit (your history is kept)", habitOpt("Habit to stop tracking")),
			sub("mode", "Switch between manual and auto tracking (keeps your streak)", habitOpt("Habit"), modeOpt("New mode")),
			sub("edit", "Rename or redescribe a habit (creator or moderator)", habitOpt("Habit to edit"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "name", Description: "New name", MaxLength: 50},
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "description", Description: "New description", MaxLength: 300},
			),
			sub("rename", "Rename a habit (creator or moderator)", habitOpt("Habit to rename"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "name", Description: "New name", Required: true, MaxLength: 50},
			),
			sub("delete", "Delete a habit and all its data (creator or moderator)", habitOpt("Habit to delete")),
			sub("info", "Show a habit's details and ranks", habitOpt("Habit")),
			sub("transfer", "Give a habit to a new owner (moderator)", habitOpt("Habit"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "New owner", Required: true},
			),
		},
	},
	{Name: "habits", Description: "List this server's habits", DMPermission: bptr(false)},
	{Name: "helpwatch", Description: "List all goonwatch commands and how to use them", DMPermission: bptr(false)},
	{
		Name: "log", Description: "Log today for a manual habit", DMPermission: bptr(false),
		Options: []*discordgo.ApplicationCommandOption{habitOpt("Habit to log"), noteOpt()},
	},
	{
		Name: "relapse", Description: "Record a relapse — burns your current streak", DMPermission: bptr(false),
		Options: []*discordgo.ApplicationCommandOption{habitOpt("Habit you relapsed on"), noteOpt()},
	},
	{
		Name: "rank", Description: "Manage a habit's rank names", DMPermission: bptr(false),
		Options: []*discordgo.ApplicationCommandOption{
			sub("set", "Add or rename the rank at a day threshold (creator only)", habitOpt("Habit"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionInteger, Name: "days", Description: "Streak days needed", Required: true, MinValue: fptr(1), MaxValue: 36500},
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "name", Description: "Rank name", Required: true, MaxLength: 40},
			),
			sub("delete", "Delete the rank at a day threshold (creator or moderator)", habitOpt("Habit"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionInteger, Name: "days", Description: "Threshold of the rank to delete", Required: true, MinValue: fptr(1), MaxValue: 36500},
			),
		},
	},
	{
		Name: "streak", Description: "View or set streaks", DMPermission: bptr(false),
		Options: []*discordgo.ApplicationCommandOption{
			sub("view", "Show someone's habits and streaks",
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "Whose streaks (default: you)"},
			),
			sub("set", "Set a member's streak (moderator)",
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "Member (can be yourself)", Required: true},
				habitOpt("Habit"),
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionInteger, Name: "days", Description: "Streak length in days", MinValue: fptr(0), MaxValue: 36500},
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionString, Name: "start", Description: "Streak start date, YYYY-MM-DD (UTC)"},
				&discordgo.ApplicationCommandOption{Type: discordgo.ApplicationCommandOptionInteger, Name: "best", Description: "Override best streak (to correct mistakes)", MinValue: fptr(0), MaxValue: 36500},
			),
		},
	},
	{
		Name: "leaderboard", Description: "Show a habit's leaderboard", DMPermission: bptr(false),
		Options: []*discordgo.ApplicationCommandOption{habitOpt("Habit")},
	},
	{
		Name: "history", Description: "Show recent history for a habit", DMPermission: bptr(false),
		Options: []*discordgo.ApplicationCommandOption{
			habitOpt("Habit"),
			{Type: discordgo.ApplicationCommandOptionUser, Name: "user", Description: "Only this member"},
		},
	},
}
