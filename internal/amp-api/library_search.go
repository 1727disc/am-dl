package ampapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"amdl/internal/download"
)

var ErrNoLibraryCatalog = errors.New("library item has no catalog match")
var ErrLibraryUnauthorized = errors.New("library credentials rejected")

// LibrarySearchItem describes an item in the authenticated user's library.
type LibrarySearchItem struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Attributes struct {
		Name          string `json:"name"`
		ArtistName    string `json:"artistName"`
		AlbumName     string `json:"albumName"`
		TrackNumber   int    `json:"trackNumber"`
		DiscNumber    int    `json:"discNumber"`
		ContentRating string `json:"contentRating"`
		PlayParams    struct {
			CatalogID string `json:"catalogId"`
		} `json:"playParams"`
	} `json:"attributes"`
	Relationships struct {
		Catalog struct {
			Data []struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			} `json:"data"`
		} `json:"catalog"`
	} `json:"relationships"`
}

func libraryRequest(path string, params url.Values, token, userToken string, result any) error {
	if userToken == "" || userToken == "your-media-user-token" {
		return fmt.Errorf("library access requires general.media-user-token in config.yaml")
	}
	u := "https://amp-api.music.apple.com" + path
	if len(params) != 0 {
		u += "?" + params.Encode()
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimPrefix(token, "Bearer "))
	req.Header.Set("media-user-token", userToken)
	req.Header.Set("Origin", "https://music.apple.com")
	resp, err := download.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("%w: %s", ErrLibraryUnauthorized, resp.Status)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("library request failed: %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(result)
}

// SearchLibrary fetches one library search or recently-added page.
func SearchLibrary(scope, term, language, token, userToken string, limit, offset int) ([]LibrarySearchItem, bool, error) {
	types := map[string]string{"song": "library-songs", "album": "library-albums", "playlist": "library-playlists"}
	q := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	if language != "" {
		q.Set("l", language)
	}
	if scope == "recent" {
		var response struct {
			Data []LibrarySearchItem `json:"data"`
			Next string              `json:"next"`
		}
		err := libraryRequest("/v1/me/library/recently-added", q, token, userToken, &response)
		return response.Data, response.Next != "", err
	}
	kind, ok := types[scope]
	if !ok {
		return nil, false, fmt.Errorf("unknown library search type %q", scope)
	}
	q.Set("term", term)
	q.Set("types", kind)
	var response struct {
		Results map[string]struct {
			Data []LibrarySearchItem `json:"data"`
			Next string              `json:"next"`
		} `json:"results"`
	}
	err := libraryRequest("/v1/me/library/search", q, token, userToken, &response)
	page := response.Results[kind]
	return page.Data, page.Next != "", err
}

// ResolveLibraryCatalog resolves a library item to its matching catalog item.
func ResolveLibraryCatalog(item LibrarySearchItem, token, userToken string) (string, string, error) {
	resource := strings.TrimPrefix(item.Type, "library-")
	if resource != "songs" && resource != "albums" && resource != "playlists" {
		return "", "", fmt.Errorf("unsupported library item type %q", item.Type)
	}
	if item.Attributes.PlayParams.CatalogID != "" {
		return resource, item.Attributes.PlayParams.CatalogID, nil
	}
	var response struct {
		Data []LibrarySearchItem `json:"data"`
	}
	err := libraryRequest("/v1/me/library/"+resource+"/"+url.PathEscape(item.ID), url.Values{"include": {"catalog"}}, token, userToken, &response)
	if err != nil {
		return "", "", err
	}
	if len(response.Data) > 0 {
		item = response.Data[0]
		for _, catalog := range item.Relationships.Catalog.Data {
			if catalog.ID != "" {
				return catalog.Type, catalog.ID, nil
			}
		}
		if item.Attributes.PlayParams.CatalogID != "" {
			return resource, item.Attributes.PlayParams.CatalogID, nil
		}
	}
	return "", "", fmt.Errorf("%s: %w", item.Attributes.Name, ErrNoLibraryCatalog)
}
