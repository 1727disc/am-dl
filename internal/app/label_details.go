package app

import (
	ampapi "amdl/internal/amp-api"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

func (r *Runner) saveLabelDetails(dir, storefront, id, token, userToken string) error {
	info, err := ampapi.GetLabelDetails(storefront, id, r.Config.General.Language, token, userToken)
	if err != nil {
		return err
	}
	var problems []error
	about := info.Description.Standard
	if about == "" {
		about = info.Description.Short
	}
	if about != "" {
		if err := writeFileIfAbsent(filepath.Join(dir, "about.txt"), []byte(strings.TrimSpace(about)+"\n")); err != nil {
			problems = append(problems, err)
		}
	}
	images := []struct {
		name, url     string
		width, height int
	}{
		{"image.png", info.Artwork.URL, info.Artwork.Width, info.Artwork.Height},
		{"banner.png", info.EditorialArtwork.BannerUber.URL, info.EditorialArtwork.BannerUber.Width, info.EditorialArtwork.BannerUber.Height},
	}
	for _, image := range images {
		if image.url == "" {
			continue
		}
		if err := r.saveLabelImage(dir, image.name, image.url, image.width, image.height); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", image.name, err))
		}
	}
	return errors.Join(problems...)
}

func (r *Runner) saveLabelImage(dir, name, template string, width, height int) error {
	path := filepath.Join(dir, name)
	if exists, err := fileExists(path); err != nil {
		return err
	} else if exists {
		return nil
	}
	size := r.Config.Metadata.Artwork.Size
	if width > 0 && height > 0 {
		size = fmt.Sprintf("%dx%d", width, height)
	}
	imageURL, err := artistLogoImageURL(template, size)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".label-image-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = r.getCover(imageURL, tmp); err == nil {
		_, err = tmp.Seek(0, 0)
	}
	if err == nil {
		_, err = png.DecodeConfig(tmp)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	_, err = updateAssetFromTemp(tmp.Name(), path)
	return err
}
