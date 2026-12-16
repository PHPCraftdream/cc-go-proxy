package cfgedit

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/PHPCraftdream/cc-go-proxy/internal/config"
	"github.com/PHPCraftdream/cc-go-proxy/internal/config/cfgtext"
	ktav "github.com/ktav-lang/golang/pure"
)

// Scalar keys of an object that `ccgp --interactive` may set. The proxy of a
// profile and of a provider have their own editors (SetProfileProxyText,
// SetProviderProxyText), the peak hours too (SetProviderPeakText); models and
// effort_map are lists and stay hand work.
var (
	profileKeys  = []string{"default_model", "context_window", "compact_percent", "provider"}
	providerKeys = []string{"base_url", "api_key_env"}
)

// ProfileKeys and ProviderKeys are the scalar keys SetProfileKeyText and
// SetProviderKeyText take.
func ProfileKeys() []string { return append([]string(nil), profileKeys...) }

func ProviderKeys() []string { return append([]string(nil), providerKeys...) }

// SetProfileKeyText sets default_model, context_window, compact_percent or
// provider in a profile's object in config text; an empty value removes the line
// (a profile always keeps its provider).
func SetProfileKeyText(text, profile, key, value string) (string, error) {
	if !cfgtext.InList(profileKeys, key) {
		return "", fmt.Errorf("profile key %q cannot be set here (%s)", key, strings.Join(profileKeys, ", "))
	}
	if key == "provider" && strings.TrimSpace(value) == "" {
		return "", errors.New("a profile needs a provider")
	}
	return setNamedKey(text, "profiles", profile, key, value)
}

// SetProviderKeyText sets base_url or api_key_env in a provider's object in
// config text; an empty value removes the line.
func SetProviderKeyText(text, provider, key, value string) (string, error) {
	if !cfgtext.InList(providerKeys, key) {
		return "", fmt.Errorf("provider key %q cannot be set here (%s)", key, strings.Join(providerKeys, ", "))
	}
	return setNamedKey(text, "providers", provider, key, value)
}

// SetProviderProxyText sets proxy in the provider's object in config text: a
// proxy URL, config.ProxyNone, or "" to remove the line (the provider inherits the
// global proxy again).
func SetProviderProxyText(text, provider, proxy string) (string, error) {
	if err := config.CheckProviderProxy(provider, proxy); err != nil {
		return "", err
	}
	return setNamedKey(text, "providers", provider, "proxy", proxy)
}

// Names are data, not path expressions. Only the array index enters the path.
func namedObject(text, list, name string) ([]string, map[string]any, error) {
	var root map[string]any
	if err := ktav.LoadsInto(text, &root); err != nil {
		return nil, nil, err
	}
	items, _ := root[list].([]any)
	for i, item := range items {
		obj, _ := item.(map[string]any)
		if obj["name"] == name {
			return []string{list, strconv.Itoa(i)}, obj, nil
		}
	}
	return nil, nil, fmt.Errorf("%s %q not found in the config", strings.TrimSuffix(list, "s"), name)
}

// nil means unset. Avoid rewriting an absent setting or its backup.
func setMember(text string, parent []string, obj map[string]any, key string, value any) (string, error) {
	path := append(parent, key)
	_, exists := obj[key]
	if value == nil {
		if !exists {
			return text, nil
		}
		return ktav.RemoveValueSegments(text, path)
	}
	if exists {
		return ktav.EditValueSegments(text, path, value)
	}
	return ktav.InsertValueSegments(text, path, value)
}

func setNamedKey(text, list, name, key, value string) (string, error) {
	if strings.ContainsAny(value, "\r\n") {
		return "", fmt.Errorf("%s: the value must be one line", key)
	}
	path, obj, err := namedObject(text, list, name)
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	var v any
	if value != "" {
		v = value
		if key == "context_window" || key == "compact_percent" {
			v, err = strconv.ParseInt(value, 10, 64)
			if err != nil {
				return "", fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	return setMember(text, path, obj, key, v)
}
