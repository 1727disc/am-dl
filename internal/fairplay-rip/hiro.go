package fairplayrip

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

type hiroMaterial struct {
	Key []byte
	IV  []byte
}

// hiroKey requests a key through the local Python bridge. The protocol is kept
// on pipes so key material never appears in a process argument or log.
func hiroKey(adamID, uri string, allowInline bool) (*hiroMaterial, error) {
	state := os.Getenv("AMDL_HIRO_STATE")
	if state == "" {
		return nil, errors.New("AMDL_HIRO_STATE is not set")
	}
	bridge := os.Getenv("AMDL_HIRO_BRIDGE")
	if bridge == "" {
		bridge = filepath.Join("internal", "hiro_bridge", "bridge.py")
	}
	python := os.Getenv("AMDL_HIRO_PYTHON")
	if python == "" {
		python = "python3"
	}
	payload, err := json.Marshal(map[string]any{"operation": "key", "state": state, "adam_id": adamID, "key_uri": uri, "allow_inline": allowInline})
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(python, bridge)
	cmd.Stdin = bytes.NewReader(payload)
	cmd.Stderr = os.Stderr
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("Hiro key request: %w", err)
	}
	var response struct {
		Key string `json:"key"`
		IV  string `json:"iv"`
	}
	if err := json.Unmarshal(output, &response); err != nil {
		return nil, fmt.Errorf("Hiro key response: %w", err)
	}
	key, err := hex.DecodeString(response.Key)
	if err != nil || len(key) != 16 {
		return nil, errors.New("Hiro returned an invalid key")
	}
	iv, err := hex.DecodeString(response.IV)
	if err != nil || len(iv) != 16 {
		return nil, errors.New("Hiro returned an invalid IV")
	}
	return &hiroMaterial{Key: key, IV: iv}, nil
}
