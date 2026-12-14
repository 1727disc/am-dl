package app

import (
	"fmt"
	"strings"

	ampapi "amdl/internal/amp-api"
	"amdl/internal/model"
)

// artistFolderName and albumFolderName are shared by normal and Classical
// recordings so their existing template variables behave consistently.
func (r *Runner) artistFolderName(album ampapi.AlbumRespData) string {
	id := ""
	if len(album.Relationships.Artists.Data) > 0 {
		id = album.Relationships.Artists.Data[0].ID
	}
	name := strings.NewReplacer("{UrlArtistName}", r.LimitString(album.Attributes.ArtistName), "{ArtistName}", r.LimitString(album.Attributes.ArtistName), "{ArtistId}", id).Replace(r.Config.Paths.ArtistFolder)
	if strings.HasSuffix(name, ".") {
		name = strings.ReplaceAll(name, ".", "")
	}
	return strings.TrimSpace(name)
}

func (r *Runner) albumFolderName(pattern string, album ampapi.AlbumRespData, albumID, quality, codec string) string {
	a := album.Attributes
	var tags []string
	if (a.IsAppleDigitalMaster || a.IsMasteredForItunes) && r.Config.Paths.AppleMaster != "" {
		tags = append(tags, r.Config.Paths.AppleMaster)
	}
	if a.ContentRating == "explicit" && r.Config.Paths.Explicit != "" {
		tags = append(tags, r.Config.Paths.Explicit)
	}
	if a.ContentRating == "clean" && r.Config.Paths.Clean != "" {
		tags = append(tags, r.Config.Paths.Clean)
	}
	tag := strings.Join(tags, " ")
	return strings.NewReplacer(
		"{ReleaseDate}", a.ReleaseDate, "{ReleaseYear}", releaseYear(a.ReleaseDate),
		"{ArtistName}", r.LimitString(a.ArtistName), "{AlbumName}", r.LimitString(a.Name),
		"{UPC}", a.Upc, "{RecordLabel}", a.RecordLabel, "{Copyright}", a.Copyright,
		"{AlbumId}", albumID, "{Quality}", quality, "{Codec}", codec, "{Tag}", tag,
	).Replace(tagPattern(pattern, tag))
}

// albumFolderQuality resolves {Quality} only when a folder template needs it.
func (r *Runner) albumFolderQuality(album *model.Album, track ampapi.TrackRespData, token, pattern, codec string) (string, string) {
	if r.Flags.LyricOnly || !strings.Contains(pattern, "{Quality}") {
		return "", codec
	}
	if r.Flags.Atmos {
		return fmt.Sprintf("%dKbps", r.Config.Media.AtmosMax-2000), codec
	}
	if r.Flags.AAC && r.Config.Media.AacType == "aac-lc" {
		return "256Kbps", codec
	}
	manifest, err := ampapi.GetSongResp(album.Storefront, track.ID, album.Language, token)
	if err != nil || len(manifest.Data) == 0 {
		fmt.Printf("Failed to get manifest for folder quality: %v\n", err)
		return "", codec
	}
	playlist := manifest.Data[0].Attributes.ExtendedAssetUrls.EnhancedHls
	if playlist == "" {
		return "256Kbps", "AAC"
	}
	if r.Config.Media.GetM3u8Mode == "all" || (r.Config.Media.GetM3u8Mode == "hires" && contains(track.Attributes.AudioTraits, "hi-res-lossless")) {
		if device, err := r.checkM3u8(track.ID, "album"); err == nil && strings.HasSuffix(device, ".m3u8") {
			playlist = device
		}
	}
	_, quality, err := r.extractMedia(playlist, true)
	if err != nil {
		fmt.Printf("Failed to extract folder quality: %v\n", err)
	}
	return quality, codec
}
