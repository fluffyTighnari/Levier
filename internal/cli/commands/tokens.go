// Levier — CLI token source helpers (daemon / control-plane config fallback).
//
// Copyright 2026 The Levier Authors.
package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/fluffyTighnari/levier/internal/cli/clierr"
)

type controlTokenConfig struct {
	GRPC struct {
		DaemonTokens map[string]string `yaml:"daemon_tokens"`
	} `yaml:"grpc"`
	HTTP struct {
		AdminToken     string `yaml:"admin_token"`
		AdminTokenFile string `yaml:"admin_token_file"`
	} `yaml:"http"`
}

func loadControlTokenConfig(configPath string) (controlTokenConfig, *clierr.Error) {
	var parsed controlTokenConfig
	path := expandUserPath(strings.TrimSpace(configPath))
	data, err := os.ReadFile(path)
	if err != nil {
		return parsed, clierr.New(clierr.ConfigError, fmt.Sprintf("read config %s: %v", path, err)).
			WithFix("check --config path or LEVIER_CONFIG")
	}
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return parsed, clierr.New(clierr.ConfigError, fmt.Sprintf("parse config %s: %v", path, err)).
			WithFix("fix the control-plane YAML syntax")
	}
	return parsed, nil
}

// daemonTokenFromConfig implements the CLI-RES-023 config fallback:
// grpc.daemon_tokens[daemon_id] then grpc.daemon_tokens["*"] when declared.
func daemonTokenFromConfig(configPath, daemonID string) (string, *clierr.Error) {
	if strings.TrimSpace(configPath) == "" {
		return "", nil
	}
	parsed, cliErr := loadControlTokenConfig(configPath)
	if cliErr != nil {
		return "", cliErr
	}
	if value := strings.TrimSpace(parsed.GRPC.DaemonTokens[strings.TrimSpace(daemonID)]); value != "" {
		return value, nil
	}
	if value := strings.TrimSpace(parsed.GRPC.DaemonTokens["*"]); value != "" {
		return value, nil
	}
	return "", nil
}

// adminTokenFromConfig implements the CLI-RES-021 final fallback:
// http.admin_token / http.admin_token_file (the file path resolves relative to
// the config file directory per CLI-RES-004).
func adminTokenFromConfig(configPath string) (string, *clierr.Error) {
	if strings.TrimSpace(configPath) == "" {
		return "", nil
	}
	parsed, cliErr := loadControlTokenConfig(configPath)
	if cliErr != nil {
		return "", cliErr
	}
	if value := strings.TrimSpace(parsed.HTTP.AdminToken); value != "" {
		return value, nil
	}
	if filePath := strings.TrimSpace(parsed.HTTP.AdminTokenFile); filePath != "" {
		path := expandUserPath(filePath)
		if !filepath.IsAbs(path) {
			path = filepath.Join(filepath.Dir(expandUserPath(configPath)), path)
		}
		value, err := readTokenFile(path)
		if err != nil {
			return "", clierr.New(clierr.ConfigError, err.Error()).
				WithFix("check http.admin_token_file in the control-plane config")
		}
		return value, nil
	}
	return "", nil
}
