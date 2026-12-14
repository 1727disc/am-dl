package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	ampapi "amdl/internal/amp-api"
	"amdl/internal/classical"
	"amdl/internal/download"
	"amdl/internal/model"
)

// handleClassicalRecording resolves and validates the complete selection before writing.
func (r *Runner) handleClassicalRecording(raw, token string) (bool, error) {
	req, matched, err := classical.ParseRecordingURL(raw, r.Config.General.Language)
	if !matched || err != nil {
		return matched, err
	}
	rec, err := classical.NewClient(download.Client).Fetch(context.Background(), req)
	if err != nil {
		return true, err
	}
	album := model.NewAlbum(req.Storefront, rec.AlbumID)
	if err := album.GetResp(token, req.Language); err != nil {
		return true, err
	}
	if len(album.Resp.Data) == 0 {
		return true, fmt.Errorf("empty album response")
	}
	byID := make(map[string]model.Track, len(album.Tracks))
	for _, track := range album.Tracks {
		byID[track.ID] = track
	}
	tracks := make([]model.Track, 0, len(rec.Tracks))
	for _, movement := range rec.Tracks {
		track, ok := byID[movement.SongID]
		if !ok || track.Type != "songs" {
			return true, fmt.Errorf("recording track %s missing from album", movement.SongID)
		}
		track.Classical = &model.ClassicalContext{RecordingID: req.RecordingID, WorkTitle: rec.WorkTitle, Composer: rec.Composer, MovementTitle: movement.Title, Position: movement.Position, Count: movement.Count, Conductor: strings.Join(movement.Conductors, ", ")}
		tracks = append(tracks, track)
	}
	if len(tracks) == 0 {
		return true, fmt.Errorf("recording contains no tracks")
	}
	if r.Flags.Debug && !r.Flags.LyricOnly {
		for i, track := range tracks {
			fmt.Printf("\nTrack %d of %d: %s\n", i+1, len(tracks), track.Classical.MovementTitle)
			manifest, err := ampapi.GetSongResp(req.Storefront, track.ID, req.Language, token)
			if err != nil || len(manifest.Data) == 0 {
				fmt.Printf("Failed to get manifest: %v\n", err)
				continue
			}
			playlist := manifest.Data[0].Attributes.ExtendedAssetUrls.EnhancedHls
			if r.Config.Media.GetM3u8Mode == "all" || (r.Config.Media.GetM3u8Mode == "hires" && contains(track.Resp.Attributes.AudioTraits, "hi-res-lossless")) {
				if device, err := r.checkM3u8(track.ID, "song"); err == nil && strings.HasSuffix(device, ".m3u8") {
					playlist = device
				}
			}
			if playlist == "" {
				fmt.Println("No audio manifest available.")
				continue
			}
			if _, _, err := r.extractMedia(playlist, true); err != nil {
				fmt.Println("Failed to inspect manifest:", err)
			}
		}
		return true, nil
	}
	if r.Flags.Refresh && r.wantsRefresh("Artist information") {
		return true, fmt.Errorf("Classical recording links do not yet support artist information refresh")
	}
	if r.Flags.Select {
		return true, fmt.Errorf("Classical recordings do not yet support --select")
	}
	codec := "ALAC"
	if r.Flags.Atmos {
		codec = "ATMOS"
	} else if r.Flags.AAC {
		codec = "AAC"
	}
	pattern := r.Config.Paths.AlbumFolder + r.Config.Paths.ClassicalRecordingFolder
	quality, codec := r.albumFolderQuality(album, tracks[0].Resp, token, pattern, codec)
	artistFolder := filepath.Join(r.classicalAudioOutputRoot(), forbiddenNames.ReplaceAllString(r.artistFolderName(album.Resp.Data[0]), "_"))
	albumName := r.albumFolderName(r.Config.Paths.AlbumFolder, album.Resp.Data[0], rec.AlbumID, quality, codec)
	albumDir, err := r.prepareAlbumFolder(artistFolder, albumName, r.Config.Paths.Versioning && !r.Flags.Refresh && !r.Flags.LyricOnly)
	if err != nil {
		return true, err
	}
	recordingPattern := strings.NewReplacer(
		"{WorkName}", r.LimitString(rec.WorkTitle),
		"{ComposerName}", r.LimitString(rec.Composer),
		"{RecordingId}", req.RecordingID,
	).Replace(r.Config.Paths.ClassicalRecordingFolder)
	recordingName := r.albumFolderName(recordingPattern, album.Resp.Data[0], rec.AlbumID, quality, codec)
	dir, err := r.prepareCollectionFolder(albumDir, recordingName)
	if err != nil {
		return true, err
	}

	masterDir := filepath.Join(r.classicalMasterRoot(), "Recordings", assetFolderName(rec.Composer, ""), assetFolderName(rec.WorkTitle, req.RecordingID))
	if err := r.registerSharedAssetDirInRoot(dir, masterDir, r.classicalMasterRoot()); err != nil {
		return true, err
	}
	if !r.Flags.LyricOnly && ((r.Config.Metadata.Extras.SaveReleaseExtras && r.downloadCategory("Album information")) || (r.Config.Metadata.Artwork.SaveReleaseAnimated && r.downloadCategory("Motion Artwork"))) {
		if err := r.withSharedAssets(dir, "", func(shared string) error {
			err := r.saveClassicalAlbumExtras(shared, req.Storefront, rec.AlbumID, req.Language)
			if shared != dir {
				if syncErr := r.syncSharedAssets(filepath.Join(shared, "release-extra"), filepath.Join(dir, "release-extra"), true); syncErr != nil {
					return fmt.Errorf("share Classical album extras: %w", syncErr)
				}
			}
			return err
		}); err != nil {
			fmt.Println("Warning: Classical album extras:", err)
		}
	}
	cover := existingCoverPath(dir)
	if !r.Flags.LyricOnly && (!r.Flags.Refresh || r.wantsRefresh("Covers")) {
		var err error
		cover, err = r.writeCover(dir, "cover", album.GetArtwork())
		if err != nil {
			fmt.Println("Warning: could not save cover:", err)
		}
	}
	for i := range tracks {
		tracks[i].TaskNum = i + 1
		tracks[i].TaskTotal = len(tracks)
		tracks[i].SaveDir = dir
		tracks[i].CoverPath = cover
		tracks[i].Codec = codec
		r.ripTrack(&tracks[i], token, r.Config.General.MediaUserToken)
	}
	return true, nil
}
