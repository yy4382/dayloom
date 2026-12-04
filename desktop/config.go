package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type desktopConfig struct {
	ServerURL string `json:"server_url"`
	Token     string `json:"token"`
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "dayloom-desktop.json"
	}
	return filepath.Join(dir, "dayloom", "desktop.json")
}

func loadConfig() desktopConfig {
	cfg := desktopConfig{
		ServerURL: "https://dayloom.yyang.dev",
	}
	b, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	if cfg.ServerURL == "" {
		cfg.ServerURL = "https://dayloom.yyang.dev"
	}
	return cfg
}

func saveConfig(cfg desktopConfig) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}
