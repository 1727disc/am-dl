package ampapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"amdl/internal/download"
)

// GetLibraryItem gets a personal-library object with its catalog relationship.
func GetLibraryItem(kind, id, token, userToken string) (LibrarySearchItem, error) {
	var response struct {
		Data []LibrarySearchItem `json:"data"`
	}
	var zero LibrarySearchItem
	if kind != "songs" && kind != "albums" && kind != "playlists" {
		return zero, fmt.Errorf("unsupported library type")
	}
	err := libraryRequest("/v1/me/library/"+kind+"/"+url.PathEscape(id), url.Values{"include": {"catalog"}}, token, userToken, &response)
	if err != nil {
		return zero, err
	}
	if len(response.Data) == 0 {
		return zero, fmt.Errorf("library item not found")
	}
	return response.Data[0], nil
}

// GetLibraryTracks follows a private collection's track pages in order.
func GetLibraryTracks(kind, id, token, userToken string) ([]LibrarySearchItem, error) {
	if kind != "albums" && kind != "playlists" {
		return nil, fmt.Errorf("unsupported library collection")
	}
	path := "/v1/me/library/" + kind + "/" + url.PathEscape(id) + "/tracks"
	params := url.Values{"limit": {"100"}, "include": {"catalog"}}
	seen := map[string]bool{}
	var tracks []LibrarySearchItem
	for path != "" {
		if seen[path] {
			return nil, fmt.Errorf("repeated library pagination cursor")
		}
		seen[path] = true
		var response struct {
			Data []LibrarySearchItem `json:"data"`
			Next string              `json:"next"`
		}
		if err := libraryRequest(path, params, token, userToken, &response); err != nil {
			return nil, err
		}
		tracks = append(tracks, response.Data...)
		params = nil
		if response.Next == "" {
			break
		}
		next, err := url.Parse(response.Next)
		if err != nil || next.IsAbs() || next.Host != "" || !strings.HasPrefix(next.Path, "/v1/me/library/") {
			return nil, fmt.Errorf("invalid library pagination link")
		}
		path = next.RequestURI()
	}
	return tracks, nil
}

// GetLibraryUploadURL requests a private upload using its universal library ID.
// Returned signed URLs must not be logged or exposed in errors.
func GetLibraryUploadURL(id, token, userToken string) (string, string, error) {
	payload, _ := json.Marshal(map[string]string{"universalLibraryId": id})
	req, err := http.NewRequest(http.MethodPost, "https://play.music.apple.com/WebObjects/MZPlay.woa/wa/webPlayback", bytes.NewReader(payload))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimPrefix(token, "Bearer "))
	req.Header.Set("X-Apple-Music-User-Token", userToken)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://music.apple.com")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := download.Client.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("library playback request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("library playback returned HTTP %d", resp.StatusCode)
	}
	var data struct {
		SongList []struct {
			Assets []struct {
				URL      string `json:"URL"`
				Metadata struct {
					FileExtension string `json:"fileExtension"`
				} `json:"metadata"`
			} `json:"assets"`
		} `json:"songList"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", "", fmt.Errorf("invalid library playback response")
	}
	for _, song := range data.SongList {
		for _, asset := range song.Assets {
			u, err := url.Parse(asset.URL)
			ext := strings.ToLower(strings.TrimPrefix(asset.Metadata.FileExtension, "."))
			if err == nil && u.Scheme == "https" && u.Hostname() != "" && (ext == "m4a" || ext == "mp3" || ext == "aac" || ext == "wav" || ext == "aiff") {
				return asset.URL, ext, nil
			}
		}
	}
	return "", "", fmt.Errorf("no supported direct uploaded audio available for this library item")
}
