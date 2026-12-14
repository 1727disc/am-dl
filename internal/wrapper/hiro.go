package wrapper

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func hiroEnabled() bool { return os.Getenv("AMDL_HIRO_STATE") != "" }

func hiroRequest(operation, adamID string, result any) error {
	bridge := os.Getenv("AMDL_HIRO_BRIDGE")
	if bridge == "" {
		bridge = filepath.Join("internal", "hiro_bridge", "bridge.py")
	}
	python := os.Getenv("AMDL_HIRO_PYTHON")
	if python == "" {
		python = "python3"
	}
	payload, err := json.Marshal(map[string]string{"operation": operation, "state": os.Getenv("AMDL_HIRO_STATE"), "adam_id": adamID})
	if err != nil {
		return err
	}
	cmd := exec.Command(python, bridge)
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("Hiro %s request: %w", operation, err)
	}
	if err := json.Unmarshal(output, result); err != nil {
		return fmt.Errorf("Hiro %s response: %w", operation, err)
	}
	return nil
}

func hiroPlaylist(adamID string) (string, error) {
	var response struct {
		PlaylistURL string `json:"playlist_url"`
	}
	if err := hiroRequest("playlist", adamID, &response); err != nil {
		return "", err
	}
	if response.PlaylistURL == "" {
		return "", errors.New("Hiro returned an empty playlist URL")
	}
	return response.PlaylistURL, nil
}

func hiroLyrics(adamID string) (string, error) {
	var response struct {
		Lyrics string `json:"lyrics"`
	}
	if err := hiroRequest("lyrics", adamID, &response); err != nil {
		return "", err
	}
	if response.Lyrics == "" {
		return "", ErrLyricsNotFound
	}
	return response.Lyrics, nil
}

// HiroTokens returns library credentials over the local subprocess pipe.
// Callers must not log the returned values.
func HiroTokens() (Tokens, error) {
	return hiroTokens("tokens")
}

func HiroRefreshTokens() (Tokens, error) {
	return hiroTokens("tokens_refresh")
}

func hiroTokens(operation string) (Tokens, error) {
	var response Tokens
	if !hiroEnabled() {
		return response, errors.New("Hiro session is not configured")
	}
	if err := hiroRequest(operation, "", &response); err != nil {
		return Tokens{}, err
	}
	if response.AuthorizationToken == "" || response.MediaUserToken == "" {
		return Tokens{}, errors.New("Hiro returned incomplete library credentials")
	}
	return response, nil
}
