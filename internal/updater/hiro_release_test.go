package updater

import (
	"strings"
	"testing"

	"amdl/internal/version"
)

func TestHiroReleaseDoesNotSelfUpdateFromGeneralChannel(t *testing.T) {
	previous := version.ReleaseChannel
	version.ReleaseChannel = "hiro"
	t.Cleanup(func() { version.ReleaseChannel = previous })
	if err := CheckUpdateOnly(""); err == nil || !strings.Contains(err.Error(), "Hiro") {
		t.Fatal("expected Hiro update check to be disabled")
	}
	if err := ExecuteSelfUpdate("", "", true, true); err == nil || !strings.Contains(err.Error(), "Hiro") {
		t.Fatal("expected Hiro self-update to be disabled")
	}
}
