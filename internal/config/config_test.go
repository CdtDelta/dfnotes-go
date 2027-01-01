package config

import (
	"encoding/json"
	"testing"
)

// A new installation starts on the Light theme. A config file that already
// names a theme keeps it, whatever the default is.
func TestDefaultThemeIsLight(t *testing.T) {
	if got := DefaultConfig().Theme; got != "light" {
		t.Errorf("default theme %q, want light", got)
	}

	cfg := DefaultConfig()
	if err := json.Unmarshal([]byte(`{"theme":"forensic-dark"}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != "forensic-dark" {
		t.Errorf("saved theme replaced by %q", cfg.Theme)
	}

	cfg = DefaultConfig()
	if err := json.Unmarshal([]byte(`{"backup_keep_count":3}`), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != "light" {
		t.Errorf("config without a theme got %q, want light", cfg.Theme)
	}
}
