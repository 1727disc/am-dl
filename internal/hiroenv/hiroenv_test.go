package hiroenv

import (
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
