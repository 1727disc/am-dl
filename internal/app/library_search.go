package app

import (
	ampapi "amdl/internal/amp-api"
	"amdl/internal/wrapper"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/AlecAivazis/survey/v2"
)

func (r *Runner) searchLibrary(args []string, tokenPtr *string) (string, error) {
	token := *tokenPtr
	defer func() { *tokenPtr = token }()
	scope := ""
	if len(args) > 0 {
		switch strings.ToLower(args[0]) {
		case "recent", "recently-added", "song", "album", "playlist":
			scope = strings.ToLower(args[0])
			args = args[1:]
			if scope == "recently-added" {
				scope = "recent"
			}
		}
	}
	if scope == "" {
		options := []string{"Recently Added", "Playlists", "Songs", "Albums"}
		var choice int
		if err := survey.AskOne(&survey.Select{Message: "Browse your library:", Options: options}, &choice); err != nil {
			return "", nil
		}
		scope = []string{"recent", "playlist", "song", "album"}[choice]
	}
	query := strings.TrimSpace(strings.Join(args, " "))
	if scope != "recent" && query == "" {
		if err := survey.AskOne(&survey.Input{Message: "Search your library:"}, &query); err != nil {
			return "", nil
		}
		query = strings.TrimSpace(query)
		if query == "" {
			return "", fmt.Errorf("library search requires a query")
		}
	}
	const limit = 25
	offset := 0
	refreshed := false
	for {
		results, next, err := ampapi.SearchLibrary(scope, query, r.Config.General.Language, token, r.Config.General.MediaUserToken, limit, offset)
		if errors.Is(err, ampapi.ErrLibraryUnauthorized) && !refreshed && os.Getenv("AMDL_HIRO_STATE") != "" {
			refreshed = true
			credentials, refreshErr := wrapper.HiroRefreshTokens()
			if refreshErr != nil {
				return "", fmt.Errorf("refresh Hiro library credentials: %w", refreshErr)
			}
			token = credentials.AuthorizationToken
			r.Config.General.MediaUserToken = credentials.MediaUserToken
			continue
		}
		if err != nil {
			return "", err
		}
		var items []ampapi.LibrarySearchItem
		var labels []string
		if offset > 0 {
			labels = append(labels, "Previous page")
		}
		for _, item := range results {
			if item.ID == "" || item.Attributes.Name == "" {
				continue
			}
			if scope == "recent" && query != "" && !strings.Contains(strings.ToLower(item.Attributes.Name+" "+item.Attributes.ArtistName+" "+item.Attributes.AlbumName), strings.ToLower(query)) {
				continue
			}
			kind := strings.TrimPrefix(item.Type, "library-")
			if kind != "albums" && kind != "songs" && kind != "playlists" {
				continue
			}
			label := fmt.Sprintf("[%s] %s", strings.TrimSuffix(kind, "s"), searchTitle(item.Attributes.Name, item.Attributes.ContentRating))
			if item.Attributes.ArtistName != "" {
				label += " — " + item.Attributes.ArtistName
			}
			labels = append(labels, label)
			items = append(items, item)
		}
		if next {
			labels = append(labels, "Next page")
		}
		if len(labels) == 0 {
			fmt.Println("No library results found.")
			return "", nil
		}
		var choice int
		if err := survey.AskOne(&survey.Select{Message: "Select a library item:", Options: labels, PageSize: 15}, &choice); err != nil {
			return "", nil
		}
		if offset > 0 && choice == 0 {
			offset -= limit
			continue
		}
		if next && choice == len(labels)-1 {
			offset += limit
			continue
		}
		if offset > 0 {
			choice--
		}
		selected := items[choice]
		if r.Flags.GetURL {
			kind, id, err := ampapi.ResolveLibraryCatalog(selected, token, r.Config.General.MediaUserToken)
			if errors.Is(err, ampapi.ErrNoLibraryCatalog) {
				return "", fmt.Errorf("this private library item has no public Apple Music catalog URL")
			}
			if err != nil {
				return "", err
			}
			path := map[string]string{"albums": "album", "songs": "song", "playlists": "playlist"}[kind]
			if path == "" {
				return "", fmt.Errorf("unsupported catalog type %q", kind)
			}
			return fmt.Sprintf("https://music.apple.com/%s/%s/%s", r.Config.General.Storefront, path, id), nil
		}
		// A library collection may contain private uploads and cannot be replaced
		// with a catalog URL without losing entries or playlist order.
		if selected.Type == "library-playlists" || selected.Type == "library-albums" {
			quality, err := r.promptForQuality(SearchResultItem{Type: "Album", Name: selected.Attributes.Name}, token)
			if err != nil || quality == "" {
				return "", err
			}
			if quality != "default" {
				r.setDlFlags(quality)
			}
			return fmt.Sprintf("https://music.apple.com/%s/private-library/%s/%s", r.Config.General.Storefront, strings.TrimPrefix(selected.Type, "library-"), selected.ID), nil
		}
		kind, id, err := ampapi.ResolveLibraryCatalog(selected, token, r.Config.General.MediaUserToken)
		if err != nil {
			if selected.Type == "library-songs" && errors.Is(err, ampapi.ErrNoLibraryCatalog) {
				quality, qualityErr := r.promptForQuality(SearchResultItem{Type: "Song", Name: selected.Attributes.Name}, token)
				if qualityErr != nil || quality == "" {
					return "", qualityErr
				}
				if quality != "default" {
					r.setDlFlags(quality)
				}
				return fmt.Sprintf("https://music.apple.com/%s/private-library/songs/%s", r.Config.General.Storefront, selected.ID), nil
			}
			return "", err
		}
		names := map[string]string{"albums": "album", "songs": "song", "playlists": "playlist"}
		path := names[kind]
		if path == "" {
			return "", fmt.Errorf("unsupported catalog type %q", kind)
		}
		quality, err := r.promptForQuality(SearchResultItem{Type: strings.ToUpper(path[:1]) + path[1:], Name: selected.Attributes.Name, ID: id}, token)
		if err != nil || quality == "" {
			return "", err
		}
		if quality != "default" {
			r.setDlFlags(quality)
		}
		return fmt.Sprintf("https://music.apple.com/%s/%s/%s", r.Config.General.Storefront, path, id), nil
	}
}
