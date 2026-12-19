package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/PHPCraftdream/cc-go-proxy/internal/config/peak"
	"github.com/PHPCraftdream/cc-go-proxy/internal/home"
	"github.com/PHPCraftdream/cc-go-proxy/internal/promptedit"
	ktav "github.com/ktav-lang/golang/pure"
)

// ConfigFileEnv overrides the Ktav config file location.
const ConfigFileEnv = "CCGP_CONFIG"

// Provider types.
const (
	ProviderTypeCodexAPI = "codex_api" // OpenAI-compatible API with an API key (Chat Completions)
	// ProviderTypeAnthropicCompat is an endpoint that speaks the Anthropic
	// Messages API (z.ai and others): requests are forwarded unconverted.
	ProviderTypeAnthropicCompat = "anthropic_compat"
	ProviderTypeCodex           = "codex" // ChatGPT subscription via OAuth, Responses API
	// ProviderTypeClaude is the real Claude Code with its own login: nothing goes
	// through the proxy, ccgp only keeps a clean config dir for the profile.
	ProviderTypeClaude = "claude"
	// ProviderTypeClaudeAPI is the real Claude Code on the Claude Platform with an API key
	// of its own (and optionally another server): nothing goes through the proxy.
	ProviderTypeClaudeAPI = "claude_api"
)

// OfficialAnthropicURL is the server of a claude_api provider without a base_url.
const OfficialAnthropicURL = "https://api.anthropic.com"

// IsOwnType reports whether a provider type runs the real Claude Code, so its
// profiles do not go through ccgp (no URL token, models, proxy or peak hours).
func IsOwnType(t string) bool {
	return t == ProviderTypeClaude || t == ProviderTypeClaudeAPI
}

// EffectiveBaseURL is the server a provider talks to: its base_url, or for
// claude_api without one the official Anthropic API.
func (p *Provider) EffectiveBaseURL() string {
	if p.BaseURL == "" && p.Type == ProviderTypeClaudeAPI {
		return OfficialAnthropicURL
	}
	return p.BaseURL
}

// legacyTypeOpenAI is the former name of ProviderTypeCodexAPI.
const legacyTypeOpenAI = "openai"

// reservedProfiles are names a profile must not use: "claude" is the
// endpoint name of the user's own Claude Code directory in
// `ccgp --send claude <profile>` (and --import/--export).
var reservedProfiles = map[string]bool{
	"claude": true,
}

// ModelRule maps Claude model names matching a glob to a backend model and
// states that model's context size.
type ModelRule struct {
	Match string `json:"match"`
	Model string `json:"model"`
	// ContextWindow is the backend model's context size in tokens (0: unknown).
	ContextWindow int64 `json:"context_window"`
}

// PeakWindow is one window of a provider's peak hours (see package peak).
type PeakWindow = peak.Window

// Provider is an upstream backend.
type Provider struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	BaseURL string `json:"base_url"`
	// APIKeyEnv names an env var holding the key; otherwise the creds store is used.
	APIKeyEnv string `json:"api_key_env"`
	// EffortMap rewrites Claude Code's effort level (output_config.effort) for
	// providers that support fewer levels, e.g. {medium: high, xhigh: max}.
	// Levels not listed pass through. Only used by anthropic_compat.
	EffortMap map[string]string `json:"effort_map"`
	// Peak are the provider's peak hours: requests of its profiles are refused
	// during them (see PeakSchedule). PeakTZ is the zone they are given in; "": the
	// machine's own.
	Peak   []peak.Window `json:"peak"`
	PeakTZ string        `json:"peak_tz"`
	// Proxy overrides connections.proxy for every profile of this provider (a
	// profile's own proxy still wins): a proxy URL, or "none" for no proxy.
	// Absent: the global setting applies.
	Proxy string `json:"proxy"`
}

// Profile binds a URL token (managed in creds) to a provider and model mapping.
type Profile struct {
	Name         string `json:"name"`
	Provider     string `json:"provider"`
	DefaultModel string `json:"default_model"`
	// ContextWindow overrides the context size derived from the rules
	// (see EffectiveContextWindow); 0: derive.
	ContextWindow int64 `json:"context_window"`
	// CompactPercent lowers the point (percent of the context window) where Claude
	// Code compacts; 0 keeps its default (about 83%).
	CompactPercent int64 `json:"compact_percent"`
	// Proxy overrides connections.proxy for this profile: a proxy URL, or
	// "none" for no proxy. Absent: the global setting applies.
	Proxy      string            `json:"proxy"`
	Models     []ModelRule       `json:"models"`
	SpeedRules map[string]string `json:"speed_rules"`
	// PromptDrop names the instructions of Claude Code's prompts that ccgp
	// removes from this profile's requests (see promptedit).
	PromptDrop []string `json:"prompt_drop"`
}

// File is the Ktav config file shape.
type File = fileConfig

// fileConfig is the Ktav config file shape.
type fileConfig struct {
	Listen struct {
		Host      string `json:"host"`
		Port      int64  `json:"port"`
		MaxBodyMB int64  `json:"max_body_mb"`
	} `json:"listen"`
	Connections struct {
		Active int64  `json:"active"`
		Total  int64  `json:"total"`
		Proxy  string `json:"proxy"`
	} `json:"connections"`
	Codex struct {
		ClientVersion string `json:"client_version"`
	} `json:"codex"`
	Providers []Provider `json:"providers"`
	Profiles  []Profile  `json:"profiles"`
}

// DefaultConfigPath returns <UserConfigDir>/cc-go-proxy/config.ktav, or
// config.ktav in the home directory.
func DefaultConfigPath() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.ktav"), nil
}

// configFilePath resolves the config path; explicit reports whether it was set via env.
func configFilePath() (p string, explicit bool, err error) {
	if p := os.Getenv(ConfigFileEnv); p != "" {
		return p, true, nil
	}
	p, err = DefaultConfigPath()
	return p, false, err
}

// LoadFile parses and validates a Ktav config file. Missing file returns (nil, nil).
func LoadFile(p string) (*File, error) {
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var fc fileConfig
	if err := ktav.LoadsInto(string(data), &fc); err != nil {
		return nil, fmt.Errorf("parse %s: %w (hint: write numeric-looking strings as `key:: value`)", p, err)
	}
	for i := range fc.Providers {
		// "openai" is the former name of codex_api; old configs keep working.
		if fc.Providers[i].Type == legacyTypeOpenAI {
			fc.Providers[i].Type = ProviderTypeCodexAPI
		}
	}
	if err := fc.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	return &fc, nil
}

func (fc *fileConfig) validate() error {
	if mb := fc.Listen.MaxBodyMB; mb < 0 || mb > maxBodyMBLimit {
		return fmt.Errorf("listen.max_body_mb must be 0-%d (0: default %d)", maxBodyMBLimit, DefaultMaxBodyMB)
	}
	if err := validateConnections(fc.Connections.Active, fc.Connections.Total, fc.Connections.Proxy); err != nil {
		return err
	}
	if v := fc.Codex.ClientVersion; v != "" && !ValidClientVersion(v) {
		return fmt.Errorf("codex.client_version must be MAJOR.MINOR.PATCH, got %q", v)
	}
	providers := map[string]string{}
	for i, pr := range fc.Providers {
		if pr.Name == "" {
			return fmt.Errorf("providers[%d]: name is required", i)
		}
		if _, dup := providers[pr.Name]; dup {
			return fmt.Errorf("providers[%d]: duplicate name %q", i, pr.Name)
		}
		switch pr.Type {
		case ProviderTypeCodex, ProviderTypeCodexAPI:
		case ProviderTypeClaude:
			if pr.BaseURL != "" || pr.APIKeyEnv != "" || len(pr.EffortMap) > 0 || pr.Proxy != "" {
				return fmt.Errorf("provider %q: type %q takes no base_url, api_key_env, effort_map or proxy (it signs in inside Claude Code)", pr.Name, pr.Type)
			}
		case ProviderTypeClaudeAPI:
			if len(pr.EffortMap) > 0 || pr.Proxy != "" {
				return fmt.Errorf("provider %q: type %q takes no effort_map or proxy (Claude Code talks to the server itself)", pr.Name, pr.Type)
			}
			if u, err := url.Parse(pr.BaseURL); pr.BaseURL != "" && (err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "") {
				return fmt.Errorf("provider %q: base_url must be an http(s) URL, got %q", pr.Name, pr.BaseURL)
			}
		case ProviderTypeAnthropicCompat:
			if pr.BaseURL == "" {
				return fmt.Errorf("provider %q: base_url is required for type %q", pr.Name, pr.Type)
			}
		default:
			return fmt.Errorf("provider %q: type must be %q, %q, %q, %q or %q", pr.Name, ProviderTypeCodex, ProviderTypeCodexAPI, ProviderTypeAnthropicCompat, ProviderTypeClaude, ProviderTypeClaudeAPI)
		}
		if err := validatePeak(pr); err != nil {
			return err
		}
		if err := CheckProviderProxy(pr.Name, pr.Proxy); err != nil {
			return err
		}
		providers[pr.Name] = pr.Type
	}
	profiles := map[string]bool{}
	for i, pf := range fc.Profiles {
		if pf.Name == "" {
			return fmt.Errorf("profiles[%d]: name is required", i)
		}
		if profiles[pf.Name] {
			return fmt.Errorf("profiles[%d]: duplicate name %q", i, pf.Name)
		}
		if pf.ContextWindow < 0 {
			return fmt.Errorf("profile %q: context_window must not be negative", pf.Name)
		}
		if pf.CompactPercent < 0 || pf.CompactPercent > 100 {
			return fmt.Errorf("profile %q: compact_percent must be 0-100", pf.Name)
		}
		if err := CheckProfileProxy(pf.Name, pf.Proxy); err != nil {
			return err
		}
		for family, speed := range pf.SpeedRules {
			if !ValidSpeedFamily(family) || (speed != SpeedFast && speed != SpeedStandard) {
				return fmt.Errorf("profile %q: invalid speed rule %q: %q", pf.Name, family, speed)
			}
		}
		if reservedProfiles[pf.Name] {
			return fmt.Errorf("profiles[%d]: %q is a reserved profile name (claude is the ccgp --send endpoint)", i, pf.Name)
		}
		ptype, known := providers[pf.Provider]
		if !known {
			return fmt.Errorf("profile %q: unknown provider %q", pf.Name, pf.Provider)
		}
		if IsOwnType(ptype) && (pf.Proxy != "" || len(pf.Models) > 0 || pf.DefaultModel != "" || pf.ContextWindow != 0 || pf.CompactPercent != 0 || len(pf.PromptDrop) > 0) {
			return fmt.Errorf("profile %q: a %q profile does not go through ccgp, so proxy, models, default_model, context_window, compact_percent and prompt_drop do not apply", pf.Name, ptype)
		}
		for _, name := range pf.PromptDrop {
			if !promptedit.Valid(name) {
				return fmt.Errorf("profile %q: prompt_drop has no edit %q (%s)", pf.Name, name, strings.Join(promptedit.Names(), ", "))
			}
		}
		if ptype != ProviderTypeCodex && len(pf.SpeedRules) > 0 {
			return fmt.Errorf("profile %q: speed_rules require a codex provider", pf.Name)
		}
		for j, r := range pf.Models {
			if r.Match == "" || r.Model == "" {
				return fmt.Errorf("profile %q: models[%d]: match and model are required", pf.Name, j)
			}
			if r.ContextWindow < 0 {
				return fmt.Errorf("profile %q: models[%d]: context_window must not be negative", pf.Name, j)
			}
			if _, err := path.Match(strings.ToLower(r.Match), ""); err != nil {
				return fmt.Errorf("profile %q: models[%d]: bad pattern %q: %w", pf.Name, j, r.Match, err)
			}
		}
		profiles[pf.Name] = true
	}
	return nil
}

// applyFile fills cfg from fc; HOST/PORT from env win.
func applyFile(cfg *Config, fc *fileConfig) {
	if os.Getenv("HOST") == "" && fc.Listen.Host != "" {
		cfg.Host = fc.Listen.Host
	}
	if os.Getenv("PORT") == "" && fc.Listen.Port != 0 {
		cfg.Port = strconv.FormatInt(fc.Listen.Port, 10)
	}
	if fc.Listen.MaxBodyMB != 0 {
		cfg.MaxBodyMB = fc.Listen.MaxBodyMB
	}
	cfg.ConnectionsActive, cfg.ConnectionsTotal = fc.Connections.Active, fc.Connections.Total
	cfg.ConnectionsProxy = fc.Connections.Proxy
	cfg.CodexClientVersionSet = fc.Codex.ClientVersion
	cfg.Providers = map[string]*Provider{}
	for i := range fc.Providers {
		p := fc.Providers[i]
		if p.Type == ProviderTypeCodexAPI && p.BaseURL == "" {
			p.BaseURL = "https://api.openai.com/v1"
		}
		cfg.Providers[p.Name] = &p
	}
	cfg.Profiles = map[string]*Profile{}
	for i := range fc.Profiles {
		p := fc.Profiles[i]
		cfg.Profiles[p.Name] = &p
	}
}

// ForProfile returns a per-request copy routed to the profile's provider.
// apiKey is used for openai providers.
func (c *Config) ForProfile(profile string, apiKey string) (*Config, error) {
	pf, ok := c.Profiles[profile]
	if !ok {
		return nil, fmt.Errorf("unknown profile %q", profile)
	}
	pr := c.Providers[pf.Provider]
	out := *c
	out.Profile = pf.Name
	out.ProviderName = pr.Name
	out.ProviderType = pr.Type
	out.ModelRules = pf.Models
	out.DefaultModel = pf.DefaultModel
	// Tier env overrides apply only in env-only mode.
	out.OpusModel, out.SonnetModel, out.HaikuModel = "", "", ""
	if pr.Type == ProviderTypeCodexAPI || pr.Type == ProviderTypeAnthropicCompat {
		out.OpenAIBaseURL = pr.BaseURL
		out.OpenAIAPIKey = apiKey
	}
	return &out, nil
}

// ResolveModel applies ordered rules, then default_model. ok=false: no match.
func (c *Config) ResolveModel(claudeModel string) (model string, ok bool) {
	name := strings.ToLower(claudeModel)
	for _, r := range c.ModelRules {
		if matched, _ := path.Match(strings.ToLower(r.Match), name); matched {
			return r.Model, true
		}
	}
	if c.DefaultModel != "" {
		return c.DefaultModel, true
	}
	return "", false
}

// EffectiveContextWindow is the fallback context size (tokens) of a profile:
// its own context_window when set, else the smallest window among its rules,
// the only value that is safe for every model the profile can route to.
// 0: unknown.
func (p *Profile) EffectiveContextWindow() int64 {
	if p == nil {
		return 0
	}
	if p.ContextWindow > 0 {
		return p.ContextWindow
	}
	var w int64
	for _, r := range p.Models {
		if r.ContextWindow > 0 && (w == 0 || r.ContextWindow < w) {
			w = r.ContextWindow
		}
	}
	return w
}

// ContextWindowFor is the context size (tokens) of the backend model that
// serves the session's main Claude model name (e.g. "sonnet", "claude-opus-5-5"):
// the profile's own context_window when set, else the window of the first
// matching rule, else the smallest rule window. 0: unknown.
func (p *Profile) ContextWindowFor(claudeModel string) int64 {
	if p == nil {
		return 0
	}
	if p.ContextWindow > 0 {
		return p.ContextWindow
	}
	name := strings.ToLower(claudeModel)
	for _, r := range p.Models {
		if ok, _ := path.Match(strings.ToLower(r.Match), name); ok {
			if r.ContextWindow > 0 {
				return r.ContextWindow
			}
			break
		}
	}
	return p.EffectiveContextWindow()
}

// PeakSchedule is the provider's peak hours; nil when it has none.
func (p *Provider) PeakSchedule() (*peak.Schedule, error) {
	return peak.NewSchedule(p.Peak, p.PeakTZ)
}

// validatePeak checks a provider's peak settings for the loader.
func validatePeak(pr Provider) error {
	if IsOwnType(pr.Type) {
		if len(pr.Peak) > 0 || pr.PeakTZ != "" {
			return fmt.Errorf("provider %q: type %q takes no peak hours (it does not go through ccgp)", pr.Name, pr.Type)
		}
		return nil
	}
	if _, err := pr.PeakSchedule(); err != nil {
		return fmt.Errorf("provider %q: %w", pr.Name, err)
	}
	return nil
}

// ReservedProfile reports whether name may not be a profile name.
func ReservedProfile(name string) bool { return reservedProfiles[name] }
