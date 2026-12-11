package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"mingin/internal/routing"
)

type Profile struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Gateway  string          `json:"gateway"`
	Method   string          `json:"method"`
	Username string          `json:"username,omitempty"`
	Domain   string          `json:"domain,omitempty"`
	Phone    string          `json:"phone,omitempty"`
	Remember bool            `json:"remember,omitempty"`
	Disabled map[string]bool `json:"disabled,omitempty"`
}

type Choice struct {
	Target    routing.Target `json:"target"`
	ProfileID string         `json:"profile_id"`
}

type Config struct {
	Version  int       `json:"version"`
	Profiles []Profile `json:"profiles"`
	Choices  []Choice  `json:"choices,omitempty"`
}

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{Version: 1}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return Config{}, err
	}
	if config.Version != 1 {
		return Config{}, fmt.Errorf("不支持的配置版本 %d", config.Version)
	}
	return config, nil
}

func Save(path string, config Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".mingin-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(config); err != nil {
		return err
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
