package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"amdl/internal/download"
)

var classicalAlbumID = regexp.MustCompile(`^[0-9]+$`)

type classicalAlbumResponse struct {
	Title  string `json:"title"`
	Header struct {
		EditorialNotes struct {
			Title    string `json:"title"`
			Short    string `json:"short"`
			Standard string `json:"standard"`
		} `json:"editorialNotes"`
		UberArtwork map[string]struct {
			MotionArtwork struct {
				URL          string `json:"url"`
				PreviewFrame struct {
					URL string `json:"url"`
				} `json:"previewFrame"`
			} `json:"motionArtwork"`
		} `json:"uberArtwork"`
	} `json:"header"`
}

func (r *Runner) saveClassicalAlbumExtras(dir, storefront, id, language string) error {
	if !classicalAlbumID.MatchString(id) || len(storefront) != 2 || storefront[0] < 'a' || storefront[0] > 'z' || storefront[1] < 'a' || storefront[1] > 'z' {
		return fmt.Errorf("invalid Classical album identifier")
	}
	u := url.URL{Scheme: "https", Host: "classical.music.apple.com", Path: "/api/classical/v10/query/view/" + storefront + "/album/" + id}
	q := u.Query()
	q.Set("platform", "web")
	if language != "" {
		q.Set("l", language)
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := download.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Classical album returned HTTP %d", resp.StatusCode)
	}
	var album classicalAlbumResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&album); err != nil {
		return err
	}
	extra := filepath.Join(dir, "release-extra")
	if err := os.MkdirAll(extra, 0755); err != nil {
		return err
	}
	if r.Config.Metadata.Extras.SaveReleaseExtras && r.downloadCategory("Album information") {
		var lines []string
		if album.Title != "" {
			lines = append(lines, "Album: "+album.Title)
		}
		if album.Header.EditorialNotes.Title != "" {
			lines = append(lines, "", album.Header.EditorialNotes.Title)
		}
		if album.Header.EditorialNotes.Short != "" {
			lines = append(lines, "", "Short description:", album.Header.EditorialNotes.Short)
		}
		if album.Header.EditorialNotes.Standard != "" {
			lines = append(lines, "", "Standard description:", album.Header.EditorialNotes.Standard)
		}
		if len(lines) > 1 {
			path := filepath.Join(extra, "release-info.txt")
			content := []byte(strings.Join(lines, "\n") + "\n")
			if r.wantsRefresh("Album information") {
				err = writeChangedAsset(path, content)
			} else {
				err = writeFileIfAbsent(path, content)
			}
			if err != nil {
				return err
			}
		}
	}
	if r.Config.Metadata.Artwork.SaveReleaseAnimated && r.downloadCategory("Motion Artwork") {
		for _, kind := range []string{"phone", "tablet"} {
			artwork, ok := album.Header.UberArtwork[kind]
			if !ok {
				continue
			}
			if artwork.MotionArtwork.URL != "" {
				if err := r.downloadAnimatedArtwork(dir, "classical_"+kind, artwork.MotionArtwork.URL, true); err != nil {
					return fmt.Errorf("%s motion artwork: %w", kind, err)
				}
			}
			if r.Config.Metadata.Extras.SaveReleaseExtras && r.Config.Metadata.Extras.OrientationMotionPreviews && artwork.MotionArtwork.PreviewFrame.URL != "" {
				if err := r.saveMotionPreviewFrame(extra, "classical_"+kind, artwork.MotionArtwork.PreviewFrame.URL, 0, 0, "Album", true); err != nil {
					return fmt.Errorf("%s preview frame: %w", kind, err)
				}
			}
		}
	}
	return nil
}
