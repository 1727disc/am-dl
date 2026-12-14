package app

import (
	ampapi "amdl/internal/amp-api"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func albumDuration(ms int64) string {
	h := ms / 3600000
	m := (ms / 60000) % 60
	s := (ms / 1000) % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d.%03d", h, m, s, ms%1000)
	}
	return fmt.Sprintf("%d:%02d.%03d", m, s, ms%1000)
}

func renderAlbumInfo(album *ampapi.AlbumRespData) (string, error) {
	if album == nil {
		return "", fmt.Errorf("missing album metadata")
	}
	a := album.Attributes
	var lines []string
	if a.Name != "" {
		lines = append(lines, "Album: "+a.Name)
	}
	if a.ArtistName != "" {
		lines = append(lines, "Artist: "+a.ArtistName)
	}
	if len(a.GenreNames) > 0 {
		lines = append(lines, "Genres: "+strings.Join(a.GenreNames, ", "))
	}
	if a.ReleaseDate != "" {
		lines = append(lines, "Release date: "+a.ReleaseDate)
	}
	if a.Copyright != "" {
		lines = append(lines, "Copyright: "+a.Copyright)
	}
	tracks := album.Relationships.Tracks.Data
	var total int64
	complete := len(tracks) > 0 && album.Relationships.Tracks.Next == "" && (a.TrackCount == 0 || len(tracks) == a.TrackCount)
	for _, track := range tracks {
		if track.Attributes.DurationInMillis <= 0 {
			complete = false
		} else {
			total += int64(track.Attributes.DurationInMillis)
		}
	}
	if complete {
		lines = append(lines, "Album length: "+albumDuration(total))
	}
	var formats []string
	if contains(a.AudioTraits, "hi-res-lossless") {
		formats = append(formats, "Hi-Res Lossless")
	} else if contains(a.AudioTraits, "lossless") {
		formats = append(formats, "Lossless")
	}
	if a.IsAppleDigitalMaster || a.IsMasteredForItunes {
		formats = append(formats, "Apple Digital Master")
	}
	if contains(a.AudioTraits, "atmos") {
		formats = append(formats, "Dolby Atmos")
	}
	if contains(a.AudioTraits, "dolby-audio") || contains(a.AudioTraits, "ac3") {
		formats = append(formats, "Dolby Audio")
	}
	if len(a.AudioTraits) == 1 && a.AudioTraits[0] == "lossy-stereo" {
		formats = append(formats, "AAC only")
	}
	if len(formats) > 0 {
		lines = append(lines, "Audio: "+strings.Join(formats, " · "))
	}
	short := strings.TrimSpace(a.EditorialNotes.Short)
	if short == "" {
		short = strings.TrimSpace(a.PlainEditorialNotes.Short)
	}
	standard := strings.TrimSpace(a.EditorialNotes.Standard)
	if standard == "" {
		standard = strings.TrimSpace(a.PlainEditorialNotes.Standard)
	}
	if short != "" {
		lines = append(lines, "", "Short description:", short)
	}
	if standard != "" {
		lines = append(lines, "", "Standard description:", standard)
	}
	if len(tracks) > 0 {
		lines = append(lines, "", "Tracks:")
		previousDisc := 0
		discPositions := make(map[int]int)
		for _, track := range tracks {
			disc := track.Attributes.DiscNumber
			if disc <= 0 {
				disc = 1
			}
			discPositions[disc]++
			if disc != previousDisc {
				lines = append(lines, "", fmt.Sprintf("Disc %d", disc))
				previousDisc = disc
			}
			number := track.Attributes.TrackNumber
			if number <= 0 {
				number = discPositions[disc]
			}
			marker := " "
			if track.Meta.Popularity != nil && *track.Meta.Popularity > 0.7 {
				marker = "•"
			}
			label := fmt.Sprintf("%s %d %s", marker, number, track.Attributes.Name)
			var details []string
			if track.Attributes.DurationInMillis > 0 {
				details = append(details, albumDuration(int64(track.Attributes.DurationInMillis)))
			}
			if track.Attributes.ReleaseDate != "" {
				details = append(details, "released "+track.Attributes.ReleaseDate)
			}
			if len(details) > 0 {
				label += " (" + strings.Join(details, "; ") + ")"
			}
			lines = append(lines, label)
		}
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// albumInformation applies optional storefront/language overrides only to the
// saved information, keeping the playback and track metadata flow unchanged.
func (r *Runner) albumInformation(id, storefront, token string, current *ampapi.AlbumRespData) (*ampapi.AlbumRespData, error) {
	standardRegion, standardLanguage := r.Config.General.Storefront, r.Config.General.Language
	region, language := standardRegion, standardLanguage
	if r.Config.General.MetadataStorefront != "" {
		region = r.Config.General.MetadataStorefront
	}
	if r.Config.General.MetadataLanguage != "" {
		language = r.Config.General.MetadataLanguage
	}
	standard := func() (*ampapi.AlbumRespData, error) {
		if storefront == standardRegion {
			return current, nil
		}
		response, err := ampapi.GetAlbumResp(standardRegion, id, standardLanguage, token)
		if err != nil {
			return nil, fmt.Errorf("album information from standard storefront %s: %w", standardRegion, err)
		}
		return &response.Data[0], nil
	}
	var selected *ampapi.AlbumRespData
	var err error
	if region == storefront && language == standardLanguage {
		selected = current
	} else {
		var response *ampapi.AlbumResp
		response, err = ampapi.GetAlbumResp(region, id, language, token)
		if err == nil {
			selected = &response.Data[0]
		}
	}
	if err != nil {
		if errors.Is(err, ampapi.ErrAlbumNotFound) && (region != standardRegion || language != standardLanguage) {
			fmt.Printf("Album information unavailable in %s; using the standard storefront and language.\n", region)
			return standard()
		}
		return nil, fmt.Errorf("album information from storefront %s: %w", region, err)
	}
	hasDescription := func(a *ampapi.AlbumRespData) bool {
		return strings.TrimSpace(a.Attributes.EditorialNotes.Short) != "" || strings.TrimSpace(a.Attributes.EditorialNotes.Standard) != "" || strings.TrimSpace(a.Attributes.PlainEditorialNotes.Short) != "" || strings.TrimSpace(a.Attributes.PlainEditorialNotes.Standard) != ""
	}
	if (region != standardRegion || language != standardLanguage) && !hasDescription(selected) {
		fallback, err := standard()
		if err != nil {
			return nil, err
		}
		if hasDescription(fallback) {
			fmt.Println("Album description unavailable for the requested metadata settings; using the standard storefront and language for the description.")
			copy := *selected
			copy.Attributes.EditorialNotes = fallback.Attributes.EditorialNotes
			copy.Attributes.PlainEditorialNotes = fallback.Attributes.PlainEditorialNotes
			selected = &copy
		} else {
			fmt.Println("Album description unavailable in both the requested and standard metadata settings.")
		}
	} else if !hasDescription(selected) {
		fmt.Println("No album description available in the standard storefront and language.")
	}
	return selected, nil
}

// writeAlbumInfoAtomic avoids leaving a partial file if writing fails.
func writeAlbumInfoAtomic(path string, content []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".release-info-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0644); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

var albumInfoTrackLine = regexp.MustCompile(`^(?:•| ) [0-9]+ |^[0-9]+\. |^Disc [0-9]+$`)

// mergeAlbumInfo updates a recognized generated track section and preserves the header.
func mergeAlbumInfo(outputPath, rendered string) (string, error) {
	previous, err := os.ReadFile(outputPath)
	if os.IsNotExist(err) {
		return rendered, nil
	}
	if err != nil {
		return "", err
	}
	old := string(previous)
	const delimiter = "\nTracks:\n"
	pos, newPos := strings.Index(old, delimiter), strings.Index(rendered, delimiter)
	if pos < 0 || newPos < 0 {
		return "", fmt.Errorf("existing %s has no recognizable track section; preserve it and rename it before updating", filepath.Base(outputPath))
	}
	for _, line := range strings.Split(old[pos+len(delimiter):], "\n") {
		if strings.TrimSpace(line) != "" && !albumInfoTrackLine.MatchString(line) {
			return "", fmt.Errorf("existing %s contains unrecognized text in its track section; preserve it and rename it before updating", filepath.Base(outputPath))
		}
	}
	header := old[:pos]
	newHeader := rendered[:newPos]
	// Preserve existing notes and user edits while adding the newly supported
	// audio line to older generated files that do not already contain it.
	if !strings.HasPrefix(header, "Audio: ") && !strings.Contains(header, "\nAudio: ") {
		for _, line := range strings.Split(newHeader, "\n") {
			if !strings.HasPrefix(line, "Audio: ") {
				continue
			}
			insert := len(header)
			for _, marker := range []string{"\n\nShort description:", "\n\nStandard description:"} {
				if i := strings.Index(header, marker); i >= 0 && i < insert {
					insert = i
				}
			}
			header = header[:insert] + "\n" + line + header[insert:]
			break
		}
	}
	return header + rendered[newPos:], nil
}

func saveFullAlbumInfo(dir string, album *ampapi.AlbumRespData) error {
	if album == nil {
		return fmt.Errorf("missing album metadata")
	}
	rendered, err := renderAlbumInfo(album)
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "release-extra")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, "release-info.txt")
	if len(album.Relationships.Tracks.Data) > 0 {
		rendered, err = mergeAlbumInfo(path, rendered)
	} else if _, statErr := os.Stat(path); statErr == nil {
		return nil
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	if err != nil {
		return err
	}
	if existing, readErr := os.ReadFile(path); readErr == nil && string(existing) == rendered {
		return nil
	} else if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	return writeAlbumInfoAtomic(path, []byte(rendered))
}

func renderPlaylistInfo(playlist *ampapi.PlaylistRespData) (string, error) {
	if playlist == nil {
		return "", fmt.Errorf("missing playlist metadata")
	}
	a := playlist.Attributes
	var lines []string
	if a.Name != "" {
		lines = append(lines, "Playlist: "+a.Name)
	}
	if a.CuratorName != "" {
		lines = append(lines, "Curator: "+a.CuratorName)
	}
	if a.LastModifiedDate != "" {
		lines = append(lines, "Last updated: "+a.LastModifiedDate)
	}
	tracks := playlist.Relationships.Tracks.Data
	complete := len(tracks) > 0 && playlist.Relationships.Tracks.Next == "" && (a.TrackCount == 0 || len(tracks) == a.TrackCount)
	var total int64
	for _, track := range tracks {
		if track.Attributes.DurationInMillis <= 0 {
			complete = false
		} else {
			total += int64(track.Attributes.DurationInMillis)
		}
	}
	if complete {
		lines = append(lines, "Playlist length: "+albumDuration(total))
	}
	short, standard := strings.TrimSpace(a.EditorialNotes.Short), strings.TrimSpace(a.EditorialNotes.Standard)
	if short == "" {
		short = strings.TrimSpace(a.Description.Short)
	}
	if standard == "" {
		standard = strings.TrimSpace(a.Description.Standard)
	}
	if short != "" {
		lines = append(lines, "", "Short description:", short)
	}
	if standard != "" {
		lines = append(lines, "", "Standard description:", standard)
	}
	if len(tracks) > 0 {
		lines = append(lines, "", "Tracks:", "", "Disc 1")
		for i, track := range tracks {
			marker := " "
			if track.Meta.Popularity != nil && *track.Meta.Popularity > 0.7 {
				marker = "•"
			}
			label := fmt.Sprintf("%s %d %s", marker, i+1, track.Attributes.Name)
			var details []string
			if track.Attributes.DurationInMillis > 0 {
				details = append(details, albumDuration(int64(track.Attributes.DurationInMillis)))
			}
			if track.Attributes.ReleaseDate != "" {
				details = append(details, "released "+track.Attributes.ReleaseDate)
			}
			if len(details) > 0 {
				label += " (" + strings.Join(details, "; ") + ")"
			}
			lines = append(lines, label)
		}
	}
	return strings.Join(lines, "\n") + "\n", nil
}

func saveFullPlaylistInfo(dir string, playlist *ampapi.PlaylistRespData) error {
	rendered, err := renderPlaylistInfo(playlist)
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "release-extra")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, "release-info.txt")
	if len(playlist.Relationships.Tracks.Data) > 0 {
		rendered, err = mergeAlbumInfo(path, rendered)
	} else if _, statErr := os.Stat(path); statErr == nil {
		return nil
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	if err != nil {
		return err
	}
	if existing, readErr := os.ReadFile(path); readErr == nil && string(existing) == rendered {
		return nil
	} else if readErr != nil && !os.IsNotExist(readErr) {
		return readErr
	}
	return writeAlbumInfoAtomic(path, []byte(rendered))
}
