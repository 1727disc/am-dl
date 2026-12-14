package fairplayrip

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/grafov/m3u8"
)

func TestInlineKeyRequiresOneUniqueURI(t *testing.T) {
	segment := func(uri string) *m3u8.MediaSegment { return &m3u8.MediaSegment{Key: &m3u8.Key{URI: uri}} }
	for _, tc := range []struct {
		name     string
		segments []*m3u8.MediaSegment
		want     bool
	}{
		{"none", nil, false},
		{"same", []*m3u8.MediaSegment{segment("a"), segment("a")}, true},
		{"rotation", []*m3u8.MediaSegment{segment("a"), segment("b")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := allowInlineKey(tc.segments); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestHiroKeyProtocol(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "python")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"key\":\"000102030405060708090a0b0c0d0e0f\",\"iv\":\"101112131415161718191a1b1c1d1e1f\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMDL_HIRO_STATE", dir)
	t.Setenv("AMDL_HIRO_PYTHON", program)
	t.Setenv("AMDL_HIRO_BRIDGE", "ignored")
	material, err := hiroKey("123", "skd://example", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(material.Key) != 16 || len(material.IV) != 16 || material.Key[15] != 15 || material.IV[0] != 16 {
		t.Fatal("unexpected material")
	}
}
