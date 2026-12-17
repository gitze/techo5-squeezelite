//go:build linux

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// textIDs are the text entities; each is the settings key of the same name.
var textIDs = []string{"server", "name"}

func textFile() string { return filepath.Join(os.Getenv("TECHO5_ADDON_STATE"), "texts.json") }

// loadTexts reads what was set in Home Assistant: the texts, and "player", which is "off" while the player is
// switched off; a missing or broken file is no texts.
func loadTexts() map[string]string {
	t := map[string]string{}
	if b, err := os.ReadFile(textFile()); err == nil {
		_ = json.Unmarshal(b, &t)
	}
	return t
}

func saveTexts(t map[string]string) error {
	b, err := json.Marshal(t)
	if err != nil {
		return err
	}
	return os.WriteFile(textFile(), b, 0o600)
}

// overlay is the settings with the texts typed in Home Assistant on top; an empty text leaves the setting.
func overlay(settings map[string]any, texts map[string]string) map[string]any {
	v := map[string]any{}
	for k, s := range settings {
		v[k] = s
	}
	for _, id := range textIDs {
		if s := strings.TrimSpace(texts[id]); s != "" {
			v[id] = s
		}
	}
	return v
}
