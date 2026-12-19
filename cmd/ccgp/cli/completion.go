package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/PHPCraftdream/cc-go-proxy/cmd/ccgp/common"
	"github.com/PHPCraftdream/cc-go-proxy/cmd/ccgp/prompt"
	"github.com/PHPCraftdream/cc-go-proxy/cmd/ccgp/sess"
	"github.com/PHPCraftdream/cc-go-proxy/cmd/ccgp/tune"
	"github.com/PHPCraftdream/cc-go-proxy/internal/config"
	"github.com/PHPCraftdream/cc-go-proxy/internal/config/cfgedit"
	"github.com/PHPCraftdream/cc-go-proxy/internal/home"
	"github.com/PHPCraftdream/cc-go-proxy/internal/promptedit"
)

// emptyWord stands for an empty word being completed: Windows PowerShell 5.1
// drops empty arguments of native commands.
const emptyWord = "__ccgp_empty__"

const completionUsage = `usage: ccgp --completion bash|zsh|powershell

  bash        source <(ccgp --completion bash)
  zsh         source <(ccgp --completion zsh)
  powershell  ccgp --completion powershell | Out-String | Invoke-Expression

Put the line in your shell profile to keep it`

func completionCmd(args []string) error {
	if len(args) != 1 {
		return errors.New(completionUsage)
	}
	switch args[0] {
	case "bash":
		fmt.Print(bashScript)
	case "zsh":
		fmt.Print(zshScript)
	case "powershell":
		fmt.Print(powershellScript)
	default:
		return errors.New(completionUsage)
	}
	return nil
}

const bashScript = `_ccgp_complete() {
  local IFS=$'\n'
  COMPREPLY=($("${COMP_WORDS[0]}" --complete "${COMP_WORDS[@]:0:COMP_CWORD+1}" 2>/dev/null))
}
complete -F _ccgp_complete ccgp ccgpy
`

const zshScript = `#compdef ccgp ccgpy
_ccgp_complete() {
  local -a candidates
  candidates=("${(@f)$("$words[1]" --complete "${(@)words[1,CURRENT]}" 2>/dev/null)}")
  candidates=(${candidates:#})
  (( ${#candidates} )) && compadd -- "${candidates[@]}"
}
if (( $+functions[compdef] )); then compdef _ccgp_complete ccgp ccgpy; fi
`

const powershellScript = `Register-ArgumentCompleter -Native -CommandName ccgp, ccgpy -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)
    $words = @($commandAst.CommandElements | ForEach-Object { $_.ToString() })
    if ($wordToComplete -eq '') { $words += '` + emptyWord + `' }
    & $words[0] --complete @words 2>$null | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`

// CompletionNames supplies the configured names, loaded only when needed.
type CompletionNames struct {
	Profiles  func() []string
	Providers func() []string
}

// completeCmd implements the hidden `--complete <prog> <word>...`: prints the
// candidates for the last word, one per line. It never fails and never
// creates a config, so a broken setup cannot spew errors into the prompt.
func completeCmd(args []string) error {
	if len(args) == 0 {
		return nil
	}
	// Names come from the home the typed flags choose; nothing is created.
	if len(args) > 2 {
		if opt, _, err := home.Parse(args[1 : len(args)-1]); err == nil {
			_ = opt.Use(false)
		}
	}
	for _, c := range CompleteWords(args, configNames()) {
		fmt.Println(c)
	}
	return nil
}

// configNames reads profile and provider names from the config, once and
// quietly: any error gives no names.
func configNames() CompletionNames {
	var (
		once sync.Once
		cfg  *config.Config
	)
	get := func() *config.Config {
		once.Do(func() {
			if c, err := config.Load(); err == nil {
				cfg = c
			}
		})
		return cfg
	}
	return CompletionNames{
		Profiles: func() []string {
			if c := get(); c != nil {
				return common.SortedKeys(c.Profiles)
			}
			return nil
		},
		Providers: func() []string {
			if c := get(); c != nil {
				return common.SortedKeys(c.Providers)
			}
			return nil
		},
	}
}

// completeWords returns the sorted candidates for the last of words, where
// words[0] is the program (ccgp or ccgpy) as the shell typed it.
func CompleteWords(words []string, n CompletionNames) []string {
	prog := strings.ToLower(strings.TrimSuffix(filepath.Base(words[0]), ".exe"))
	rest := append([]string(nil), words[1:]...)
	if len(rest) == 0 {
		return nil
	}
	cur := rest[len(rest)-1]
	if cur == emptyWord {
		cur = ""
	}
	prior := rest[:len(rest)-1]

	// Home flags come first; after --home the shell completes the directory.
	opt, prior, err := home.Parse(prior)
	if err != nil {
		return nil
	}
	var flags []string
	if !opt.Any() {
		flags = []string{"--local", "--home"}
	}

	var all []string
	switch {
	case prog == "ccgpy":
		// ccgpy [--local|--home <dir>] <profile> <claude args...>
		if len(prior) == 0 {
			all = append(flags, call(n.Profiles)...)
		}
	case len(prior) == 0:
		all = append(append(flags, commandNames()...), call(n.Profiles)...)
	case !strings.HasPrefix(prior[0], "-"):
		// A profile run: the rest belongs to claude.
	default:
		all = commandCandidates(prior[0], prior[1:], n)
	}

	seen := map[string]bool{}
	var out []string
	for _, c := range all {
		if strings.HasPrefix(c, cur) && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

func call(f func() []string) []string {
	if f == nil {
		return nil
	}
	return f()
}

// commandNames lists the visible commands of the table.
func commandNames() []string {
	var out []string
	for _, c := range Commands() {
		if !c.Hidden {
			out = append(out, c.Name)
		}
	}
	return out
}

// commandCandidates offers what can follow `ccgp <cmd> <sub...>`.
func commandCandidates(cmd string, sub []string, n CompletionNames) []string {
	prev := ""
	if len(sub) > 0 {
		prev = sub[len(sub)-1]
	}
	switch cmd {
	case "--status":
		return []string{"--json"}
	case "--logs":
		return []string{"-f", "-n"}
	case "--serve":
		return []string{"-d", "-s"}
	case "--doctor":
		return []string{"--offline", "--json"}
	case "--update":
		return []string{"--check"}
	case "--config":
		if len(sub) == 0 {
			return []string{"reset"}
		}
	case "--connections":
		switch prev {
		case "active", "total":
			return nil
		case "proxy":
			return []string{"off", "none", "inherit", "socks5://", "http://"}
		case "profile":
			return call(n.Profiles)
		case "provider":
			return call(n.Providers)
		}
		if len(sub) >= 2 && sub[len(sub)-2] == "proxy" {
			return []string{"provider", "profile"}
		}
		return []string{"active", "total", "proxy", "--json"}
	case "--interactive", "-i":
		return nil
	case "--prompt":
		switch len(sub) {
		case 0:
			return call(n.Profiles)
		case 1:
			return prompt.Verbs
		case 2:
			return promptedit.Names()
		}
	case "--speed":
		switch len(sub) {
		case 0:
			return call(n.Profiles)
		case 1:
			return tune.SpeedFamilies
		case 2:
			return []string{"fast", "standard", "unset", "inherit"}
		}
	case "--peak":
		switch {
		case len(sub) == 0:
			return append(call(n.Providers), "--json")
		case len(sub) == 1:
			return []string{"set", "add", "rm", "tz", "clear", "pause", "resume", "--json"}
		case sub[1] == "tz":
			return []string{"local", "UTC", "Asia/Shanghai", "+08:00"}
		case sub[1] == "set" || sub[1] == "add":
			return []string{"mon-fri", "sat,sun"}
		}
	case "--completion":
		if len(sub) == 0 {
			return []string{"bash", "zsh", "powershell"}
		}
	case "--login":
		return append(call(n.Providers), "--device")
	case "--logout":
		return append(call(n.Providers), "--yes")
	case "--models":
		return append(call(n.Profiles), "apply", "--json", "-v", "--verbose")
	case "--which":
		if len(sub) == 0 {
			return call(n.Profiles)
		}
		return []string{"--json"}
	case "--import", "--export":
		if len(sub) == 0 {
			return append(call(n.Profiles), sess.SessionVerbs...)
		}
		return sess.SessionVerbs
	case "--send":
		if len(sub) < 2 {
			return append(call(n.Profiles), append([]string{"claude"}, sess.SessionVerbs...)...)
		}
		return sess.SessionVerbs
	case "--profile":
		return profileCandidates(sub, prev, n)
	case "--provider":
		return providerCandidates(sub, n)
	}
	return nil
}

// profileCandidates completes `ccgp --profile <add|list|rm> ...`.
func profileCandidates(sub []string, prev string, n CompletionNames) []string {
	if len(sub) == 0 {
		return []string{"add", "list", "rm", "set", "unset"}
	}
	switch sub[0] {
	case "add":
		switch prev {
		case "--like":
			return call(n.Profiles)
		case "--provider":
			return call(n.Providers)
		case "--type":
			return []string{"codex", "codex_api", "anthropic_compat", "claude", "claude_api"}
		}
		return []string{"--like", "--provider", "--type", "--base-url", "--model", "--window"}
	case "list":
		return []string{"--json"}
	case "rm":
		return append(call(n.Profiles), "--yes", "--purge")
	case "set", "unset":
		switch len(sub) {
		case 1:
			return call(n.Profiles)
		case 2:
			if sub[0] == "unset" {
				return []string{"default_model", "context_window", "compact_percent"}
			}
			return cfgedit.ProfileKeys()
		case 3:
			if sub[0] == "set" && sub[2] == "provider" {
				return call(n.Providers)
			}
		}
	}
	return nil
}

// providerCandidates completes `ccgp --provider [NAME] [--json] | set|unset NAME KEY [VALUE]`.
func providerCandidates(sub []string, n CompletionNames) []string {
	if len(sub) == 0 {
		return append(call(n.Providers), "set", "unset", "--json")
	}
	if sub[0] == "set" || sub[0] == "unset" {
		switch len(sub) {
		case 1:
			return call(n.Providers)
		case 2:
			return cfgedit.ProviderKeys()
		}
		return nil
	}
	return []string{"--json"}
}
