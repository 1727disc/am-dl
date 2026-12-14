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
	"sort"
	"strings"

	"amdl/internal/download"
)

var classicalArtistID = regexp.MustCompile(`^[0-9]+$`)

// saveClassicalArtistBiography writes the artist header's textual fields and all
// biography text components to the separate Classical artist destination.
func (r *Runner) saveClassicalArtistBiography(storefront, id, name string) error {
	if !classicalArtistID.MatchString(id) {
		return fmt.Errorf("invalid artist ID")
	}
	u := &url.URL{Scheme: "https", Host: "classical.music.apple.com", Path: "/api/classical/v10/query/view/" + storefront + "/artist/" + id}
	q := u.Query()
	q.Set("platform", "web")
	if r.Config.General.Language != "" {
		q.Set("l", r.Config.General.Language)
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
		return fmt.Errorf("Classical artist returned HTTP %d", resp.StatusCode)
	}
	var data struct {
		Header   map[string]json.RawMessage `json:"header"`
		Sections []struct {
			Type       string `json:"type"`
			Components []struct {
				Title string `json:"title"`
				Text  string `json:"text"`
			} `json:"components"`
		} `json:"sections"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&data); err != nil {
		return err
	}
	var lines []string
	labels := map[string]string{"title": "Name", "subtitle": "Roles", "startYear": "Start year", "endYear": "End year"}
	keys := []string{"title", "subtitle", "startYear", "endYear"}
	var extra []string
	for key := range data.Header {
		if _, ok := labels[key]; !ok && key != "type" {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	keys = append(keys, extra...)
	for _, key := range keys {
		var value string
		if json.Unmarshal(data.Header[key], &value) != nil || strings.TrimSpace(value) == "" {
			continue
		}
		label := labels[key]
		if label == "" {
			label = key
		}
		lines = append(lines, label+": "+value)
	}
	for _, section := range data.Sections {
		if section.Type != "bio" {
			continue
		}
		for _, c := range section.Components {
			if c.Text != "" {
				lines = append(lines, "", c.Text)
			}
		}
	}
	if len(lines) == 0 {
		return nil
	}
	root := r.Config.Paths.Classical
	if root == "" {
		root = "AM-Classical"
	}
	artistDir := filepath.Join(root, "Artists", assetFolderName(r.LimitString(name), id))
	masterDir := filepath.Join(r.Config.Paths.Master, "Classical", "Artists", assetFolderName(r.LimitString(name), id))
	if err := r.registerSharedAssetDir(artistDir, masterDir); err != nil {
		return err
	}
	content := []byte(strings.Join(lines, "\n") + "\n")
	return r.withSharedAssets(artistDir, "artist-extra", func(dir string) error {
		extra := filepath.Join(dir, "artist-extra")
		if err := os.MkdirAll(extra, 0755); err != nil {
			return err
		}
		path := filepath.Join(extra, "biography.txt")
		if r.wantsRefresh("Artist information") {
			return writeChangedAsset(path, content)
		}
		return writeFileIfAbsent(path, content)
	})
}
