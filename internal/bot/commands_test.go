package bot

import (
	"regexp"
	"testing"

	"github.com/bwmarrin/discordgo"
)

var nameRe = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// Discord rejects the whole bulk registration if any command breaks its rules,
// so check the limits we can check offline.
func TestCommandDefinitionsValid(t *testing.T) {
	if len(commands) > 100 {
		t.Fatal("too many commands")
	}
	for _, c := range commands {
		checkName(t, c.Name, c.Description)
		checkOptions(t, c.Name, c.Options)
	}
}

func checkName(t *testing.T, name, desc string) {
	t.Helper()
	if !nameRe.MatchString(name) {
		t.Errorf("bad name %q", name)
	}
	if n := len([]rune(desc)); n < 1 || n > 100 {
		t.Errorf("%s: description length %d", name, n)
	}
}

func checkOptions(t *testing.T, path string, opts []*discordgo.ApplicationCommandOption) {
	t.Helper()
	if len(opts) > 25 {
		t.Errorf("%s: too many options", path)
	}
	seenOptional := false
	for _, o := range opts {
		p := path + " " + o.Name
		checkName(t, o.Name, o.Description)
		for _, ch := range o.Choices {
			if n := len([]rune(ch.Name)); n < 1 || n > 100 {
				t.Errorf("%s: choice name length %d", p, n)
			}
		}
		if o.Type == discordgo.ApplicationCommandOptionSubCommand {
			checkOptions(t, p, o.Options)
			continue
		}
		if o.Required && seenOptional {
			t.Errorf("%s: required option after optional", p)
		}
		if !o.Required {
			seenOptional = true
		}
	}
}
