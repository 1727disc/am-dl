package app

import (
	ampapi "amdl/internal/amp-api"
	"amdl/internal/download"
	"amdl/internal/model"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// handlePrivateLibrary handles internal URLs produced by the library browser.
func (r *Runner) handlePrivateLibrary(raw, token string) (bool, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() != "music.apple.com" {
		return false, nil
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 4 || parts[1] != "private-library" {
		return false, nil
	}
	kind, id := parts[2], parts[3]
	if kind != "songs" && kind != "albums" && kind != "playlists" {
		return true, fmt.Errorf("unsupported library item")
	}
	if r.Flags.LyricOnly {
		return true, fmt.Errorf("lyrics-only mode is not available for private library items")
	}
	if r.Flags.Refresh && !r.wantsRefresh("Audio") {
		return true, fmt.Errorf("only audio refresh is supported for private library items")
	}
	item, err := ampapi.GetLibraryItem(kind, id, token, r.Config.General.MediaUserToken)
	if err != nil {
		return true, err
	}
	tracks := []ampapi.LibrarySearchItem{item}
	if kind != "songs" {
		tracks, err = ampapi.GetLibraryTracks(kind, id, token, r.Config.General.MediaUserToken)
		if err != nil {
			return true, err
		}
	}
	if len(tracks) == 0 {
		return true, fmt.Errorf("library collection contains no tracks")
	}
	fmt.Printf("Library %s: %s\n", strings.TrimSuffix(kind, "s"), item.Attributes.Name)
	var failures int
	for i, track := range tracks {
		if track.Type != "library-songs" {
			fmt.Printf("Track %d: unsupported library type %s\n", i+1, track.Type)
			failures++
			continue
		}
		catalogType, catalogID, resolveErr := ampapi.ResolveLibraryCatalog(track, token, r.Config.General.MediaUserToken)
		if resolveErr == nil && catalogType == "songs" {
			fmt.Printf("Track %d of %d: %s (catalog)\n", i+1, len(tracks), track.Attributes.Name)
			if err := r.ripSong(catalogID, token, parts[0], r.Config.General.MediaUserToken); err != nil {
				fmt.Println("Library track failed:", err)
				failures++
			}
			continue
		}
		if resolveErr != nil && !errors.Is(resolveErr, ampapi.ErrNoLibraryCatalog) {
			fmt.Println("Library track lookup failed:", resolveErr)
			failures++
			continue
		}
		if err := r.downloadLibraryUpload(track, item, kind, i+1, len(tracks), token); err != nil {
			fmt.Printf("Track %d failed: %v\n", i+1, err)
			r.State.Counter.Error++
			failures++
		}
	}
	if failures > 0 {
		return true, fmt.Errorf("%d library tracks could not be downloaded", failures)
	}
	return true, nil
}

func (r *Runner) downloadLibraryUpload(item, collection ampapi.LibrarySearchItem, kind string, number, total int, token string) error {
	r.State.Counter.Total++
	attrs := item.Attributes
	artist := assetFolderName(attrs.ArtistName, "")
	album := assetFolderName(attrs.AlbumName, "")
	if kind == "playlists" {
		artist = "Apple Music"
		album = assetFolderName(collection.Attributes.Name, "")
	}
	folder := filepath.Join(r.Config.Paths.Aac, artist, album)
	if err := os.MkdirAll(folder, 0755); err != nil {
		return err
	}
	track := &model.Track{ID: item.ID, TaskNum: number, TaskTotal: total, Codec: "AAC"}
	track.Resp.Attributes.Name = attrs.Name
	track.Resp.Attributes.ArtistName = attrs.ArtistName
	track.Resp.Attributes.TrackNumber = attrs.TrackNumber
	track.Resp.Attributes.DiscNumber = attrs.DiscNumber
	if kind == "playlists" {
		track.PreType = "playlists"
	}
	name := strings.TrimSpace(forbiddenNames.ReplaceAllString(r.trackFileName(track, ""), "_"))
	if name == "" || name == "." || name == ".." {
		name = assetFolderName(attrs.Name, item.ID)
	}
	signedURL, ext, err := ampapi.GetLibraryUploadURL(item.ID, token, r.Config.General.MediaUserToken)
	if err != nil {
		return err
	}
	path := filepath.Join(folder, name+"."+ext)
	if _, err := os.Stat(path); err == nil && !r.wantsRefresh("Audio") {
		fmt.Printf("Track %d of %d: %s already exists\n", number, total, attrs.Name)
		r.State.Counter.Success++
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	req, err := http.NewRequest(http.MethodGet, signedURL, nil)
	if err != nil {
		return fmt.Errorf("invalid private audio URL")
	}
	resp, err := download.Client.Do(req)
	if err != nil {
		return fmt.Errorf("private audio download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("private audio download returned HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(folder, ".library-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	written, copyErr := io.Copy(tmp, resp.Body)
	closeErr := tmp.Close()
	if copyErr != nil {
		return fmt.Errorf("private audio download interrupted")
	}
	if written == 0 || (resp.ContentLength >= 0 && written != resp.ContentLength) {
		return fmt.Errorf("private audio download was empty or incomplete")
	}
	if closeErr != nil {
		return closeErr
	}
	if r.wantsRefresh("Audio") {
		err = os.Rename(tmp.Name(), path)
	} else {
		err = os.Link(tmp.Name(), path)
	}
	if err != nil {
		return fmt.Errorf("save private audio: %w", err)
	}
	fmt.Printf("Track %d of %d: %s (uploaded audio)\n", number, total, attrs.Name)
	r.State.Counter.Success++
	return nil
}
