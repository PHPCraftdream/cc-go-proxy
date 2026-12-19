package cfgedit

import (
	"fmt"
	"strings"

	"github.com/PHPCraftdream/cc-go-proxy/internal/config"
	"github.com/PHPCraftdream/cc-go-proxy/internal/config/cfgtext"
	"github.com/PHPCraftdream/cc-go-proxy/internal/config/peak"
	"github.com/PHPCraftdream/cc-go-proxy/internal/proxydial"
	ktav "github.com/ktav-lang/golang/pure"
)

// SetConnectionsText sets connections.active or connections.total.
func SetConnectionsText(text, key string, value int64) (string, error) {
	if key != "active" && key != "total" {
		return "", fmt.Errorf("unknown connections setting %q (active or total)", key)
	}
	return setGlobal(text, "connections", key, value)
}

// SetConnectionsProxyText removes the global proxy when proxy is empty.
func SetConnectionsProxyText(text, proxy string) (string, error) {
	if proxy == "" {
		return setGlobal(text, "connections", "proxy", nil)
	}
	if _, err := proxydial.Parse(proxy); err != nil {
		return "", err
	}
	return setGlobal(text, "connections", "proxy", proxy)
}

// Dotted keys have no enclosing block in which Ktav can insert a sibling.
func setGlobal(text, section, key string, value any) (string, error) {
	var root map[string]any
	if err := ktav.LoadsInto(text, &root); err != nil {
		return "", err
	}
	obj, _ := root[section].(map[string]any)
	_, exists := obj[key]
	lines := strings.Split(text, "\n")
	last := -1
	for i, line := range lines {
		k, _, ok := cfgtext.KeyValue(line)
		if !ok || cfgtext.IndentOf(line) != "" {
			continue
		}
		if k == section {
			return setMember(text, []string{section}, obj, key, value)
		}
		if strings.HasPrefix(k, "listen.") || strings.HasPrefix(k, "connections.") || strings.HasPrefix(k, section+".") {
			last = i
		}
	}
	if exists || value == nil {
		// Removing the only dotted key would otherwise leave an empty object.
		if value == nil && exists && len(obj) == 1 {
			out, err := ktav.RemoveValueSegments(text, []string{section, key})
			if err != nil {
				return "", err
			}
			return ktav.RemoveValueSegments(out, []string{section})
		}
		return setMember(text, []string{section}, obj, key, value)
	}
	sep := ": "
	if section == "codex" {
		sep = ":: "
	}
	line := section + "." + key + sep + fmt.Sprint(value)
	if cfgtext.DominantCRLF(lines) {
		line += "\r"
	}
	at := last + 1
	if last < 0 {
		for at < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[at]), "#") {
			at++
		}
	}
	return strings.Join(append(append(lines[:at:at], line), lines[at:]...), "\n"), nil
}

// SetProfileProxyText removes the profile override when proxy is empty.
func SetProfileProxyText(text, profile, proxy string) (string, error) {
	if proxy != "" && proxy != config.ProxyNone {
		if _, err := proxydial.Parse(proxy); err != nil {
			return "", err
		}
	}
	return setNamedKey(text, "profiles", profile, "proxy", proxy)
}

// SetProfileSpeedText edits one family rule; empty speed removes it.
// Use with EditFile to validate and persist the resulting config.
func SetProfileSpeedText(text, profile, family, speed string) (string, error) {
	if !config.ValidSpeedFamily(family) {
		return "", fmt.Errorf("invalid speed family %q", family)
	}
	if speed != "" && speed != config.SpeedFast && speed != config.SpeedStandard {
		return "", fmt.Errorf("invalid speed %q", speed)
	}
	path, obj, err := namedObject(text, "profiles", profile)
	if err != nil {
		return "", err
	}
	raw, exists := obj["speed_rules"]
	if !exists {
		if speed == "" {
			return text, nil
		}
		return setMember(text, path, obj, "speed_rules", map[string]string{family: speed})
	}
	rules, ok := raw.(map[string]any)
	if !ok {
		return "", fmt.Errorf("profile %q: speed_rules must be an object", profile)
	}
	if speed != "" {
		return setMember(text, append(path, "speed_rules"), rules, family, speed)
	}
	if _, exists := rules[family]; !exists {
		return text, nil
	}
	if len(rules) > 1 {
		return ktav.RemoveValueSegments(text, append(path, "speed_rules", family))
	}
	out, err := ktav.RemoveValueSegments(text, append(path, "speed_rules"))
	if err == nil {
		return out, nil
	}
	// Ktav refuses to remove an object containing comments. Keep those lines.
	lines := strings.Split(text, "\n")
	open, end, _, lookupErr := cfgtext.FindProfileObject(lines, profile)
	if lookupErr == nil {
		for i := open + 1; i < end; i++ {
			if k, v, ok := cfgtext.KeyValue(lines[i]); ok && k == "speed_rules" && v == "{" {
				var comments []string
				found := false
				for j := i + 1; j < end; j++ {
					line := strings.TrimSpace(lines[j])
					k, _, _ := cfgtext.KeyValue(line)
					switch {
					case line == "" || strings.HasPrefix(line, "##"):
						comments = append(comments, lines[j])
					case k == family && !found:
						found = true
					case line == "}" && found && len(comments) > 0:
						return strings.Join(append(append(lines[:i:i], comments...), lines[j+1:]...), "\n"), nil
					default:
						return "", err
					}
				}
			}
		}
	}
	return "", err
}

// CodexClientVersionText reads both dotted keys and object members.
func CodexClientVersionText(text string) (string, bool) {
	var doc struct {
		Codex map[string]any `json:"codex"`
	}
	if ktav.LoadsInto(text, &doc) != nil {
		return "", false
	}
	v, ok := doc.Codex["client_version"].(string)
	return v, ok
}

// SetCodexClientVersionText raises the client version without lowering it.
func SetCodexClientVersionText(text, v string) (string, error) {
	if !config.ValidClientVersion(v) {
		return "", fmt.Errorf("invalid Codex client version %q (MAJOR.MINOR.PATCH)", v)
	}
	if cur, ok := CodexClientVersionText(text); ok && config.ValidClientVersion(cur) && config.CompareClientVersions(v, cur) <= 0 {
		return text, nil
	}
	return setGlobal(text, "codex", "client_version", v)
}

// RaiseCodexClientVersion raises `codex.client_version` in the config file to v
// (never lowers it). It returns the version the file held before ("" when it
// had none) and whether the file changed.
func RaiseCodexClientVersion(path, v string) (from string, changed bool, err error) {
	backup, err := EditFile(path, func(text string) (string, error) {
		from, _ = CodexClientVersionText(text)
		return SetCodexClientVersionText(text, v)
	})
	return from, backup != "", err
}

// SeedCodexClientVersion writes the built-in default into a config that has a
// codex provider but no `codex.client_version` yet; from then on the config's
// value is the one used. A no-op in env-only mode.
func SeedCodexClientVersion(cfg *config.Config) (bool, error) {
	if cfg == nil || cfg.IsEnvMode() || cfg.CodexClientVersionSet != "" || !cfg.HasCodexProvider() {
		return false, nil
	}
	_, changed, err := RaiseCodexClientVersion(cfg.ConfigFile, config.DefaultCodexClientVersion)
	if err == nil {
		cfg.CodexClientVersionSet = config.DefaultCodexClientVersion
	}
	return changed, err
}

// renderPeak renders a provider's peak settings in config.example.ktav style:
// the zone line, then the windows as objects (days is left out when empty).
func renderPeak(indent string, windows []peak.Window, tz string) []string {
	if len(windows) == 0 {
		return nil
	}
	var lines []string
	if tz != "" {
		lines = append(lines, indent+"peak_tz: "+tz)
	}
	lines = append(lines, indent+"peak: [")
	for _, w := range windows {
		lines = append(lines, indent+"    {")
		if w.Days != "" {
			lines = append(lines, indent+"        days: "+w.Days)
		}
		lines = append(lines, indent+"        from: "+w.From, indent+"        to: "+w.To, indent+"    }")
	}
	return append(lines, indent+"]")
}

// SetProviderPeakText edits only the schedule and its time zone.
func SetProviderPeakText(text, provider string, windows []peak.Window, tz string) (string, error) {
	if len(windows) == 0 {
		tz = ""
	} else if _, err := peak.NewSchedule(windows, tz); err != nil {
		return "", err
	}
	path, obj, err := namedObject(text, "providers", provider)
	if err != nil {
		return "", err
	}
	var zone any
	if tz != "" {
		zone = tz
	}
	text, err = setMember(text, path, obj, "peak_tz", zone)
	if err != nil {
		return "", err
	}
	if len(windows) == 0 {
		return setMember(text, path, obj, "peak", nil)
	}
	entries := make([]map[string]string, 0, len(windows))
	for _, w := range windows {
		entry := map[string]string{"from": w.From, "to": w.To}
		if w.Days != "" {
			entry["days"] = w.Days
		}
		entries = append(entries, entry)
	}
	return setMember(text, path, obj, "peak", entries)
}
