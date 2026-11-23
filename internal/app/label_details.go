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
	imagePath := filepath.Join(dir, "image.png")
	if info.Artwork.URL != "" {
		if exists, err := fileExists(imagePath); err != nil {
			problems = append(problems, err)
		} else if !exists {
			size := r.Config.Metadata.Artwork.Size
			if info.Artwork.Width > 0 && info.Artwork.Height > 0 {
				size = fmt.Sprintf("%dx%d", info.Artwork.Width, info.Artwork.Height)
			}
			imageURL, err := artistLogoImageURL(info.Artwork.URL, size)
			if err == nil {
				var tmp *os.File
				tmp, err = os.CreateTemp(dir, ".label-image-*.tmp")
				if err == nil {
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
					if err == nil {
						_, err = updateAssetFromTemp(tmp.Name(), imagePath)
					}
				}
			}
			if err != nil {
				problems = append(problems, err)
			}
		}
	}
	return errors.Join(problems...)
}
