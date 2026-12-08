// Package bot connects goonwatch to Discord: command registration, dispatch and rendering.
package bot

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"goonwatch-reborn/internal/service"
)

type Bot struct {
	session  *discordgo.Session
	svc      *service.Service
	modRoles []string
	log      *slog.Logger
}

func New(token string, svc *service.Service, modRoles []string, log *slog.Logger) (*Bot, error) {
	s, err := discordgo.New("Bot " + token)
	if err != nil {
		return nil, err
	}
	s.Identify.Intents = discordgo.IntentsGuilds
	b := &Bot{session: s, svc: svc, modRoles: modRoles, log: log}
	s.AddHandler(b.onReady)
	s.AddHandler(b.onGuildCreate)
	s.AddHandler(b.onInteraction)
	return b, nil
}

func (b *Bot) Open() error  { return b.session.Open() }
func (b *Bot) Close() error { return b.session.Close() }

func (b *Bot) onReady(s *discordgo.Session, r *discordgo.Ready) {
	b.log.Info("connected to discord", "user", r.User.Username, "guilds", len(r.Guilds))
}

// onGuildCreate fires for every guild at startup and when the bot joins a new one.
// Registering per guild makes command changes appear instantly.
func (b *Bot) onGuildCreate(s *discordgo.Session, g *discordgo.GuildCreate) {
	if _, err := s.ApplicationCommandBulkOverwrite(s.State.User.ID, g.ID, commands); err != nil {
		b.log.Error("registering commands", "guild", g.ID, "err", err)
		return
	}
	b.log.Info("registered commands", "guild", g.Name, "guild_id", g.ID)
}

func (b *Bot) actor(i *discordgo.InteractionCreate) service.Actor {
	a := service.Actor{GuildID: i.GuildID}
	if i.Member == nil {
		return a
	}
	a.UserID = i.Member.User.ID
	perms := i.Member.Permissions
	a.IsMod = perms&discordgo.PermissionAdministrator != 0 || perms&discordgo.PermissionManageGuild != 0
	for _, r := range i.Member.Roles {
		if slices.Contains(b.modRoles, r) {
			a.IsMod = true
		}
	}
	return a
}

func (b *Bot) onInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.GuildID == "" || i.Member == nil {
		return // commands are guild-only
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	defer func() {
		if r := recover(); r != nil {
			b.log.Error("panic handling interaction", "panic", r)
			b.respondError(i, fmt.Errorf("internal error"))
		}
	}()

	switch i.Type {
	case discordgo.InteractionApplicationCommandAutocomplete:
		b.autocomplete(ctx, i)
	case discordgo.InteractionApplicationCommand:
		b.handleCommand(ctx, i)
	case discordgo.InteractionMessageComponent:
		b.handleComponent(ctx, i)
	}
}

func (b *Bot) autocomplete(ctx context.Context, i *discordgo.InteractionCreate) {
	query := ""
	for _, o := range flatten(i.ApplicationCommandData().Options) {
		if o.Focused {
			query = o.StringValue()
		}
	}
	names, err := b.svc.SearchHabits(ctx, i.GuildID, query)
	if err != nil {
		b.log.Error("autocomplete", "err", err)
	}
	choices := make([]*discordgo.ApplicationCommandOptionChoice, 0, len(names))
	for _, n := range names {
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{Name: n, Value: n})
	}
	err = b.session.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{Choices: choices},
	})
	if err != nil {
		b.log.Debug("autocomplete respond", "err", err)
	}
}

// flatten returns the leaf options beneath any subcommand.
func flatten(opts []*discordgo.ApplicationCommandInteractionDataOption) []*discordgo.ApplicationCommandInteractionDataOption {
	for len(opts) == 1 && (opts[0].Type == discordgo.ApplicationCommandOptionSubCommand || opts[0].Type == discordgo.ApplicationCommandOptionSubCommandGroup) {
		opts = opts[0].Options
	}
	return opts
}

// args gives typed access to a command's options.
type args struct {
	sub  string
	opts map[string]*discordgo.ApplicationCommandInteractionDataOption
}

func parseArgs(data discordgo.ApplicationCommandInteractionData) args {
	a := args{opts: map[string]*discordgo.ApplicationCommandInteractionDataOption{}}
	if len(data.Options) == 1 && data.Options[0].Type == discordgo.ApplicationCommandOptionSubCommand {
		a.sub = data.Options[0].Name
	}
	for _, o := range flatten(data.Options) {
		a.opts[o.Name] = o
	}
	return a
}

func (a args) str(name string) string {
	if o, ok := a.opts[name]; ok {
		return o.StringValue()
	}
	return ""
}

func (a args) strPtr(name string) *string {
	if o, ok := a.opts[name]; ok {
		v := o.StringValue()
		return &v
	}
	return nil
}

func (a args) intPtr(name string) *int {
	if o, ok := a.opts[name]; ok {
		v := int(o.IntValue())
		return &v
	}
	return nil
}

func (a args) int(name string) int {
	if p := a.intPtr(name); p != nil {
		return *p
	}
	return 0
}

// userID returns the ID of a user option without needing a REST lookup.
func (a args) userID(name string) string {
	if o, ok := a.opts[name]; ok {
		if v, ok := o.Value.(string); ok {
			return v
		}
	}
	return ""
}

func (b *Bot) respond(i *discordgo.InteractionCreate, data *discordgo.InteractionResponseData) {
	data.AllowedMentions = &discordgo.MessageAllowedMentions{} // never ping anyone
	err := b.session.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource, Data: data,
	})
	if err != nil {
		b.log.Error("responding to interaction", "err", err)
	}
}

func (b *Bot) respondEmbed(i *discordgo.InteractionCreate, e *discordgo.MessageEmbed) {
	b.respond(i, &discordgo.InteractionResponseData{Embeds: []*discordgo.MessageEmbed{e}})
}

func (b *Bot) respondError(i *discordgo.InteractionCreate, err error) {
	msg := "Something went wrong. Please try again."
	if service.IsUserError(err) {
		msg = err.Error()
	} else {
		b.log.Error("command failed", "err", err)
	}
	b.respond(i, &discordgo.InteractionResponseData{
		Embeds: []*discordgo.MessageEmbed{{Description: "⚠️ " + msg, Color: colorError}},
		Flags:  discordgo.MessageFlagsEphemeral,
	})
}

// ---- delete confirmation buttons ----

const deletePrefix = "habit-delete:"

func deleteButtonID(habitID int64, userID string, confirm bool) string {
	action := "cancel"
	if confirm {
		action = "confirm"
	}
	return fmt.Sprintf("%s%s:%d:%s", deletePrefix, action, habitID, userID)
}

func (b *Bot) handleComponent(ctx context.Context, i *discordgo.InteractionCreate) {
	id := i.MessageComponentData().CustomID
	if !strings.HasPrefix(id, deletePrefix) {
		return
	}
	parts := strings.Split(strings.TrimPrefix(id, deletePrefix), ":")
	if len(parts) != 3 {
		return
	}
	a := b.actor(i)
	update := func(text string, color int) {
		err := b.session.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseUpdateMessage,
			Data: &discordgo.InteractionResponseData{
				Embeds:     []*discordgo.MessageEmbed{{Description: text, Color: color}},
				Components: []discordgo.MessageComponent{},
			},
		})
		if err != nil {
			b.log.Error("updating delete prompt", "err", err)
		}
	}
	if parts[2] != a.UserID {
		b.respondError(i, &service.UserError{Msg: "Only the person who ran the command can use these buttons."})
		return
	}
	if parts[0] == "cancel" {
		update("Deletion cancelled.", colorNeutral)
		return
	}
	habitID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return
	}
	h, err := b.svc.DeleteHabit(ctx, a, habitID)
	if err != nil {
		if service.IsUserError(err) {
			update("⚠️ "+err.Error(), colorError)
		} else {
			b.log.Error("deleting habit", "err", err)
			update("⚠️ Something went wrong deleting the habit.", colorError)
		}
		return
	}
	b.log.Info("habit deleted", "guild", a.GuildID, "habit", h.Name, "by", a.UserID)
	update(fmt.Sprintf("🗑️ **%s** and all its data were deleted.", h.Name), colorNeutral)
}
