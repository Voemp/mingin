package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"nelan/internal/store"
)

func TestLoadMissingConfigReturnsDefaults(t *testing.T) {
	cfg, err := store.Load(filepath.Join(t.TempDir(), "missing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != 1 {
		t.Fatalf("version = %d, want 1", cfg.Version)
	}
	s := cfg.Settings
	if s.ListenAddress != "127.0.0.1" || s.SOCKSPort != 1080 || !s.IsSOCKSEnabled() ||
		s.HealthCheckIntervalSeconds != 60 || s.RoutingMode != store.RoutingModeSplit || !s.IsAutoReconnect() {
		t.Fatalf("unexpected default settings: %+v", s)
	}
}

func TestLoadLegacyV1ConfigPopulatesSettingsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	legacy := `{
  "version": 1,
  "profiles": [
    {"id": "p1", "name": "Campus", "gateway": "https://vpn.example.edu", "method": "auth/psw", "remember": true}
  ]
}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Profiles) != 1 || cfg.Profiles[0].AutoLogin {
		t.Fatalf("unexpected profiles: %+v", cfg.Profiles)
	}
	s := cfg.Settings
	if s.ListenAddress != "127.0.0.1" || s.SOCKSPort != 1080 || !s.IsSOCKSEnabled() ||
		s.HealthCheckIntervalSeconds != 60 || s.RoutingMode != store.RoutingModeSplit || !s.IsAutoReconnect() {
		t.Fatalf("legacy config settings not defaulted: %+v", s)
	}
}

func TestSaveAndLoadPreservesSettingsAndAutoLogin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := store.Config{
		Version: 1,
		Profiles: []store.Profile{{
			ID:        "p1",
			Name:      "Work",
			Gateway:   "https://vpn.work.test",
			Method:    "auth/psw",
			Remember:  true,
			AutoLogin: true,
		}},
		Settings: store.Settings{
			ListenAddress:              "::1",
			SOCKSPort:                  2080,
			SOCKSEnabled:               store.BoolPtr(false),
			HealthCheckIntervalSeconds: 120,
			RoutingMode:                store.RoutingModeBypassDirect,
			AutoReconnect:              store.BoolPtr(false),
		},
	}
	if err := store.Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Profiles[0].AutoLogin {
		t.Fatal("AutoLogin not persisted")
	}
	if got.Settings.ListenAddress != "::1" || got.Settings.SOCKSPort != 2080 ||
		got.Settings.IsSOCKSEnabled() || got.Settings.HealthCheckIntervalSeconds != 120 ||
		got.Settings.RoutingMode != store.RoutingModeBypassDirect || got.Settings.IsAutoReconnect() {
		t.Fatalf("settings mismatch: %+v", got.Settings)
	}
}

func TestNormalizeSettingsHandlesInvalidValues(t *testing.T) {
	got := store.NormalizeSettings(store.Settings{
		ListenAddress:              "   ",
		SOCKSPort:                  70000,
		HealthCheckIntervalSeconds: 5,
		RoutingMode:                "unknown",
	})
	if got.ListenAddress != "127.0.0.1" || got.SOCKSPort != 1080 || !got.IsSOCKSEnabled() ||
		got.HealthCheckIntervalSeconds != 60 || got.RoutingMode != store.RoutingModeSplit || !got.IsAutoReconnect() {
		t.Fatalf("normalized unexpected: %+v", got)
	}
}
