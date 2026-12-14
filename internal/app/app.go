package app

import (
	"amdl/internal/config"
	"os"
	"path/filepath"
	"regexp"
)

var (
	forbiddenNames = regexp.MustCompile(`[/\\<>:"|?*]`)
)

type Flags struct {
	Atmos          bool
	DolbyAudio     bool
	AAC            bool
	Select         bool
	ArtistSelect   bool
	Debug          bool
	PrintJSON      bool
	GetURL         bool
	SaveM3U8       bool
	LyricOnly      bool
	Refresh        bool
	LiteServerFlag string
	Version        bool
	Update         bool
	CheckUpdate    bool
	Yes            bool
	ForceUpdate    bool
	MigrateConfig  bool
}

type State struct {
	Counter     Counter
	OKDict      map[string][]int
	AddedTracks []AddedTrack
}

type Runner struct {
	Config               config.ConfigSet
	Flags                Flags
	State                State
	artistVideoAttempts  map[artistVideoAttempt]bool
	sharedAssetDirs      map[string]string
	coverRefreshAttempts map[string]bool
	artistInfoAttempts   map[artistVideoAttempt]bool
	refreshSelection     map[string]bool
	albumVersionDirs     map[string]string
	selectedLabel        *SearchResultItem
}

type artistVideoAttempt struct {
	directory  string
	storefront string
	artistID   string
}

func NewRunner(cfg config.ConfigSet) *Runner {
	return &Runner{Config: cfg, State: State{OKDict: make(map[string][]int)}}
}

type AddedTrack struct {
	Path     string `json:"path"`
	Artist   string `json:"artist"`
	ArtistID string `json:"artist_id"`
	Album    string `json:"album"`
	Song     string `json:"song"`
}

// topLevelKeys returns the set of top-level YAML keys in data.

// contains reports whether item is present in slice.
func contains[T comparable](slice []T, item T) bool {
	for _, v := range slice {
		if v == item {
			return true
		}
	}
	return false
}

func (r *Runner) LimitString(s string) string {
	if len([]rune(s)) > r.Config.Paths.LimitMax {
		return string([]rune(s)[:r.Config.Paths.LimitMax])
	}
	return s
}

func fileExists(path string) (bool, error) {
	f, err := os.Stat(path)
	if err == nil {
		return !f.IsDir(), nil
	} else if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

// wantsRefresh reports whether a category was selected in refresh mode.
func (r *Runner) wantsRefresh(category string) bool {
	return r.Flags.Refresh && r.refreshSelection[category]
}

func (r *Runner) artistInformationOnlyRefresh() bool {
	return r.wantsRefresh("Artist information") && len(r.refreshSelection) == 1
}

func (r *Runner) downloadCategory(category string) bool {
	return !r.Flags.Refresh || r.wantsRefresh(category)
}

func (r *Runner) audioOutputRoot() string {
	if r.Flags.DolbyAudio {
		return filepath.Join(r.Config.Paths.Surround, "Dolby Audio")
	}
	if r.Flags.Atmos {
		return filepath.Join(r.Config.Paths.Surround, "Dolby Atmos")
	}
	if r.Flags.AAC {
		switch r.Config.Media.AacType {
		case "aac-binaural":
			return filepath.Join(r.Config.Paths.Surround, "Binaural")
		case "aac-downmix":
			return filepath.Join(r.Config.Paths.Surround, "Downmix")
		}
		return r.Config.Paths.Aac
	}
	return r.Config.Paths.Alac
}
