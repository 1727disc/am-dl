package wrapper

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHiroPlaylistProtocol(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "python")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"playlist_url\":\"https://example.test/master.m3u8\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMDL_HIRO_STATE", dir)
	t.Setenv("AMDL_HIRO_PYTHON", program)
	t.Setenv("AMDL_HIRO_BRIDGE", "ignored")
	got, err := GetM3U8("", "123")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://example.test/master.m3u8" {
		t.Fatalf("unexpected playlist URL %q", got)
	}
}

func TestHiroWebPlaybackProtocol(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "python")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"playlist_url\":\"https://example.test/video.m3u8\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMDL_HIRO_STATE", dir)
	t.Setenv("AMDL_HIRO_PYTHON", program)
	t.Setenv("AMDL_HIRO_BRIDGE", "ignored")
	got, err := GetWebplayback("", "123")
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://example.test/video.m3u8" {
		t.Fatalf("unexpected playlist URL %q", got)
	}
}

func TestHiroLyricsProtocol(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "python")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"lyrics\":\"<tt/>\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMDL_HIRO_STATE", dir)
	t.Setenv("AMDL_HIRO_PYTHON", program)
	t.Setenv("AMDL_HIRO_BRIDGE", "ignored")
	got, err := GetLyrics("", "123", "en-US", true)
	if err != nil {
		t.Fatal(err)
	}
	if got != "<tt/>" {
		t.Fatalf("unexpected lyrics %q", got)
	}
}

func TestHiroTokensProtocol(t *testing.T) {
	dir := t.TempDir()
	program := filepath.Join(dir, "python")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"authorization_token\":\"test-dev\",\"media_user_token\":\"test-user\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMDL_HIRO_STATE", dir)
	t.Setenv("AMDL_HIRO_PYTHON", program)
	t.Setenv("AMDL_HIRO_BRIDGE", "ignored")
	got, err := HiroTokens()
	if err != nil {
		t.Fatal(err)
	}
	if got.AuthorizationToken != "test-dev" || got.MediaUserToken != "test-user" {
		t.Fatal("unexpected token response")
	}
}
