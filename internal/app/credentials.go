package app

import (
	"errors"
	"fmt"
	"strings"

	"amdl/internal/config"
	"amdl/internal/wrapper"
)

type credentialSources struct {
	hiro    func() (wrapper.Tokens, error)
	wrapper func(string) (wrapper.Tokens, error)
	catalog func() (string, error)
}

// startupCredentials returns a developer token and sets the media user token in
// memory. It never writes tokens to the application configuration file.
func startupCredentials(cfg *config.GeneralConfig, hiro, library bool, password string, sources credentialSources) (string, error) {
	var token string
	if hiro {
		credentials, err := sources.hiro()
		if err != nil {
			if library {
				return "", fmt.Errorf("get Hiro library credentials: %w", err)
			}
			fmt.Println("Warning: could not load Hiro account tokens; using available fallback credentials.")
		} else if credentials.AuthorizationToken != "" && credentials.MediaUserToken != "" {
			token = credentials.AuthorizationToken
			cfg.MediaUserToken = credentials.MediaUserToken
		} else if library {
			return "", errors.New("Hiro returned incomplete library credentials")
		}
	} else if library && password != "" {
		credentials, err := sources.wrapper(password)
		if err != nil {
			return "", fmt.Errorf("get wrapper library credentials: %w", err)
		}
		token = credentials.AuthorizationToken
		cfg.MediaUserToken = credentials.MediaUserToken
	}
	if token != "" {
		return strings.TrimPrefix(token, "Bearer "), nil
	}
	value, err := sources.catalog()
	if err == nil && strings.TrimSpace(value) != "" {
		return strings.TrimPrefix(value, "Bearer "), nil
	}
	if configured := strings.TrimSpace(cfg.AuthorizationToken); configured != "" && configured != "your-authorization-token" {
		return strings.TrimPrefix(configured, "Bearer "), nil
	}
	return "", errors.New("failed to get an authorization token")
}
