package app

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"amdl/internal/config"
	"amdl/internal/download"
)

func TestLibrarySearchRefreshesRejectedHiroCredentials(t *testing.T) {
	dir := t.TempDir()
	python := filepath.Join(dir, "python")
	if err := os.WriteFile(python, []byte("#!/bin/sh\ncat >/dev/null\nprintf '%s\\n' '{\"authorization_token\":\"fresh-dev\",\"media_user_token\":\"fresh-user\"}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AMDL_HIRO_STATE", dir)
	t.Setenv("AMDL_HIRO_BRIDGE", "unused")
	t.Setenv("AMDL_HIRO_PYTHON", python)
	previous := download.Client
	t.Cleanup(func() { download.Client = previous })
	calls := 0
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		status, body := http.StatusUnauthorized, "{}"
		if calls == 2 {
			status, body = http.StatusOK, `{"data":[]}`
			if req.Header.Get("media-user-token") != "fresh-user" || req.Header.Get("Authorization") != "Bearer fresh-dev" {
				t.Fatal("refreshed credentials were not applied")
			}
		}
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: req}, nil
	})}
	r := NewRunner(config.ConfigSet{})
	r.Config.General.MediaUserToken = "stale"
	token := "old"
	if _, err := r.searchLibrary([]string{"recent"}, &token); err != nil {
		t.Fatal(err)
	}
	if calls != 2 || token != "fresh-dev" || r.Config.General.MediaUserToken != "fresh-user" {
		t.Fatal("refresh did not complete")
	}
}
