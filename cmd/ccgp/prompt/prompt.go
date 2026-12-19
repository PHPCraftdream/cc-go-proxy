// Package prompt is `ccgp --prompt`: which instructions of Claude Code's own
// prompts a profile drops (see promptedit).
package prompt

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/PHPCraftdream/cc-go-proxy/cmd/ccgp/common"
	"github.com/PHPCraftdream/cc-go-proxy/internal/config"
	"github.com/PHPCraftdream/cc-go-proxy/internal/config/cfgedit"
	"github.com/PHPCraftdream/cc-go-proxy/internal/promptedit"
)

const usage = "usage: ccgp --prompt [<profile> [drop|keep <edit>]]"

// Verbs are the words that follow a profile.
var Verbs = []string{"drop", "keep"}

func Cmd(args []string) error { return Run(os.Stdout, args) }

// State says what a profile drops: "codex: drops signatures".
func State(name string, p *config.Profile) string {
	if p == nil || len(p.PromptDrop) == 0 {
		return name + ": nothing dropped"
	}
	return name + ": drops " + strings.Join(p.PromptDrop, ", ")
}

// ListEdits prints the edits with what each removes.
func ListEdits(w io.Writer) {
	for _, e := range promptedit.Catalog() {
		_, _ = fmt.Fprintf(w, "  %-18s %s\n", e.Name, e.Desc)
	}
}

// Proxied returns the profile when its requests go through ccgp: a profile of
// type claude or claude_api talks to Anthropic directly, there is nothing to edit.
func Proxied(cfg *config.Config, name string) (*config.Profile, error) {
	p, ok := cfg.Profiles[name]
	if !ok || p == nil {
		return nil, fmt.Errorf("unknown profile %q", name)
	}
	if common.IsClaudeProfile(cfg, p) {
		return nil, fmt.Errorf("profile %q is a Claude profile: it does not go through ccgp, so it has no prompt edits", name)
	}
	return p, nil
}

// List prints the edits and what each profile that goes through ccgp drops.
func List(w io.Writer, cfg *config.Config) {
	_, _ = fmt.Fprintln(w, "prompt edits (ccgp --prompt <profile> drop|keep <edit>):")
	ListEdits(w)
	found := false
	for _, name := range common.SortedKeys(cfg.Profiles) {
		p := cfg.Profiles[name]
		if common.IsClaudeProfile(cfg, p) {
			continue
		}
		_, _ = fmt.Fprintln(w, "profile "+State(name, p))
		found = true
	}
	if !found {
		_, _ = fmt.Fprintln(w, "no profile goes through ccgp")
	}
}

// Run lists the edits, shows what one profile drops, or makes it drop (or
// keep) an edit.
func Run(w io.Writer, args []string) error {
	if len(args) == 2 || len(args) > 3 {
		return errors.New(usage)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		List(w, cfg)
		return nil
	}
	name := args[0]
	p, err := Proxied(cfg, name)
	if err != nil {
		return err
	}
	if len(args) == 3 {
		verb, edit := args[1], args[2]
		if verb != "drop" && verb != "keep" {
			return errors.New(usage)
		}
		if !promptedit.Valid(edit) {
			return fmt.Errorf("unknown prompt edit %q (%s)", edit, strings.Join(promptedit.Names(), ", "))
		}
		if cfg.IsEnvMode() {
			return errors.New("no config.ktav (env-only mode): nothing to edit")
		}
		backup, err := cfgedit.EditFile(cfg.ConfigFile, func(text string) (string, error) {
			return cfgedit.SetProfilePromptDropText(text, name, edit, verb == "drop")
		})
		if err != nil {
			return err
		}
		if backup != "" {
			_, _ = fmt.Fprintf(w, "config.ktav updated (old one saved as %s)\n", backup)
		} else {
			_, _ = fmt.Fprintln(w, "config.ktav unchanged")
		}
		if cfg, err = config.Load(); err != nil {
			return err
		}
		p = cfg.Profiles[name]
	}
	_, _ = fmt.Fprintln(w, "profile "+State(name, p))
	return nil
}
