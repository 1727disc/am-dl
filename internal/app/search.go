package app

import (
	"amdl/internal/amp-api"
	"amdl/internal/terminalui"
	"fmt"
	"github.com/AlecAivazis/survey/v2"
	"strings"
)

type SearchResultItem struct {
	Type   string
	Name   string
	Detail string
	URL    string
	ID     string
}

func parseSearchInput(first string, rest []string) (string, []string) {
	switch first {
	case "song", "album", "artist", "video", "label", "playlist":
		return first, rest
	default:
		query := make([]string, 0, len(rest)+1)
		query = append(query, first)
		query = append(query, rest...)
		return "", query
	}
}

func searchTitle(name, rating string) string {
	switch rating {
	case "explicit":
		return name + " [E]"
	case "clean":
		return name + " [C]"
	default:
		return name
	}
}

func topSearchItem(result ampapi.WebSearchResult, storefront string) (SearchResultItem, string, bool) {
	a := result.Attributes
	item := SearchResultItem{ID: result.ID, Name: a.Name, URL: a.URL}
	if item.ID == "" || item.Name == "" {
		return item, "", false
	}
	var detail string
	switch result.Type {
	case "songs":
		item.Type = "Song"
		detail = fmt.Sprintf("%s (%s)", a.ArtistName, a.AlbumName)
		// Song URLs sometimes point to albums. Use the song ID explicitly so the
		// selected result always downloads just that song.
		item.URL = fmt.Sprintf("https://music.apple.com/%s/song/%s", storefront, result.ID)
	case "albums":
		item.Type = "Album"
		year := ""
		if len(a.ReleaseDate) >= 4 {
			year = a.ReleaseDate[:4]
		}
		detail = fmt.Sprintf("%s (%s, %d tracks)", a.ArtistName, year, a.TrackCount)
	case "record-labels":
		item.Type = "Label"
	case "playlists":
		item.Type = "Playlist"
		detail = a.CuratorName
	case "artists":
		item.Type = "Artist"
		detail = strings.Join(a.GenreNames, ", ")
	case "music-videos":
		item.Type = "Video"
		detail = a.ArtistName
		item.URL = fmt.Sprintf("https://music.apple.com/%s/music-video/%s", storefront, result.ID)
	default:
		return item, "", false
	}
	if item.URL == "" {
		return item, "", false
	}
	label := fmt.Sprintf("[%s] %s", item.Type, searchTitle(item.Name, a.ContentRating))
	if detail != "" {
		if item.Type == "Artist" {
			label += " (" + detail + ")"
		} else {
			label += " - " + detail
		}
	}
	return item, label, true
}

func (r *Runner) handleTopSearch(queryParts []string, token string) (string, error) {
	query := strings.TrimSpace(strings.Join(queryParts, " "))
	if query == "" {
		return "", fmt.Errorf("search requires a query")
	}
	fmt.Printf("Searching top results: %q in storefront %q\n", query, r.Config.General.Storefront)
	const limit = 21
	offset := 0
	var selected SearchResultItem
	for {
		results, next, err := ampapi.SearchWeb(r.Config.General.Storefront, query, "", r.Config.General.Language, token, limit, offset)
		if err != nil {
			return "", fmt.Errorf("error fetching search results: %w", err)
		}
		var items []SearchResultItem
		var options []string
		if offset > 0 {
			options = append(options, "⬅️  Previous Page")
		}
		for _, result := range results {
			item, label, ok := topSearchItem(result, r.Config.General.Storefront)
			if ok {
				items = append(items, item)
				options = append(options, label)
			}
		}
		if len(items) == 0 && offset == 0 {
			fmt.Println("No top results found; browse a category for more results.")
		}
		if next {
			options = append(options, "➡️  Next Page")
		}
		categories := []struct{ label, scope string }{
			{"Browse Songs", "song"}, {"Browse Albums", "album"},
			{"Browse Artists", "artist"}, {"Browse Music Videos", "video"},
			{"Browse Playlists", "playlist"}, {"Browse Labels", "label"},
		}
		categoryStart := len(options)
		for _, category := range categories {
			options = append(options, category.label)
		}
		prompt := &survey.Select{Message: "Select a result or scroll down to browse more by type:", Options: options, PageSize: 15}
		var choice int
		if err := terminalui.AskOne(prompt, &choice); err != nil {
			return "", nil
		}
		if choice >= categoryStart {
			return r.handleSearch(categories[choice-categoryStart].scope, queryParts, token)
		}
		if offset > 0 && choice == 0 {
			offset -= limit
			continue
		}
		index := choice
		if offset > 0 {
			index--
		}
		if next && index == len(items) {
			offset += limit
			continue
		}
		selected = items[index]
		break
	}
	if selected.Type == "Label" {
		return r.browseLabel(selected, token)
	}
	quality, err := r.promptForQuality(selected, token)
	if err != nil {
		return "", fmt.Errorf("could not process quality selection: %w", err)
	}
	if quality == "" {
		fmt.Println("Selection cancelled.")
		return "", nil
	}
	if quality != "default" {
		r.setDlFlags(quality)
	}
	return selected.URL, nil
}

// QualityOption holds information about a downloadable quality.

type QualityOption struct {
	ID          string
	Description string
}

// setDlFlags configures the global download flags based on the user's quality selection.

func (r *Runner) setDlFlags(quality string) {
	r.Flags.Atmos = false
	r.Flags.DolbyAudio = false
	r.Flags.AAC = false

	switch quality {
	case "atmos":
		r.Flags.Atmos = true
		fmt.Println("Quality set to: Dolby Atmos")
	case "dolby-audio":
		r.Flags.Atmos, r.Flags.DolbyAudio = true, true
		fmt.Println("Quality set to: Dolby Audio")
	case "binaural", "downmix":
		r.Flags.AAC = true
		r.Config.Media.AacType = "aac-" + quality
		fmt.Println("Quality set to: " + quality)
	case "aac":
		r.Flags.AAC = true
		r.Config.Media.AacType = "aac"
		fmt.Println("Quality set to: High-Quality (AAC)")
	case "alac":
		fmt.Println("Quality set to: Lossless (ALAC)")
	}
}

// promptForQuality asks the user to select a download quality for the chosen media.

func (r *Runner) promptForQuality(item SearchResultItem, token string) (string, error) {
	if r.Flags.LyricOnly || r.Flags.GetURL || (r.Flags.Refresh && !r.wantsRefresh("Audio")) {
		return "default", nil
	}
	if item.Type == "Artist" {
		fmt.Println("Artist selected. Proceeding to list all albums/videos.")
		return "default", nil
	}
	if item.Type == "Video" {
		fmt.Println("Music video selected. Using music video settings.")
		return "default", nil
	}

	fmt.Printf("\nFetching available qualities for: %s\n", item.Name)

	qualities := []QualityOption{
		{ID: "alac", Description: "Lossless (ALAC)"},
		{ID: "aac", Description: "High-Quality (AAC)"},
		{ID: "surround", Description: "Surround"},
	}
	qualityOptions := []string{}
	for _, q := range qualities {
		qualityOptions = append(qualityOptions, q.Description)
	}

	prompt := &survey.Select{
		Message:  "Select a quality to download:",
		Options:  qualityOptions,
		PageSize: 5,
	}

	selectedIndex := 0
	err := terminalui.AskOne(prompt, &selectedIndex)
	if err != nil {
		// This can happen if the user presses Ctrl+C
		return "", nil
	}

	if qualities[selectedIndex].ID == "surround" {
		options := []QualityOption{
			{ID: "atmos", Description: "Dolby Atmos"},
			{ID: "dolby-audio", Description: "Dolby Audio"},
			{ID: "binaural", Description: "Binaural (2ch AAC)"},
			{ID: "downmix", Description: "Downmix (2ch AAC)"},
		}
		labels := make([]string, len(options))
		for i, option := range options {
			labels[i] = option.Description
		}
		var choice int
		if err := terminalui.AskOne(&survey.Select{Message: "Select a surround format:", Options: labels, PageSize: len(labels)}, &choice); err != nil {
			return "", nil
		}
		return options[choice].ID, nil
	}
	return qualities[selectedIndex].ID, nil
}

// handleSearch manages the entire interactive search process.

func (r *Runner) handleSearch(searchType string, queryParts []string, token string) (string, error) {
	if searchType == "" {
		return r.handleTopSearch(queryParts, token)
	}
	query := strings.Join(queryParts, " ")
	validTypes := map[string]bool{"album": true, "song": true, "artist": true, "video": true, "label": true, "playlist": true}
	if !validTypes[searchType] {
		return "", fmt.Errorf("invalid search type: %s. Use 'album', 'song', 'artist', 'video', 'playlist', or 'label'", searchType)
	}

	fmt.Printf("Searching for %ss: \"%s\" in storefront \"%s\"\n", searchType, query, r.Config.General.Storefront)

	offset := 0
	limit := 15 // Increased limit for better navigation

	for {
		results, hasNext, err := ampapi.SearchWeb(r.Config.General.Storefront, query, searchType, r.Config.General.Language, token, limit, offset)
		if err != nil {
			return "", fmt.Errorf("error fetching search results: %w", err)
		}

		var items []SearchResultItem
		var displayOptions []string

		// Special options for navigation
		const prevPageOpt = "⬅️  Previous Page"
		const nextPageOpt = "➡️  Next Page"

		// Add previous page option if applicable
		if offset > 0 {
			displayOptions = append(displayOptions, prevPageOpt)
		}

		for _, result := range results {
			item, label, ok := topSearchItem(result, r.Config.General.Storefront)
			if !ok {
				continue
			}
			// Scoped search already identifies the result type.
			label = strings.TrimPrefix(label, "["+item.Type+"] ")
			items = append(items, item)
			displayOptions = append(displayOptions, label)
		}

		if len(items) == 0 && offset == 0 && !hasNext {
			fmt.Println("No results found.")
			return "", nil
		}

		// Add next page option if applicable
		if hasNext {
			displayOptions = append(displayOptions, nextPageOpt)
		}

		prompt := &survey.Select{
			Message:  "Use arrow keys to navigate, Enter to select:",
			Options:  displayOptions,
			PageSize: limit, // Show a full page of results
		}

		selectedIndex := 0
		err = terminalui.AskOne(prompt, &selectedIndex)
		if err != nil {
			// User pressed Ctrl+C
			return "", nil
		}

		selectedOption := displayOptions[selectedIndex]

		// Handle pagination
		if selectedOption == nextPageOpt {
			offset += limit
			continue
		}
		if selectedOption == prevPageOpt {
			offset -= limit
			continue
		}

		// Adjust index to match the `items` slice if "Previous Page" was an option
		itemIndex := selectedIndex
		if offset > 0 {
			itemIndex--
		}

		selectedItem := items[itemIndex]
		if selectedItem.Type == "Label" {
			return r.browseLabel(selectedItem, token)
		}

		quality, err := r.promptForQuality(selectedItem, token)
		if err != nil {
			return "", fmt.Errorf("could not process quality selection: %w", err)
		}
		if quality == "" { // User cancelled quality selection
			fmt.Println("Selection cancelled.")
			return "", nil
		}

		if quality != "default" {
			r.setDlFlags(quality)
		}

		return selectedItem.URL, nil
	}
}

// END: New functions for search functionality

// CONVERSION FEATURE: Determine if source codec is lossy (rough heuristic by extension/codec name).

func (r *Runner) browseLabel(label SearchResultItem, token string) (string, error) {
	views := []string{"Top Releases", "Latest Releases"}
	var selected int
	if err := terminalui.AskOne(&survey.Select{Message: "Browse " + label.Name + ":", Options: views}, &selected); err != nil {
		return "", nil
	}
	view := []string{"top-releases", "latest-releases"}[selected]
	const limit = 20
	offset := 0
	for {
		results, next, err := ampapi.LabelReleases(r.Config.General.Storefront, label.ID, view, r.Config.General.Language, token, r.Config.General.MediaUserToken, limit, offset)
		if err != nil {
			return "", err
		}
		items := make([]SearchResultItem, 0, len(results))
		labels := []string{}
		if offset > 0 {
			labels = append(labels, "Previous Page")
		}
		for _, result := range results {
			item, label, ok := topSearchItem(result, r.Config.General.Storefront)
			if ok && item.Type == "Album" {
				items = append(items, item)
				labels = append(labels, label)
			}
		}
		if next {
			labels = append(labels, "Next Page")
		}
		if len(labels) == 0 {
			fmt.Println("No releases found.")
			return "", nil
		}
		var choice int
		if err := terminalui.AskOne(&survey.Select{Message: views[selected] + ":", Options: labels, PageSize: 15}, &choice); err != nil {
			return "", nil
		}
		if offset > 0 && choice == 0 {
			offset -= limit
			continue
		}
		idx := choice
		if offset > 0 {
			idx--
		}
		if next && idx == len(items) {
			offset += limit
			continue
		}
		if idx < 0 || idx >= len(items) {
			return "", fmt.Errorf("invalid release selection")
		}
		item := items[idx]
		quality, err := r.promptForQuality(item, token)
		if err != nil || quality == "" {
			return "", err
		}
		if quality != "default" {
			r.setDlFlags(quality)
		}
		r.selectedLabel = &label
		return item.URL, nil
	}
}
