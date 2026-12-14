package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadWidevineDevicePaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	data := []byte("general:\n  widevine-key-file: /local/device.pem\n  widevine-client-id-file: /local/client.bin\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(LoadOptions{ConfigFile: path, DisableMissingWarnings: true})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.General.WidevineKeyFile != "/local/device.pem" || cfg.General.WidevineClientFile != "/local/client.bin" {
		t.Fatal("device paths did not load")
	}
}
