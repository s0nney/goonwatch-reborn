package bot

import (
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

// Every registered command and subcommand must be documented in /helpwatch.
func TestHelpCoversAllCommands(t *testing.T) {
	var all []string
	for _, s := range helpSections {
		all = append(all, s.lines...)
	}
	doc := strings.Join(all, "\n")
	for _, c := range commands {
		subs := 0
		for _, o := range c.Options {
			if o.Type == discordgo.ApplicationCommandOptionSubCommand {
				subs++
				want := "`/" + c.Name + " " + o.Name
				if !strings.Contains(doc, want) {
					t.Errorf("/helpwatch is missing %s`", want)
				}
			}
		}
		if subs == 0 && !strings.Contains(doc, "`/"+c.Name+"`") && !strings.Contains(doc, "`/"+c.Name+" ") {
			t.Errorf("/helpwatch is missing /%s", c.Name)
		}
	}
}

// Discord limits: field value <= 1024, title <= 256, description <= 4096, total <= 6000.
func TestHelpEmbedWithinLimits(t *testing.T) {
	e := helpEmbed()
	total := len([]rune(e.Title)) + len([]rune(e.Description)) + len([]rune(e.Footer.Text))
	if len([]rune(e.Description)) > 4096 {
		t.Error("description too long")
	}
	if len(e.Fields) > 25 {
		t.Error("too many fields")
	}
	for _, f := range e.Fields {
		if n := len([]rune(f.Value)); n > 1024 {
			t.Errorf("field %q is %d chars (max 1024)", f.Name, n)
		}
		total += len([]rune(f.Name)) + len([]rune(f.Value))
	}
	if total > 6000 {
		t.Errorf("embed is %d chars (max 6000)", total)
	}
}
