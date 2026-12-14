package app

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"amdl/internal/config"
	"amdl/internal/download"
)

func TestClassicalBrowseFetchesRelativePathAndPreservesFilters(t *testing.T) {
	previous := download.Client
	t.Cleanup(func() { download.Client = previous })
	calls := 0
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Host != "classical.music.apple.com" || req.URL.Path != "/api/classical/v10/query/view/us/artist/beethoven/works" {
			t.Errorf("URL = %s", req.URL)
		}
		q := req.URL.Query()
		if q.Get("l") != "en-US" || q.Get("filterValue[]") != "orchestral" || q.Get("sortBy") != "sortingTitle.keyword" {
			t.Errorf("query = %v", q)
		}
		body := `{"screenType":"seeAll","firstPage":{"items":[{"type":"work","id":"work-1","title":"Symphony","action":{"screenType":"work","url":"/query/view/us/work/work-1"}}],"next":"/query/view/us/artist/beethoven/works/page/1"}}`
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	cfg := config.Default()
	cfg.General.Language = "en-US"
	category := "/query/view/us/artist/beethoven/works?filterValue%5B%5D=orchestral"
	sortURL := "/query/view/us/artist/beethoven/works?sortBy=sortingTitle.keyword&sortOrder=ascending"
	target, err := mergeClassicalSort(category, sortURL)
	if err != nil {
		t.Fatal(err)
	}
	page, err := NewRunner(cfg).fetchClassicalBrowse("us", target)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || page.FirstPage == nil || len(page.FirstPage.Items) != 1 || page.FirstPage.Next == "" {
		t.Fatalf("unexpected response: %+v", page)
	}
}

func TestClassicalBrowseRejectsForeignPaths(t *testing.T) {
	r := NewRunner(config.Default())
	for _, path := range []string{"https://example.com/query/view/us/work/1", "//example.com/query/view/us/work/1", "/query/view/gb/work/1", "/query/view/us/../private"} {
		if _, err := r.fetchClassicalBrowse("us", path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
}

func TestFindClassicalBrowseLinkSelectsRequestedSection(t *testing.T) {
	var screen classicalBrowseScreen
	if err := json.Unmarshal([]byte(`{"sections":[{"type":"recorded-versions","components":[{"items":[{"type":"plain","action":{"screenType":"seeAll","url":"/query/view/us/work/w/recordings"}}]}]}]}`), &screen); err != nil {
		t.Fatal(err)
	}
	if got := findClassicalBrowseLink(&screen, "recorded-versions", "seeAll"); got != "/query/view/us/work/w/recordings" {
		t.Fatalf("got %q", got)
	}
}

func TestClassicalArtistBrowserSelectsCategoryWorkAndRecording(t *testing.T) {
	previousClient, previousSelect := download.Client, classicalBrowseSelect
	t.Cleanup(func() { download.Client = previousClient; classicalBrowseSelect = previousSelect })
	choices := []int{1, 1, 1, 0, 0} // genre, sort, next page, work, recording
	classicalBrowseSelect = func(message string, options []string) (int, error) {
		if len(choices) == 0 {
			t.Fatalf("unexpected prompt %s", message)
		}
		choice := choices[0]
		choices = choices[1:]
		if choice >= len(options) {
			t.Fatalf("prompt %q options = %v", message, options)
		}
		return choice, nil
	}
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/api/classical/v10/query/view/us/artist/1130028":
			body = `{"sections":[{"type":"works","components":[{"items":[{"type":"plain","action":{"screenType":"seeAll","url":"/query/view/us/artist/beethoven/works"}}]}]}]}`
		case "/api/classical/v10/query/view/us/artist/beethoven/works":
			if req.URL.Query().Get("filterValue[]") == "orchestral" {
				if req.URL.Query().Get("sortBy") != "sortingTitle.keyword" {
					t.Errorf("sort not applied: %v", req.URL.Query())
				}
				body = `{"firstPage":{"items":[{"type":"work","title":"First","action":{"url":"/query/view/us/work/first"}}],"next":"/query/view/us/artist/beethoven/works/page/1"}}`
			} else {
				body = `{"header":{"filters":[{"action":{"filters":[{"title":"Genre","list":{"options":[{"title":"All Genres","url":"/query/view/us/artist/beethoven/works?filterValue%5B%5D="},{"title":"Orchestral","url":"/query/view/us/artist/beethoven/works?filterValue%5B%5D=orchestral"}]}}]}}],"sorting":[{"title":"Popularity","action":{"url":"/query/view/us/artist/beethoven/works?sortBy=popularity"}},{"title":"Name of Work","action":{"url":"/query/view/us/artist/beethoven/works?sortBy=sortingTitle.keyword&sortOrder=ascending"}}]}}`
			}
		case "/api/classical/v10/query/view/us/artist/beethoven/works/page/1":
			body = `{"items":[{"type":"work","title":"Symphony No. 9","action":{"url":"/query/view/us/work/symphony-9"}}]}`
		case "/api/classical/v10/query/view/us/work/symphony-9":
			body = `{"sections":[{"type":"recorded-versions","components":[{"items":[{"type":"plain","action":{"screenType":"seeAll","url":"/query/view/us/work/symphony-9/recordings"}}]}]}]}`
		case "/api/classical/v10/query/view/us/work/symphony-9/recordings":
			body = `{"firstPage":{"items":[{"type":"recording","id":"beethoven-symphony-9-123456","title":"Orchestra","subtitle":"2024","action":{"url":"/query/view/us/recording/beethoven-symphony-9-123456"}}]}}`
		default:
			t.Fatalf("unexpected path %s", req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	result, err := NewRunner(config.Default()).browseClassicalArtistRecordings("https://music.apple.com/us/artist/1130028")
	if err != nil {
		t.Fatal(err)
	}
	if result != "https://classical.music.apple.com/us/recording/beethoven-symphony-9-123456" || len(choices) != 0 {
		t.Fatalf("result=%q choices=%v", result, choices)
	}
}
