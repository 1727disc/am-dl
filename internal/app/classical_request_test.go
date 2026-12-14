package app

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"amdl/internal/config"
	"amdl/internal/download"
)

func TestClassicalRequestsUseSupportedQueryParameters(t *testing.T) {
	previous := download.Client
	t.Cleanup(func() { download.Client = previous })
	requested := make(map[string]bool)
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "classical.music.apple.com" {
			t.Fatalf("unexpected host: %s", req.URL.Host)
		}
		if req.URL.Query().Has("platform") {
			t.Errorf("unsupported platform parameter in %s", req.URL.Path)
		}
		if got := req.URL.Query().Get("l"); got != "en-US" {
			t.Errorf("language = %q", got)
		}
		var body string
		switch {
		case strings.HasSuffix(req.URL.Path, "/search"):
			requested["search"] = true
			if got := req.URL.Query().Get("q"); got != "beethoven" {
				t.Errorf("query = %q", got)
			}
			body = `{"screenType":"searchResult","sections":[]}`
		case strings.Contains(req.URL.Path, "/artist/"):
			requested["artist"] = true
			body = `{"header":{},"sections":[]}`
		case strings.Contains(req.URL.Path, "/album/"):
			requested["album"] = true
			body = `{"title":"Album","header":{"editorialNotes":{"standard":"Notes"}}}`
		default:
			t.Fatalf("unexpected path %s", req.URL.Path)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	cfg := config.Default()
	cfg.General.Language = "en-US"
	cfg.Paths.ClassicalMaster = t.TempDir()
	cfg.Metadata.Extras.SaveReleaseExtras = true
	r := NewRunner(cfg)
	if _, err := r.searchClassical("beethoven", "artist", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.saveClassicalArtistBiography("us", "1130028", "Beethoven"); err != nil {
		t.Fatal(err)
	}
	if err := r.saveClassicalAlbumExtras(t.TempDir(), "us", "1873004116", "en-US"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"search", "artist", "album"} {
		if !requested[name] {
			t.Errorf("%s was not requested", name)
		}
	}
}
