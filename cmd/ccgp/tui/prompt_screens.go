package tui

import (
	"bytes"
	"strings"

	"github.com/PHPCraftdream/cc-go-proxy/cmd/ccgp/common"
	"github.com/PHPCraftdream/cc-go-proxy/cmd/ccgp/prompt"
	"github.com/PHPCraftdream/cc-go-proxy/internal/promptedit"
	tea "github.com/charmbracelet/bubbletea"
)

// ---- prompt edits (ccgp --prompt) ----

// promptMenu lists the profiles that go through ccgp, to pick the one whose
// prompts get edited.
func promptMenu() *menu {
	return &menu{
		head: func(*app) string { return "Prompt edits: choose a profile" },
		info: func(a *app) string {
			var b bytes.Buffer
			prompt.List(&b, a.cfg)
			return strings.TrimSpace(b.String())
		},
		items: func(a *app) []menuItem {
			var items []menuItem
			for _, name := range common.SortedKeys(a.cfg.Profiles) {
				if _, err := prompt.Proxied(a.cfg, name); err != nil {
					continue
				}
				name := name
				items = append(items, menuItem{id: "profile", label: name, run: push(func() screen { return promptEditMenu(name) })})
			}
			return items
		},
	}
}

// promptEditMenu lists the edits of one profile; picking one flips it.
func promptEditMenu(name string) *menu {
	return &menu{
		head: func(*app) string { return "Prompt edits of " + name },
		info: func(a *app) string { return prompt.State(name, a.cfg.Profiles[name]) },
		items: func(a *app) []menuItem {
			var items []menuItem
			for _, e := range promptedit.Catalog() {
				e := e
				verb, state := "drop", "kept"
				if a.cfg.Profiles[name].Drops(e.Name) {
					verb, state = "keep", "dropped"
				}
				items = append(items, menuItem{id: "edit", label: e.Name + "  " + state + ": " + e.Desc, run: func(a *app) tea.Cmd {
					var b bytes.Buffer
					if err := prompt.Run(&b, []string{name, verb, e.Name}); err != nil {
						a.errMsg = err.Error()
						return nil
					}
					if err := a.reload(); err != nil {
						a.errMsg = err.Error()
						return nil
					}
					a.msg = strings.TrimSpace(b.String())
					return nil
				}})
			}
			return items
		},
	}
}
