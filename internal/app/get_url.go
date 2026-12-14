package app

import (
	ampapi "amdl/internal/amp-api"
	"amdl/internal/download"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

var numericAppleID = regexp.MustCompile(`^[0-9]+$`)

// extractGetURLFull recognizes the optional word immediately after the flag,
// independently of where search terms appear in the command line.
func extractGetURLFull(args []string) ([]string, bool) {
	result := make([]string, 0, len(args))
	full := false
	for i := 0; i < len(args); i++ {
		result = append(result, args[i])
		if args[i] == "--" {
			result = append(result, args[i+1:]...)
			break
		}
		if args[i] == "--get-url" && i+1 < len(args) && args[i+1] == "full" {
			full = true
			i++
		}
	}
	return result, full
}

// getPublicURLs returns shareable Apple Music links without downloading media.
func (r *Runner) getPublicURLs(input, token string, full bool) ([]string, error) {
	parsed, err := url.Parse(input)
	if err != nil || parsed.Scheme != "https" || (parsed.Host != "music.apple.com" && parsed.Host != "beta.music.apple.com" && parsed.Host != "classical.music.apple.com") {
		return nil, fmt.Errorf("invalid Apple Music URL")
	}
	parsed.Fragment = ""
	for _, kind := range []string{"song", "mv", "station"} {
		if _, id := checkUrl(parsed.String(), kind); id != "" {
			return []string{parsed.String()}, nil
		}
	}
	if storefront, id := checkUrl(parsed.String(), "artist"); id != "" {
		if !full {
			return []string{parsed.String()}, nil
		}
		return r.artistReleaseURLs(parsed.String(), storefront, id, token)
	}
	if storefront, id := checkUrl(parsed.String(), "playlist"); id != "" {
		if !full {
			return []string{parsed.String()}, nil
		}
		response, err := ampapi.GetPlaylistResp(storefront, id, r.Config.General.Language, token)
		if err != nil {
			return nil, fmt.Errorf("fetch playlist tracks: %w", err)
		}
		links := []string{parsed.String()}
		return appendTrackURLs(links, storefront, response.Data[0].Relationships.Tracks.Data), nil
	}
	storefront, id := checkUrl(parsed.String(), "album")
	if id == "" {
		return nil, fmt.Errorf("unsupported Apple Music URL")
	}
	if songID := parsed.Query().Get("i"); songID != "" {
		if !numericAppleID.MatchString(songID) {
			return nil, fmt.Errorf("invalid song ID in album URL")
		}
		return []string{fmt.Sprintf("https://music.apple.com/%s/song/%s", storefront, songID)}, nil
	}
	parsed.RawQuery = ""
	links := []string{parsed.String()}
	if !full {
		return links, nil
	}
	response, err := ampapi.GetAlbumResp(storefront, id, r.Config.General.Language, token)
	if err != nil {
		return nil, fmt.Errorf("fetch album tracks: %w", err)
	}
	return appendTrackURLs(links, storefront, response.Data[0].Relationships.Tracks.Data), nil
}

func appendTrackURLs(links []string, storefront string, tracks []ampapi.TrackRespData) []string {
	for _, track := range tracks {
		if !numericAppleID.MatchString(track.ID) {
			continue
		}
		var path string
		switch track.Type {
		case "songs":
			path = "song"
		case "music-videos":
			path = "music-video"
		default:
			continue
		}
		links = append(links, fmt.Sprintf("https://music.apple.com/%s/%s/%s", strings.ToLower(storefront), path, track.ID))
	}
	return links
}

// artistReleaseURLs follows Apple's release views separately, preserving their
// order within each category and repeated releases in different categories.
func (r *Runner) artistReleaseURLs(artistURL, storefront, id, token string) ([]string, error) {
	views := []struct{ key, label string }{
		{"full-albums", "Albums"}, {"singles", "Singles & EPs"},
		{"live-albums", "Live Albums"}, {"compilation-albums", "Compilations"},
		{"appears-on-albums", "Appears On"}, {"featured-albums", "Featured Albums"},
		{"latest-release", "Latest Release"},
	}
	links := []string{artistURL}
	for _, view := range views {
		base := fmt.Sprintf("/v1/catalog/%s/artists/%s/view/%s", url.PathEscape(storefront), url.PathEscape(id), view.key)
		query := url.Values{"limit": {"25"}}
		if view.key == "latest-release" {
			query.Set("limit", "1")
		}
		if r.Config.General.Language != "" {
			query.Set("l", r.Config.General.Language)
		}
		next := base + "?" + query.Encode()
		seen := make(map[string]bool)
		var category []string
		for next != "" {
			u, err := url.Parse(next)
			if err != nil || (u.IsAbs() && (u.Scheme != "https" || u.Host != "amp-api.music.apple.com")) || u.Host != "" && !u.IsAbs() || u.Path != base {
				return nil, fmt.Errorf("invalid %s pagination URL", view.label)
			}
			if seen[u.RequestURI()] {
				return nil, fmt.Errorf("repeated %s pagination URL", view.label)
			}
			seen[u.RequestURI()] = true
			endpoint := "https://amp-api.music.apple.com" + u.RequestURI()
			req, err := http.NewRequest(http.MethodGet, endpoint, nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("Authorization", "Bearer "+strings.TrimPrefix(token, "Bearer "))
			req.Header.Set("Origin", "https://music.apple.com")
			resp, err := download.Client.Do(req)
			if err != nil {
				return nil, fmt.Errorf("fetch %s: %w", view.label, err)
			}
			if resp.StatusCode == http.StatusNotFound {
				resp.Body.Close()
				break
			}
			if resp.StatusCode != http.StatusOK {
				resp.Body.Close()
				return nil, fmt.Errorf("fetch %s: HTTP %d", view.label, resp.StatusCode)
			}
			var page struct {
				Data []ampapi.WebSearchResult `json:"data"`
				Next string                   `json:"next"`
			}
			err = json.NewDecoder(resp.Body).Decode(&page)
			resp.Body.Close()
			if err != nil {
				return nil, fmt.Errorf("decode %s: %w", view.label, err)
			}
			for _, item := range page.Data {
				if item.Type != "albums" || !numericAppleID.MatchString(item.ID) {
					continue
				}
				category = append(category, fmt.Sprintf("https://music.apple.com/%s/album/%s", storefront, item.ID))
			}
			next = page.Next
		}
		if len(category) > 0 {
			links = append(links, "", view.label+":")
			links = append(links, category...)
		}
	}
	return links, nil
}
