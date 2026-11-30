package app

import (
	"encoding/json"
	"os"
	"path/filepath"
)

func (r *Runner) saveArtworkTraits(dir string, traits map[string][]string) error {
	for name, values := range traits {
		if len(values) == 0 {
			delete(traits, name)
		}
	}
	if len(traits) == 0 {
		return nil
	}
	data, err := json.MarshalIndent(traits, "", "  ")
	if err != nil {
		return err
	}
	dir = filepath.Join(dir, "release-extra")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	path := filepath.Join(dir, "artwork-traits.json")
	if r.wantsRefresh("Album information") {
		return writeChangedAsset(path, append(data, '\n'))
	}
	return writeFileIfAbsent(path, append(data, '\n'))
}
