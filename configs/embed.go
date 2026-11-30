package configs

import (
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

//go:embed model-aliases.json
var defaultModelAliasesJSON []byte

// LoadModelAliases returns built-in aliases merged with optional ~/.asq/model-aliases.json overrides.
func LoadModelAliases() map[string]string {
	aliases := make(map[string]string, 64)
	var base map[string]string
	if err := json.Unmarshal(defaultModelAliasesJSON, &base); err == nil {
		for k, v := range base {
			aliases[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}

	if home, err := os.UserHomeDir(); err == nil && home != "" {
		overridePath := filepath.Join(home, ".asq", "model-aliases.json")
		if raw, err := os.ReadFile(overridePath); err == nil {
			var extra map[string]string
			if err := json.Unmarshal(raw, &extra); err == nil {
				for k, v := range extra {
					aliases[strings.ToLower(strings.TrimSpace(k))] = v
				}
			}
		}
	}
	return aliases
}
