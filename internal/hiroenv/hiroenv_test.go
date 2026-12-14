package hiroenv

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestActivateSavedSession(t *testing.T) {
	dir := t.TempDir()
	bridge := filepath.Join(dir, "bridge.py")
	state := filepath.Join(dir, "state")
	if err := os.WriteFile(bridge, []byte("# test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMDL_HIRO_BRIDGE", bridge)
	t.Setenv("AMDL_HIRO_PYTHON", "")
	t.Setenv("AMDL_HIRO_STATE", "")
	if err := Activate(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("AMDL_HIRO_STATE"); got != "" {
		t.Fatalf("activated without a session: %s", got)
	}
	if err := os.WriteFile(filepath.Join(state, "session.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Activate(); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("AMDL_HIRO_STATE"); got != state {
		t.Fatalf("state = %q, want %q", got, state)
	}
	if got := os.Getenv("AMDL_HIRO_PYTHON"); got == "" {
		t.Fatal("python was not configured")
	}
}

func TestExplicitStateReportsMissingBridge(t *testing.T) {
	t.Setenv("AMDL_HIRO_STATE", t.TempDir())
	t.Setenv("AMDL_HIRO_BRIDGE", filepath.Join(t.TempDir(), "missing.py"))
	if err := Activate(); err == nil {
		t.Fatal("expected an error for a missing bridge")
	}
}

func TestInstallEmbeddedBridgePreservesState(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	if err := os.Mkdir(state, 0700); err != nil {
		t.Fatal(err)
	}
	session := filepath.Join(state, "session.json")
	if err := os.WriteFile(session, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installBridge(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bridge.py", "requirements.lock", "vendor/hiro/live.py", "vendor/hiro/__init__.py", "vendor/kotone/__init__.py", "vendor/kotone/LICENSE"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(session)
	if err != nil || string(data) != "existing" {
		t.Fatal("saved state changed")
	}
}

func TestExtractRuntimeRejectsTraversal(t *testing.T) {
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "../escape", Mode: 0600, Size: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := extractRuntime(&data, t.TempDir()); err == nil {
		t.Fatal("accepted path traversal")
	}
}
