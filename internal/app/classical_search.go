package app

import (
	"amdl/internal/terminalui"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"amdl/internal/download"
	"github.com/AlecAivazis/survey/v2"
)

type classicalSearchResult struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle"`
}

type classicalSearchResponse struct {
	Sections []struct {
		Components []struct {
			Items []classicalSearchResult `json:"items"`
		} `json:"components"`
	} `json:"sections"`
}

func (r *Runner) searchClassical(query, scope, token string) (string, error) {
	storefront := strings.ToLower(r.Config.General.Storefront)
	if len(storefront) != 2 || storefront[0] < 'a' || storefront[0] > 'z' || storefront[1] < 'a' || storefront[1] > 'z' {
		return "", fmt.Errorf("invalid storefront")
	}
	u := &url.URL{Scheme: "https", Host: "classical.music.apple.com", Path: "/api/classical/v10/query/view/" + storefront + "/search"}
	params := u.Query()
	params.Set("q", query)
	if r.Config.General.Language != "" {
		params.Set("l", r.Config.General.Language)
	}
	u.RawQuery = params.Encode()
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := download.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Classical search returned HTTP %d", resp.StatusCode)
	}
	var data classicalSearchResponse
	if err = json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}
	var results []classicalSearchResult
	var options []string
	seen := map[string]bool{}
	for _, section := range data.Sections {
		for _, component := range section.Components {
			for _, item := range component.Items {
				if item.Type != scope || item.ID == "" || item.Title == "" || seen[item.ID] {
					continue
				}
				seen[item.ID] = true
				results = append(results, item)
				label := item.Title
				if scope == "artist" {
					role := item.Subtitle
					if role == "" {
						role = "Artist"
					}
					label = fmt.Sprintf("[%s] %s", role, item.Title)
				} else if item.Subtitle != "" {
					label += " — " + item.Subtitle
				}
				options = append(options, label)
			}
		}
	}
	if len(results) == 0 {
		fmt.Println("No Classical results found.")
		return "", nil
	}
	var choice int
	if err := terminalui.AskOne(&survey.Select{Message: "Select a Classical " + scope + ":", Options: options, PageSize: 15}, &choice); err != nil {
		return "", nil
	}
	item := results[choice]
	if scope == "artist" && !r.Flags.GetURL && r.Config.Metadata.Extras.SaveArtistExtras && r.downloadCategory("Artist information") {
		fmt.Println("Loading Classical artist information...")
		if err := r.saveClassicalArtistBiography(storefront, item.ID, item.Title); err != nil {
			fmt.Println("Warning: failed to save Classical artist biography:", err)
		}
	}
	if scope != "artist" {
		quality, err := r.promptForQuality(SearchResultItem{Type: strings.ToUpper(scope[:1]) + scope[1:], Name: item.Title, ID: item.ID}, token)
		if err != nil || quality == "" {
			return "", err
		}
		if quality != "default" {
			r.setDlFlags(quality)
		}
		if !r.Flags.GetURL {
			fmt.Println("Using the standard Apple Music download flow; Classical-specific metadata is not yet applied to these results.")
		}
	}
	kind := scope
	if kind == "track" {
		kind = "song"
	}
	return fmt.Sprintf("https://music.apple.com/%s/%s/%s", storefront, kind, item.ID), nil
}
