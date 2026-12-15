// Levier - host-side App spec preflight.
//
// A kind: app spec is a claim that the working directory contains a Levier App
// project. The runner reads only the project's non-secret locator metadata and
// the App id/name/server from its credentials file. It checks that api_key is
// present but never sends it to the control plane.
//
// Copyright 2026 The Levier Authors.
package runner

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const projectLocatorFile = ".levier.json"

type projectLocator struct {
	AppID       string `json:"app_id"`
	AppName     string `json:"app_name"`
	Credentials string `json:"credentials"`
	Server      string `json:"server"`
}

type credentialMetadata struct {
	AppID   string `json:"app_id"`
	AppName string `json:"app_name"`
	APIKey  string `json:"api_key"`
	Server  string `json:"server"`
}

// prepareAppSpec validates one kind: app spec and fills its App binding.
func prepareAppSpec(spec *Spec, server string) error {
	spec.AppID = ""
	spec.AppName = ""
	spec.AppServer = ""
	if spec.Kind != KindApp {
		return nil
	}

	locatorPath := filepath.Join(spec.Cwd, projectLocatorFile)
	data, err := os.ReadFile(locatorPath)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("%s not found in %s; run `levier init` in the project, or use kind: process for a generic command",
				projectLocatorFile, spec.Cwd)
		}
		return fmt.Errorf("read %s: %w", projectLocatorFile, err)
	}
	var locator projectLocator
	if err := json.Unmarshal(data, &locator); err != nil {
		return fmt.Errorf("parse %s: %w", projectLocatorFile, err)
	}
	credentialsPath := strings.TrimSpace(locator.Credentials)
	if credentialsPath == "" {
		return fmt.Errorf("%s has no credentials path; run `levier init` in the project", projectLocatorFile)
	}
	if !filepath.IsAbs(credentialsPath) {
		credentialsPath = filepath.Join(spec.Cwd, credentialsPath)
	}
	credentialsPath = filepath.Clean(credentialsPath)
	credentialData, err := os.ReadFile(credentialsPath)
	if err != nil {
		return fmt.Errorf("read App credentials %s: %w", credentialsPath, err)
	}
	var credentials credentialMetadata
	if err := json.Unmarshal(credentialData, &credentials); err != nil {
		return fmt.Errorf("parse App credentials %s: %w", credentialsPath, err)
	}
	if strings.TrimSpace(credentials.APIKey) == "" {
		return fmt.Errorf("App credentials %s have no api_key; run `levier init --rotate`", credentialsPath)
	}

	appID := firstNonEmpty(locator.AppID, credentials.AppID)
	appName := firstNonEmpty(locator.AppName, credentials.AppName)
	spec.AppID = strings.TrimSpace(appID)
	spec.AppName = strings.TrimSpace(appName)
	if locator.AppID != "" && credentials.AppID != "" && locator.AppID != credentials.AppID {
		return fmt.Errorf("%s app_id %s does not match credentials app_id %s",
			projectLocatorFile, locator.AppID, credentials.AppID)
	}
	if spec.AppID == "" {
		return fmt.Errorf("%s and credentials do not contain an app_id; run `levier init`", projectLocatorFile)
	}
	if spec.AppName == "" {
		return fmt.Errorf("%s and credentials do not contain an app_name; run `levier init`", projectLocatorFile)
	}

	locatorServer := strings.TrimSpace(locator.Server)
	credentialServer := strings.TrimSpace(credentials.Server)
	if locatorServer != "" && credentialServer != "" &&
		normalizeServerURL(locatorServer) != normalizeServerURL(credentialServer) {
		return fmt.Errorf("%s server %s does not match credentials server %s",
			projectLocatorFile, locatorServer, credentialServer)
	}
	appServer := firstNonEmpty(locatorServer, credentialServer)
	if appServer == "" {
		return fmt.Errorf("%s and credentials do not contain a server; run `levier init --server %s`",
			projectLocatorFile, strings.TrimRight(server, "/"))
	}
	spec.AppServer = normalizeServerURL(appServer)
	if want := normalizeServerURL(server); want != "" && spec.AppServer != want {
		return fmt.Errorf("App credentials point to %s, but runner server is %s; re-run `levier init --server %s`",
			appServer, server, strings.TrimRight(server, "/"))
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// normalizeServerURL makes loopback spellings and trailing slashes comparable.
func normalizeServerURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return strings.TrimRight(raw, "/")
	}
	parsed.Scheme = strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Host)
	if host != "" {
		if hostName, port, splitErr := net.SplitHostPort(host); splitErr == nil {
			if hostName == "localhost" {
				hostName = "127.0.0.1"
			}
			host = net.JoinHostPort(hostName, port)
		} else if host == "localhost" {
			host = "127.0.0.1"
		}
	}
	parsed.Host = host
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	return strings.TrimRight(parsed.String(), "/")
}
