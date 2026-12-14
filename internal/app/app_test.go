package app

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	ampapi "amdl/internal/amp-api"
	"amdl/internal/config"
	"amdl/internal/download"
	"amdl/internal/model"

	"github.com/itouakirai/go-mp4tag"
)

type searchRoundTripFunc func(*http.Request) (*http.Response, error)

func (f searchRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func requireSymlinks(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "target"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target", filepath.Join(dir, "link")); err != nil {
		t.Skipf("symbolic links unavailable: %v", err)
	}
}

func TestSharedAssetPaths(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default()
	cfg.Paths.Symlinking = true
	cfg.Paths.Master = root
	r := NewRunner(cfg)
	if err := r.registerSharedAssetDir(filepath.Join(root, "Lossless"), filepath.Join(root, "Master", "Artist")); err == nil {
		t.Fatal("Master overlapping an output folder must be rejected")
	}
	name := assetFolderName(strings.Repeat("歌", 200), "12345")
	if len(name) > 210 || !strings.Contains(name, "[12345]") {
		t.Fatalf("unexpected long asset folder name: %q (%d bytes)", name, len(name))
	}
}

func TestSharedAssetsAcrossCodecs(t *testing.T) {
	requireSymlinks(t)
	root := t.TempDir()
	master := filepath.Join(root, "Master")
	coverRequests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		coverRequests++
		_, _ = w.Write([]byte("cover bytes"))
	}))
	defer server.Close()
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = server.Client()
	cfg := config.Default()
	cfg.Paths.Symlinking, cfg.Paths.Master = true, master
	cfg.Metadata.Artwork.Format = "jpg"
	cfg.Metadata.Lyrics.Format = "ttml"
	r := NewRunner(cfg)
	masterArtist := filepath.Join(master, "Artist [123]")
	masterRelease := filepath.Join(masterArtist, "Album [456]")
	var album ampapi.AlbumRespData
	album.Attributes.Name = "Album"
	track := &model.Track{ID: "789"}
	track.Resp.Attributes.Name = "Track"
	var sharedLyric, sharedVideo, sharedInfo, sharedArtist string
	for _, codec := range []string{"Lossless", "AAC", "Atmos"} {
		artistDir := filepath.Join(root, codec, "Artist")
		albumDir := filepath.Join(artistDir, "Album")
		if err := os.MkdirAll(albumDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := r.registerSharedAssetDir(artistDir, masterArtist); err != nil {
			t.Fatal(err)
		}
		if err := r.registerSharedAssetDir(albumDir, masterRelease); err != nil {
			t.Fatal(err)
		}
		if codec == "Atmos" {
			if err := os.WriteFile(filepath.Join(albumDir, "cover.jpg"), []byte("existing cover"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		cover, err := r.writeCover(albumDir, "cover", server.URL+"/{w}x{h}.jpg")
		if err != nil {
			t.Fatal(err)
		}
		if codec == "Atmos" {
			if info, err := os.Lstat(cover); err != nil || !info.Mode().IsRegular() {
				t.Fatalf("existing cover changed: %v", err)
			}
			if data, err := os.ReadFile(cover); err != nil || string(data) != "existing cover" {
				t.Fatalf("existing cover changed: %q %v", data, err)
			}
		} else if info, err := os.Lstat(cover); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("cover is not a symlink: %v", err)
		}
		lyricName := "01. Track " + codec + ".ttml"
		if err := r.writeLyrics(albumDir, lyricName, "<tt>shared</tt>", track); err != nil {
			t.Fatal(err)
		}
		manual := filepath.Join(albumDir, "existing.ttml")
		if err := os.WriteFile(manual, []byte("existing lyrics"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := r.writeLyrics(albumDir, "existing.ttml", "replacement", track); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(manual); err != nil || string(data) != "existing lyrics" {
			t.Fatalf("existing lyrics changed: %q, %v", data, err)
		}
		for _, format := range []string{"lrc", "txt"} {
			r.Config.Metadata.Lyrics.Format = format
			name := "shared." + format
			if err := r.writeLyrics(albumDir, name, "shared lyrics", track); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(albumDir, name)
			if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("%s should be linked to Master: %v", format, err)
			}
			target, err := filepath.EvalSymlinks(path)
			resolvedMaster, masterErr := filepath.EvalSymlinks(masterRelease)
			if err != nil || masterErr != nil || !pathWithin(resolvedMaster, target) || filepath.Ext(target) != "."+format {
				t.Fatalf("%s target = %q, %v", format, target, err)
			}
			if cached, found, err := r.cachedSharedLyrics(albumDir, track); err != nil || !found || cached != "shared lyrics" {
				t.Fatalf("cached %s lyrics %q, %v, %v", format, cached, found, err)
			}
		}
		r.Config.Metadata.Lyrics.Format = "ttml"
		if cached, found, err := r.cachedSharedLyrics(albumDir, track); err != nil || !found || cached != "<tt>shared</tt>" {
			t.Fatalf("cached lyrics %q, %v, %v", cached, found, err)
		}
		if err := r.withSharedAssets(albumDir, "release-extra", func(dir string) error { return saveFullAlbumInfo(dir, &album) }); err != nil {
			t.Fatal(err)
		}
		if err := r.withSharedAssets(albumDir, "", func(dir string) error {
			return writeFileIfAbsent(filepath.Join(dir, "square_animated_artwork.mp4"), []byte("motion"))
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.withSharedAssets(filepath.Join(albumDir, "release-extra"), "", func(dir string) error {
			return writeFileIfAbsent(filepath.Join(dir, "square_preview_frame.png"), []byte("preview"))
		}); err != nil {
			t.Fatal(err)
		}
		if err := r.withSharedAssets(artistDir, "artist-extra", func(dir string) error {
			extra := filepath.Join(dir, "artist-extra")
			if err := os.MkdirAll(extra, 0755); err != nil {
				return err
			}
			for _, name := range []string{"logo.png", "biography.txt", "colors.json", "artist_wide_animated_artwork.mp4"} {
				if err := writeFileIfAbsent(filepath.Join(extra, name), []byte(name)); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		for _, check := range []struct {
			path   string
			shared *string
		}{
			{filepath.Join(albumDir, lyricName), &sharedLyric},
			{filepath.Join(albumDir, "square_animated_artwork.mp4"), &sharedVideo},
			{filepath.Join(albumDir, "release-extra", "release-info.txt"), &sharedInfo},
			{filepath.Join(artistDir, "artist-extra", "biography.txt"), &sharedArtist},
		} {
			info, err := os.Lstat(check.path)
			if err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("%s is not a symlink: %v", check.path, err)
			}
			resolved, err := filepath.EvalSymlinks(check.path)
			if err != nil {
				t.Fatal(err)
			}
			if *check.shared == "" {
				*check.shared = resolved
			} else if *check.shared != resolved {
				t.Fatalf("%s resolves to different asset", check.path)
			}
		}
	}
	if coverRequests != 1 {
		t.Fatalf("cover downloaded %d times, want once", coverRequests)
	}
}

func TestLyricsOnlyReusesMasterAcrossRuns(t *testing.T) {
	requireSymlinks(t)
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	lyricsRequests := 0
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/v1/catalog/us/albums/123":
			body = `{"data":[{"attributes":{"name":"Album","artistName":"Artist"},"relationships":{"tracks":{"data":[{"id":"111","type":"songs","attributes":{"name":"Track","artistName":"Artist","trackNumber":1,"discNumber":1}}]}}}]}`
		case "/lyrics":
			lyricsRequests++
			body = `{"code":0,"data":{"lyrics":"<tt>shared</tt>"}}`
		default:
			t.Errorf("unexpected request: %s", req.URL.Path)
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	root := t.TempDir()
	cfg := config.Default()
	cfg.Paths.Symlinking = true
	cfg.Paths.Master = filepath.Join(root, "Master")
	cfg.Paths.Alac, cfg.Paths.Aac = filepath.Join(root, "Lossless"), filepath.Join(root, "AAC")
	cfg.Paths.ArtistFolder, cfg.Paths.AlbumFolder, cfg.Paths.SongFile = "{ArtistName}", "{AlbumName}", "{SongNumber}. {SongName}"
	cfg.General.LiteServer = "http://wrapper.test"
	cfg.Metadata.Lyrics.Format = "ttml"
	for _, aac := range []bool{false, true} {
		r := NewRunner(cfg)
		r.Flags.LyricOnly, r.Flags.AAC = true, aac
		if err := r.ripAlbum("123", "test-token", "us", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	var first string
	for _, codec := range []string{"Lossless", "AAC"} {
		path := filepath.Join(root, codec, "Artist", "Album", "01. Track.ttml")
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s is not a symlink: %v", path, err)
		}
		target, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = target
		} else if first != target {
			t.Fatalf("different Master lyrics: %s and %s", first, target)
		}
	}
	if lyricsRequests != 1 {
		t.Fatalf("lyrics requested %d times, want once", lyricsRequests)
	}
}

func TestDeduplicateMotionFiles(t *testing.T) {
	dir := t.TempDir()
	content := bytes.Repeat([]byte("motion artwork"), 20000)
	different := append([]byte(nil), content...)
	different[len(different)-1] ^= 1
	files := map[string][]byte{
		"square_preview_frame.png":       content,
		"square_video_preview_frame.png": content,
		"tall_preview_frame.png":         different,
		"cover.png":                      content,
		"song.m4a":                       content,
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := deduplicateMotionFiles(dir, "_preview_frame.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "square_video_preview_frame.png")); !os.IsNotExist(err) {
		t.Fatalf("duplicate remains: %v", err)
	}
	for _, name := range []string{"square_preview_frame.png", "tall_preview_frame.png", "cover.png", "song.m4a"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was not preserved: %v", name, err)
		}
	}
	temporary := filepath.Join(dir, "download.tmp")
	if err := os.WriteFile(temporary, content, 0600); err != nil {
		t.Fatal(err)
	}
	duplicate, err := duplicateMotionFile(temporary, "_preview_frame.png")
	if err != nil || filepath.Base(duplicate) != "square_preview_frame.png" {
		t.Fatalf("duplicate = %q, err = %v", duplicate, err)
	}
	if err := os.WriteFile(temporary, []byte("different"), 0600); err != nil {
		t.Fatal(err)
	}
	if duplicate, err := duplicateMotionFile(temporary, "_preview_frame.png"); err != nil || duplicate != "" {
		t.Fatalf("distinct file matched %q, err = %v", duplicate, err)
	}
}

func TestMotionDuplicatesKeepShortestName(t *testing.T) {
	dir := t.TempDir()
	data := []byte("identical motion")
	longName := filepath.Join(dir, "aaaa_long_preview_frame.png")
	shortName := filepath.Join(dir, "z_preview_frame.png")
	if err := os.WriteFile(longName, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shortName, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := deduplicateMotionFiles(dir, "_preview_frame.png"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(shortName); err != nil {
		t.Fatalf("short filename missing: %v", err)
	}
	if _, err := os.Stat(longName); !os.IsNotExist(err) {
		t.Fatalf("long filename remains: %v", err)
	}

	// A short-named download must replace an identical longer-named file.
	if err := os.Remove(shortName); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(longName, data, 0600); err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(dir, "download.tmp")
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		t.Fatal(err)
	}
	saved, err := saveUniqueMotionFile(tmp, shortName, "_preview_frame.png")
	if err != nil || !saved {
		t.Fatalf("save shorter name: saved=%v err=%v", saved, err)
	}
	if _, err := os.Stat(shortName); err != nil {
		t.Fatalf("short filename missing: %v", err)
	}
	if _, err := os.Stat(longName); !os.IsNotExist(err) {
		t.Fatalf("long filename remains: %v", err)
	}

	// The longer name is skipped when the short copy already exists.
	saved, err = saveUniqueMotionFile(tmp, longName, "_preview_frame.png")
	if err != nil || saved {
		t.Fatalf("save longer name: saved=%v err=%v", saved, err)
	}
	if _, err := os.Stat(longName); !os.IsNotExist(err) {
		t.Fatalf("long filename was created: %v", err)
	}
}

func TestArtistMotionKeepsIdenticalVariants(t *testing.T) {
	artistDir := t.TempDir()
	dir := filepath.Join(artistDir, "artist-extra")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	for _, variant := range []string{"artist_wide", "artist_fullscreen"} {
		for _, suffix := range []string{"_animated_artwork.mp4", "_preview_frame.png"} {
			if err := os.WriteFile(filepath.Join(dir, variant+suffix), []byte("identical"), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	requests := 0
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		body := `{"data":[{"id":"123","attributes":{"name":"Artist"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	r := NewRunner(config.Default())
	r.Config.Metadata.Artwork.SaveArtistAnimated = true
	for i := 0; i < 2; i++ {
		if err := r.saveArtistDetails(artistDir, "us", "123", "unused-token", ""); err != nil {
			t.Fatal(err)
		}
	}
	if requests != 1 {
		t.Fatalf("artist metadata requests = %d, want 1", requests)
	}
	for _, variant := range []string{"artist_wide", "artist_fullscreen"} {
		for _, suffix := range []string{"_animated_artwork.mp4", "_preview_frame.png"} {
			if _, err := os.Stat(filepath.Join(dir, variant+suffix)); err != nil {
				t.Errorf("%s%s was not preserved: %v", variant, suffix, err)
			}
		}
	}
}

func TestMixedTopSearch(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "amp-api-edge.music.apple.com" || req.URL.Path != "/v1/catalog/jp/search" || req.URL.Query().Get("format[resources]") != "map" || req.URL.Query().Get("platform") != "web" || req.URL.Query().Get("term") != "sample music" {
			t.Errorf("unexpected top search request: %s", req.URL.String())
		}
		if !strings.Contains(req.URL.Query().Get("fields[artists]"), "genreNames") {
			t.Error("artist search must request genres")
		}
		for _, field := range []string{"artistName", "releaseDate", "trackCount", "contentRating"} {
			if !strings.Contains(req.URL.Query().Get("fields[albums]"), field) {
				t.Errorf("album search is missing %s", field)
			}
		}
		body := `{"results":{"top":{"data":[{"id":"1","type":"artists"},{"id":"2","type":"songs"},{"id":"ignored","type":"playlists"},{"id":"45","type":"music-videos"},{"id":"3","type":"albums"}]},"song":{"next":"/next","data":[{"id":"2","type":"songs"}]},"music_video":{"next":"/next","data":[{"id":"45","type":"music-videos"}]}},"resources":{"music-videos":{"45":{"id":"45","type":"music-videos","attributes":{"name":"Video","artistName":"Artist","contentRating":"clean","url":"https://music.apple.com/jp/music-video/video/45"}}},"artists":{"1":{"id":"1","type":"artists","attributes":{"name":"Artist","url":"https://music.apple.com/jp/artist/test/1"}}},"songs":{"2":{"id":"2","type":"songs","attributes":{"name":"Song","artistName":"Artist","albumName":"Album","contentRating":"explicit","url":"https://music.apple.com/jp/album/album/3"}}},"albums":{"3":{"id":"3","type":"albums","attributes":{"name":"Album","artistName":"Artist","contentRating":"clean","url":"https://music.apple.com/jp/album/album/3"}}}}}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	results, _, err := ampapi.SearchWeb("jp", "sample music", "", "ja", "test-token", 21, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Fatalf("got %d results, want 4", len(results))
	}
	for i, want := range []struct{ kind, label, path string }{
		{"Artist", "[Artist] Artist", "/artist/"},
		{"Song", "[Song] Song [E]", "/song/2"},
		{"Video", "[Video] Video [C]", "/music-video/45"},
		{"Album", "[Album] Album [C]", "/album/"},
	} {
		item, label, ok := topSearchItem(results[i], "jp")
		if !ok || item.Type != want.kind || !strings.Contains(label, want.label) || !strings.Contains(item.URL, want.path) {
			t.Errorf("result %d: item=%+v label=%q ok=%v", i, item, label, ok)
		}
	}
	artist := results[0]
	artist.Attributes.GenreNames = []string{"Pop", "Rock"}
	if _, label, ok := topSearchItem(artist, "jp"); !ok || label != "[Artist] Artist (Pop, Rock)" {
		t.Errorf("artist genre label = %q (ok=%v)", label, ok)
	}
	songs, hasNext, err := ampapi.SearchWeb("jp", "sample music", "song", "ja", "test-token", 15, 15)
	if err != nil || !hasNext || len(songs) != 1 || songs[0].ID != "2" {
		t.Fatalf("scoped search results: %+v next=%v err=%v", songs, hasNext, err)
	}
	videos, hasNext, err := ampapi.SearchWeb("jp", "sample music", "video", "ja", "test-token", 15, 15)
	if err != nil || !hasNext || len(videos) != 1 || videos[0].Type != "music-videos" {
		t.Fatalf("video search results: %+v next=%v err=%v", videos, hasNext, err)
	}
	if scope, query := parseSearchInput("video", []string{"sample"}); scope != "video" || strings.Join(query, " ") != "sample" {
		t.Fatalf("video search: %q %v", scope, query)
	}
	if scope, query := parseSearchInput("sample", []string{"music"}); scope != "" || strings.Join(query, " ") != "sample music" {
		t.Fatalf("unscoped search: %q %v", scope, query)
	}
	if scope, query := parseSearchInput("song", []string{"sample"}); scope != "song" || strings.Join(query, " ") != "sample" {
		t.Fatalf("scoped search: %q %v", scope, query)
	}
}

func TestLyricsOnlyAlbumAndPlaylist(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	var requests []string
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.Path)
		var body string
		switch req.URL.Path {
		case "/v1/catalog/us/albums/123", "/v1/catalog/us/playlists/pl.test":
			body = `{"data":[{"attributes":{"name":"Collection","artistName":"Artist","artwork":{"url":"https://unexpected.test/cover.jpg"},"editorialVideo":{"motionDetailSquare":{"video":"https://unexpected.test/video.m3u8"}}},"relationships":{"tracks":{"data":[{"id":"111","type":"songs","attributes":{"name":"Track","artistName":"Artist","trackNumber":1,"discNumber":1}},{"id":"222","type":"music-videos","attributes":{"name":"Video"}}]}}}]}`
		case "/lyrics":
			if req.URL.Query().Get("adamId") != "111" {
				t.Errorf("unexpected lyrics request: %s", req.URL.RawQuery)
			}
			body = `{"code":0,"data":{"lyrics":"<tt>lyrics</tt>"}}`
		default:
			t.Errorf("unexpected media request: %s", req.URL.Path)
			return &http.Response{StatusCode: http.StatusNotFound, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	root := t.TempDir()
	cfg := config.Default()
	cfg.Paths.Alac, cfg.Paths.ArtistFolder = root, ""
	cfg.Paths.AlbumFolder, cfg.Paths.PlaylistFolder = "Album", "Playlist"
	cfg.Paths.SongFile = "{SongNumber}. {SongName}"
	cfg.General.LiteServer = "http://wrapper.test"
	cfg.Metadata.Lyrics.Format = "ttml"
	cfg.Metadata.Lyrics.SaveFile = false
	cfg.Metadata.Extras.SaveReleaseExtras = true
	cfg.Metadata.Artwork.SaveReleaseAnimated = true
	cfg.Metadata.Artwork.SaveArtist = true
	r := NewRunner(cfg)
	r.Flags.LyricOnly = true
	albumDir := filepath.Join(root, "Album")
	if err := os.MkdirAll(albumDir, 0755); err != nil {
		t.Fatal(err)
	}
	audioPath := filepath.Join(albumDir, "01. Track.m4a")
	if err := os.WriteFile(audioPath, []byte("existing audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.ripAlbum("123", "test-token", "us", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := r.ripPlaylist("pl.test", "test-token", "us", ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Album", "Playlist"} {
		data, err := os.ReadFile(filepath.Join(root, name, "01. Track.ttml"))
		if err != nil || string(data) != "<tt>lyrics</tt>" {
			t.Fatalf("%s lyrics: %q, %v", name, data, err)
		}
		if _, err := os.Stat(filepath.Join(root, name, "release-extra")); !os.IsNotExist(err) {
			t.Errorf("%s: release extras unexpectedly created", name)
		}
	}
	if data, err := os.ReadFile(audioPath); err != nil || string(data) != "existing audio" {
		t.Fatalf("existing audio changed: %q, %v", data, err)
	}
	if len(requests) != 4 {
		t.Fatalf("expected only two metadata and two lyrics requests, got %v", requests)
	}
	if r.State.Counter.Success != 2 || r.State.Counter.Total != 2 {
		t.Fatalf("unexpected counters: %+v", r.State.Counter)
	}
}

func TestReleaseExtraInformation(t *testing.T) {
	var playlist ampapi.PlaylistRespData
	data := `{"attributes":{"name":"Example playlist","curatorName":"Apple Music","trackCount":2,"description":{"short":"Short note","standard":"Standard note"},"editorialVideo":{"motionDetailSquare":{"previewFrame":{"url":"https://example.test/frame/{w}x{h}.jpg","width":1200,"height":1200}}}},"relationships":{"tracks":{"data":[{"attributes":{"name":"First","durationInMillis":60000}},{"attributes":{"name":"Second","durationInMillis":90000}}]}}}`
	if err := json.Unmarshal([]byte(data), &playlist); err != nil {
		t.Fatal(err)
	}
	if playlist.Attributes.EditorialVideo.MotionDetailSquare.PreviewFrame.Width != 1200 {
		t.Fatal("playlist preview frame was not decoded")
	}
	dir := t.TempDir()
	if err := saveFullPlaylistInfo(dir, &playlist); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "release-extra", "release-info.txt")
	contents, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Playlist: Example playlist", "Short note", "Standard note", "Playlist length: 2:30.000", "Disc 1", "  1 First", "  2 Second"} {
		if !bytes.Contains(contents, []byte(want)) {
			t.Errorf("playlist information missing %q: %s", want, contents)
		}
	}
	var album ampapi.AlbumRespData
	album.Attributes.Name = "Example album"
	albumDir := t.TempDir()
	if err := saveFullAlbumInfo(albumDir, &album); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(albumDir, "release-extra", "release-info.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestPlaylistTagsReplaceOriginalArtwork(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is needed to create an MP4 fixture")
	}
	dir := t.TempDir()
	audioPath := filepath.Join(dir, "song.m4a")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "anullsrc=r=44100:cl=stereo", "-t", "0.1", "-c:a", "aac", audioPath).CombinedOutput(); err != nil {
		t.Fatalf("create MP4: %v: %s", err, out)
	}
	makeCover := func(c color.Color) []byte {
		img := image.NewRGBA(image.Rect(0, 0, 1, 1))
		img.Set(0, 0, c)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	oldCover := makeCover(color.RGBA{R: 255, A: 255})
	playlistCover := makeCover(color.RGBA{B: 255, A: 255})
	mp4, err := mp4tag.Open(audioPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := mp4.Write(&mp4tag.MP4Tags{TrackNumber: 4, DiscNumber: 2, Pictures: []*mp4tag.MP4Picture{{Format: mp4tag.ImageTypeAuto, Data: oldCover}}}, nil); err != nil {
		t.Fatal(err)
	}
	mp4.Close()
	coverPath := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(coverPath, playlistCover, 0600); err != nil {
		t.Fatal(err)
	}
	track := &model.Track{PreType: "playlists", TaskNum: 15, TaskTotal: 20, SavePath: audioPath, CoverPath: coverPath}
	track.Resp.Attributes.TrackNumber = 4
	track.Resp.Attributes.DiscNumber = 2
	track.PlaylistData.Attributes.Name = "Playlist"
	r := &Runner{}
	r.Config.Metadata.Artwork.Embed = true
	if err := r.writeMP4Tags(track, "", nil); err != nil {
		t.Fatal(err)
	}
	mp4, err = mp4tag.Open(audioPath)
	if err != nil {
		t.Fatal(err)
	}
	defer mp4.Close()
	tags, err := mp4.Read()
	if err != nil {
		t.Fatal(err)
	}
	if tags.TrackNumber != 15 || tags.TrackTotal != 20 || tags.DiscNumber != 1 || tags.DiscTotal != 1 || tags.Album != "Playlist" {
		t.Fatalf("incorrect playlist metadata: track %d/%d disc %d/%d album %q", tags.TrackNumber, tags.TrackTotal, tags.DiscNumber, tags.DiscTotal, tags.Album)
	}
	if len(tags.Pictures) != 1 || !bytes.Equal(tags.Pictures[0].Data, playlistCover) {
		t.Fatalf("expected only playlist artwork, got %d pictures", len(tags.Pictures))
	}
}

func TestTrackFileNumbersForPlaylists(t *testing.T) {
	tests := []struct {
		name, collection, pattern     string
		useSongInfo                   bool
		wantSong, wantDisc, wantTrack int
	}{
		{"playlist uses playlist position", "playlists", "{DiscNumber}-{SongNumber}-{TrackNumber}", false, 15, 1, 15},
		{"playlist uses album position", "playlists", "{DiscNumber}-{SongNumber}-{TrackNumber}", true, 4, 2, 4},
		{"station uses station position", "stations", "{DiscNumber}-{SongNumber}-{TrackNumber}", false, 15, 1, 15},
		{"album keeps disc position", "albums", "{DiscNumber}-{SongNumber}-{TrackNumber}", false, 4, 2, 4},
		{"album keeps total position without disc", "albums", "{SongNumber}-{TrackNumber}", false, 15, 2, 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := &Runner{}
			r.Config.Paths.SongFile = tt.pattern
			r.Config.Metadata.Tags.UseSongInfoForPlaylist = tt.useSongInfo
			track := &model.Track{PreType: tt.collection, TaskNum: 15}
			track.Resp.Attributes.DiscNumber = 2
			track.Resp.Attributes.TrackNumber = 4
			song, disc, number := r.trackFileNumbers(track)
			if song != tt.wantSong || disc != tt.wantDisc || number != tt.wantTrack {
				t.Fatalf("got song/disc/track %d/%d/%d; want %d/%d/%d", song, disc, number, tt.wantSong, tt.wantDisc, tt.wantTrack)
			}
		})
	}
}

func TestCheckURL(t *testing.T) {
	tests := []struct {
		name       string
		url        string
		kind       string
		storefront string
		id         string
	}{
		{name: "album", url: "https://music.apple.com/us/album/example/1234567890", kind: "album", storefront: "us", id: "1234567890"},
		{name: "album query", url: "https://music.apple.com/jp/album/example/1234567890?i=9876543210", kind: "album", storefront: "jp", id: "1234567890"},
		{name: "song id", url: "https://music.apple.com/gb/song/id9876543210", kind: "song", storefront: "gb", id: "9876543210"},
		{name: "playlist", url: "https://music.apple.com/de/playlist/example/pl.abcdef123456", kind: "playlist", storefront: "de", id: "pl.abcdef123456"},
		{name: "station", url: "https://music.apple.com/us/station/example/ra.abcdef123456", kind: "station", storefront: "us", id: "ra.abcdef123456"},
		{name: "music video", url: "https://music.apple.com/us/music-video/example/1234567890", kind: "mv", storefront: "us", id: "1234567890"},
		{name: "artist", url: "https://music.apple.com/us/artist/example/1234567890", kind: "artist", storefront: "us", id: "1234567890"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			storefront, id := checkUrl(tt.url, tt.kind)
			if storefront != tt.storefront {
				t.Fatalf("storefront = %q, want %q", storefront, tt.storefront)
			}
			if id != tt.id {
				t.Fatalf("id = %q, want %q", id, tt.id)
			}
		})
	}
}

func TestAudioScore(t *testing.T) {
	tests := []struct {
		name      string
		groupID   string
		preferred string
		want      int
	}{
		{name: "atmos default", groupID: "audio-atmos", preferred: "atmos", want: 10000},
		{name: "atmos rejected for aac", groupID: "audio-atmos", preferred: "aac", want: -1},
		{name: "ac3 preferred", groupID: "audio-ac3", preferred: "ac3", want: 10000},
		{name: "stereo bitrate", groupID: "audio-stereo-256", preferred: "aac", want: 8256},
		{name: "he stereo bitrate", groupID: "audio-HE-stereo-64", preferred: "aac", want: 7064},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := audioScore(tt.groupID, tt.preferred); got != tt.want {
				t.Fatalf("r.audioScore(%q, %q) = %d, want %d", tt.groupID, tt.preferred, got, tt.want)
			}
		})
	}
}

func TestReleaseYear(t *testing.T) {
	if got := releaseYear("2024-01-02"); got != "2024" {
		t.Fatalf("releaseYear = %q, want %q", got, "2024")
	}
	if got := releaseYear(""); got != "" {
		t.Fatalf("releaseYear = %q, want empty", got)
	}
}

func TestFirstGenre(t *testing.T) {
	if got := firstGenre([]string{"Pop", "Rock"}); got != "Pop" {
		t.Fatalf("firstGenre = %q, want %q", got, "Pop")
	}
	if got := firstGenre(nil); got != "" {
		t.Fatalf("firstGenre = %q, want empty", got)
	}
}

func TestFlagValueFromArgs(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{args: []string{"--lite-server=http://localhost:10020"}, want: "http://localhost:10020"},
		{args: []string{"--lite-server", "http://localhost:10020"}, want: "http://localhost:10020"},
		{args: []string{"--lite-server"}, want: ""},
		{args: []string{"url"}, want: ""},
	}
	for _, tt := range tests {
		if got := flagValueFromArgs(tt.args, "lite-server"); got != tt.want {
			t.Fatalf("r.flagValueFromArgs(%v) = %q, want %q", tt.args, got, tt.want)
		}
	}
}

func TestWriteCoverRefreshesExisting(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "cover.jpg")
	if err := os.WriteFile(existing, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	originalClient := download.Client
	t.Cleanup(func() { download.Client = originalClient })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("new")) }))
	defer server.Close()
	download.Client = server.Client()
	r := NewRunner(config.Default())
	r.Flags.Refresh = true
	r.refreshSelection = map[string]bool{"Covers": true}
	r.Config.Metadata.Artwork.Format = "jpg"
	path, err := r.writeCover(dir, "cover", server.URL+"/image/{w}x{h}.jpg")
	if err != nil || path != existing {
		t.Fatalf("writeCover() = %q, %v", path, err)
	}
	data, err := os.ReadFile(existing)
	if err != nil || string(data) != "new" {
		t.Fatalf("cover = %q, %v", data, err)
	}
}

func TestLyricsRefreshUpdatesSharedAndExistingFiles(t *testing.T) {
	requireSymlinks(t)
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Paths.Symlinking = true
	cfg.Paths.Master = filepath.Join(dir, "master")
	r := NewRunner(cfg)
	local := filepath.Join(dir, "lossless")
	if err := os.MkdirAll(local, 0755); err != nil {
		t.Fatal(err)
	}
	if err := r.registerSharedAssetDir(local, filepath.Join(cfg.Paths.Master, "release")); err != nil {
		t.Fatal(err)
	}
	track := &model.Track{ID: "123", Storefront: "us"}
	track.Resp.Attributes.Name = "Song"
	if err := r.writeLyrics(local, "song.ttml", "old", track); err != nil {
		t.Fatal(err)
	}
	r.Flags.Refresh = true
	r.refreshSelection = map[string]bool{"Lyrics": true}
	if err := r.writeLyrics(local, "song.ttml", "new", track); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(local, "song.ttml")); err != nil || string(data) != "new" {
		t.Fatalf("lyrics = %q, %v", data, err)
	}
	if info, err := os.Lstat(filepath.Join(local, "song.ttml")); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("lyrics link lost: %v", err)
	}
}

func TestAssetRefreshPreservesSymlinks(t *testing.T) {
	requireSymlinks(t)
	dir := t.TempDir()
	master := filepath.Join(dir, "master", "cover.jpg")
	if err := os.MkdirAll(filepath.Dir(master), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(master, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "lossless", "cover.jpg")
	if err := linkSharedFile(master, link); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(dir, "download")
	if err := os.WriteFile(source, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	changed, err := updateAssetFromTemp(source, link)
	if err != nil || !changed {
		t.Fatalf("refresh: %v, changed %v", err, changed)
	}
	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link not preserved: %v", err)
	}
	if data, err := os.ReadFile(master); err != nil || string(data) != "new" {
		t.Fatalf("master = %q, %v", data, err)
	}
	changed, err = updateAssetFromTemp(source, link)
	if err != nil || changed {
		t.Fatalf("unchanged refresh: %v, changed %v", err, changed)
	}
	if _, err := updateAssetFromTemp(filepath.Join(dir, "missing"), link); err == nil {
		t.Fatal("missing download succeeded")
	}
	if data, err := os.ReadFile(link); err != nil || string(data) != "new" {
		t.Fatalf("failed refresh damaged asset: %q, %v", data, err)
	}
}

func TestGetProgName(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"amdl_windows_amd64.exe", "amdl_windows_amd64.exe"},
		{`C:\tools\amdl_windows_amd64.exe`, "amdl_windows_amd64.exe"},
		{`.\amdl.exe`, "amdl.exe"},
		{"/usr/local/bin/amdl", "amdl"},
		{"./amdl_linux_arm64", "amdl_linux_arm64"},
		{`C:\Users\qwer\AppData\Local\Temp\go-build3482394\b001\exe\main.exe`, "go run main.go"},
		{"/tmp/go-build123/b001/exe/main", "go run main.go"},
		{"", "amdl"},
		{".", "amdl"},
		{"/", "amdl"},
		{`\`, "amdl"},
		{`C:\`, "amdl"},
		{"C:amdl.exe", "amdl.exe"},
		{`\\server\share\amdl.exe`, "amdl.exe"},
		{"main.exe", "main.exe"},
		{"main", "main"},
	}

	for _, tt := range tests {
		got := getProgName(tt.input)
		if got != tt.want {
			t.Errorf("getProgName(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestLabelSearchAndReleasePages(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.Path {
		case "/v1/catalog/us/search":
			if req.URL.Query().Get("types") != "record-labels" {
				t.Errorf("unexpected types %q", req.URL.Query().Get("types"))
			}
			body = `{"results":{"record_label":{"data":[{"id":"123","type":"record-labels"}]}},"resources":{"record-labels":{"123":{"id":"123","type":"record-labels","attributes":{"name":"Label","url":"https://music.apple.com/us/label/label/123"}}}}}`
		case "/v1/catalog/us/record-labels/123/view/latest-releases":
			if req.URL.Query().Get("offset") != "20" || req.URL.Query().Get("limit") != "20" {
				t.Errorf("unexpected pagination: %s", req.URL.RawQuery)
			}
			body = `{"next":"/next","data":[{"id":"9","type":"albums"}],"resources":{"albums":{"9":{"id":"9","type":"albums","attributes":{"name":"Album","artistName":"Artist","url":"https://music.apple.com/us/album/album/9"}}}}}`
		default:
			t.Errorf("unexpected request: %s", req.URL.Path)
			body = `{}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	results, _, err := ampapi.SearchWeb("us", "Label", "label", "en-US", "token", 20, 0)
	if err != nil || len(results) != 1 {
		t.Fatalf("search: %v, %v", results, err)
	}
	item, _, ok := topSearchItem(results[0], "us")
	if !ok || item.Type != "Label" || item.ID != "123" {
		t.Fatalf("label: %+v", item)
	}
	releases, next, err := ampapi.LabelReleases("us", "123", "latest-releases", "en-US", "token", "", 20, 20)
	if err != nil || !next || len(releases) != 1 || releases[0].Attributes.Name != "Album" {
		t.Fatalf("releases: %+v, %v, %v", releases, next, err)
	}
}

func TestSaveLabelDetails(t *testing.T) {
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "amp-api.music.apple.com" {
			body := `{"data":[{"id":"123"}],"resources":{"record-labels":{"123":{"attributes":{"name":"Label","description":{"standard":"Label biography"},"artwork":{"url":"https://images.example/{w}x{h}bb.{f}","width":1,"height":1},"editorialArtwork":{"bannerUber":{"url":"https://images.example/{w}x{h}sr.{f}","width":4,"height":1}}}}}}}`
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(img.Bytes())), Request: req}, nil
	})}
	dir := t.TempDir()
	r := NewRunner(config.Default())
	if err := r.saveLabelDetails(dir, "us", "123", "token", ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "about.txt")); err != nil || string(data) != "Label biography\n" {
		t.Fatalf("about: %q %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "image.png")); err != nil || !bytes.Equal(data, img.Bytes()) {
		t.Fatalf("image: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "banner.png")); err != nil || !bytes.Equal(data, img.Bytes()) {
		t.Fatalf("banner: %v", err)
	}
	t.Run("shared label files", func(t *testing.T) {
		requireSymlinks(t)
		root := t.TempDir()
		cfg := config.Default()
		cfg.Paths.Symlinking, cfg.Paths.Master = true, filepath.Join(root, "Master")
		r := NewRunner(cfg)
		label := SearchResultItem{Name: "Label", ID: "123"}
		for _, quality := range []string{"Lossless", "AAC"} {
			local := filepath.Join(root, quality, "Label")
			if err := os.MkdirAll(local, 0755); err != nil {
				t.Fatal(err)
			}
			if err := r.saveLabelExtras(local, "us", label, "token", ""); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"about.txt", "image.png", "banner.png"} {
				path := filepath.Join(local, name)
				if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
					t.Fatalf("%s is not a link: %v", path, err)
				}
				if _, err := os.ReadFile(path); err != nil {
					t.Fatal(err)
				}
			}
		}
	})

}

func TestTallCoverDownload(t *testing.T) {
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 1, 2))); err != nil {
		t.Fatal(err)
	}
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.URL.Path, "1x2") {
			t.Errorf("unexpected image path %s", req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(img.Bytes())), Request: req}, nil
	})}
	dir := t.TempDir()
	r := NewRunner(config.Default())
	if err := r.saveTallCover(dir, "cover-tall.png", "https://images.example/{w}x{h}bb.{f}", 1, 2); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "cover-tall.png"))
	if err != nil || !bytes.Equal(data, img.Bytes()) {
		t.Fatalf("saved image: %v", err)
	}
}

func TestSaveArtworkTraits(t *testing.T) {
	dir := t.TempDir()
	r := NewRunner(config.Default())
	traits := map[string][]string{"editorialVideo.motionTallVideo3x4.previewFrame": {"hasTitle"}, "empty": nil}
	if err := r.saveArtworkTraits(dir, traits); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "release-extra", "artwork-traits.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string][]string
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || len(got["editorialVideo.motionTallVideo3x4.previewFrame"]) != 1 || got["editorialVideo.motionTallVideo3x4.previewFrame"][0] != "hasTitle" {
		t.Fatalf("unexpected traits: %v", got)
	}
}

func TestPrivateLibraryUploadUsesUniversalLibraryID(t *testing.T) {
	oldClient := download.Client
	t.Cleanup(func() { download.Client = oldClient })
	var playbackRequests int
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		status, body := 200, ""
		switch {
		case req.URL.Host == "amp-api.music.apple.com" && req.URL.Path == "/v1/me/library/songs/i.test":
			body = `{"data":[{"id":"i.test","type":"library-songs","attributes":{"name":"Private Song","artistName":"Artist","albumName":"Album","trackNumber":1}}]}`
		case req.URL.Host == "play.music.apple.com" && req.Method == http.MethodPost:
			var payload map[string]string
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil || payload["universalLibraryId"] != "i.test" || payload["salableAdamId"] != "" {
				t.Errorf("unexpected playback request: %v %v", payload, err)
			}
			playbackRequests++
			body = `{"songList":[{"assets":[{"URL":"https://assets.example/audio?signature=secret","metadata":{"fileExtension":"m4a"}}]}]}`
		case req.URL.Host == "assets.example":
			body = "uploaded-audio"
		default:
			t.Errorf("unexpected request: %s %s", req.Method, req.URL.Path)
			status = 404
		}
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: req}, nil
	})}
	cfg := config.Default()
	cfg.Paths.Aac = t.TempDir()
	cfg.General.MediaUserToken = "test-user-token"
	r := NewRunner(cfg)
	handled, err := r.handlePrivateLibrary("https://music.apple.com/us/private-library/songs/i.test", "test-developer-token")
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	got, err := os.ReadFile(filepath.Join(cfg.Paths.Aac, "Artist", "Album", "01. Private Song.m4a"))
	if err != nil || string(got) != "uploaded-audio" {
		t.Fatalf("uploaded audio = %q, err=%v", got, err)
	}
	if playbackRequests != 1 {
		t.Fatalf("playback requests = %d", playbackRequests)
	}
}

func TestPrivateLibraryTracksFollowPages(t *testing.T) {
	oldClient := download.Client
	t.Cleanup(func() { download.Client = oldClient })
	var calls int
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		body := `{"data":[{"id":"i.one","type":"library-songs"}],"next":"/v1/me/library/playlists/p.test/tracks?offset=1"}`
		if req.URL.Query().Get("offset") == "1" {
			body = `{"data":[{"id":"i.two","type":"library-songs"}]}`
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	items, err := ampapi.GetLibraryTracks("playlists", "p.test", "dev", "user")
	if err != nil || len(items) != 2 || items[0].ID != "i.one" || items[1].ID != "i.two" || calls != 2 {
		t.Fatalf("items=%v calls=%d err=%v", items, calls, err)
	}
}

func TestClassicalArtistBiographyUsesMaster(t *testing.T) {
	requireSymlinks(t)
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"header":{"title":"Composer"},"sections":[{"type":"bio","components":[{"text":"Biography text"}]}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	root := t.TempDir()
	cfg := config.Default()
	cfg.Paths.ClassicalMaster = filepath.Join(root, "Classical")
	cfg.Paths.Master = filepath.Join(root, "Master")
	cfg.Paths.Symlinking = true
	r := NewRunner(cfg)
	if err := r.saveClassicalArtistBiography("us", "123", "Composer"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfg.Paths.ClassicalMaster, "Artists", "Composer [123]", "artist-extra", "biography.txt")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf("biography is not a regular file in the Classical master: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "Biography text") {
		t.Fatalf("biography = %q, %v", data, err)
	}
}

func TestAlbumInformationAudioLabels(t *testing.T) {
	cases := []struct {
		name   string
		traits []string
		master bool
		want   string
	}{
		{"hires", []string{"hi-res-lossless", "lossless", "atmos", "lossy-stereo"}, true, "Audio: Hi-Res Lossless · Apple Digital Master · Dolby Atmos"},
		{"lossless", []string{"lossless", "lossy-stereo"}, false, "Audio: Lossless"},
		{"dolby audio", []string{"lossy-stereo", "dolby-audio"}, false, "Audio: Dolby Audio"},
		{"aac only", []string{"lossy-stereo"}, false, "Audio: AAC only"},
		{"unknown", nil, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var a ampapi.AlbumRespData
			a.Attributes.Name = "Album"
			a.Attributes.AudioTraits = tc.traits
			a.Attributes.IsAppleDigitalMaster = tc.master
			a.Attributes.EditorialNotes.Standard = "Editorial note"
			got, err := renderAlbumInfo(&a)
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" {
				if strings.Contains(got, "Audio:") {
					t.Fatalf("unexpected format: %s", got)
				}
			} else if !strings.Contains(got, tc.want+"\n\nStandard description:") {
				t.Fatalf("audio label missing or in wrong position: %s", got)
			}
		})
	}
}

func TestAlbumInformationMetadataOverrides(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	var requests int
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Path != "/v1/catalog/jp/albums/123" || req.URL.Query().Get("l") != "ja-JP" {
			t.Errorf("unexpected metadata request: %s", req.URL.String())
		}
		body := `{"data":[{"attributes":{"name":"Japanese album","editorialNotes":{"standard":"Japanese notes"}}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	cfg := config.Default()
	r := NewRunner(cfg)
	current := &ampapi.AlbumRespData{}
	current.Attributes.Name = "US album"
	got, err := r.albumInformation("123", "us", "token", current)
	if err != nil || got != current || requests != 0 {
		t.Fatalf("default metadata = %v, %v; requests=%d", got, err, requests)
	}
	r.Config.General.MetadataStorefront = "jp"
	r.Config.General.MetadataLanguage = "ja-JP"
	got, err = r.albumInformation("123", "us", "token", current)
	if err != nil || got.Attributes.Name != "Japanese album" || requests != 1 {
		t.Fatalf("overridden metadata = %v, %v; requests=%d", got, err, requests)
	}
	if current.Attributes.Name != "US album" {
		t.Fatal("playback metadata changed")
	}
}

func TestMergeAlbumInformationAddsAudioBeforeExistingDescription(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release-info.txt")
	old := "Album: Album\n\nStandard description:\nKeep these notes\n\nTracks:\n\nDisc 1\n  1 Old\n"
	if err := os.WriteFile(path, []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	updated := "Album: Album\nAudio: Lossless\n\nStandard description:\nNew notes\n\nTracks:\n\nDisc 1\n  1 New\n"
	got, err := mergeAlbumInfo(path, updated)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Audio: Lossless\n\nStandard description:\nKeep these notes") || !strings.Contains(got, "  1 New") {
		t.Fatalf("unexpected merged album information: %s", got)
	}
}

func TestAlbumInformationFallsBackOnlyForUnavailableRelease(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	var requests []string
	status := http.StatusNotFound
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.Path+"?l="+req.URL.Query().Get("l"))
		if strings.Contains(req.URL.Path, "/jp/") {
			return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
		}
		body := `{"data":[{"attributes":{"name":"Standard album"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	cfg := config.Default()
	cfg.General.Language = "en-US"
	cfg.General.MetadataStorefront, cfg.General.MetadataLanguage = "jp", "ja-JP"
	r := NewRunner(cfg)
	current := &ampapi.AlbumRespData{}
	current.Attributes.Name = "Existing standard album"
	got, err := r.albumInformation("123", "us", "token", current)
	if err != nil || got != current || len(requests) != 1 {
		t.Fatalf("fallback = %v, %v; requests %v", got, err, requests)
	}
	requests = nil
	got, err = r.albumInformation("123", "gb", "token", current)
	if err != nil || got.Attributes.Name != "Standard album" || len(requests) != 2 || requests[1] != "/v1/catalog/us/albums/123?l=en-US" {
		t.Fatalf("standard fallback = %v, %v; requests %v", got, err, requests)
	}
	requests = nil
	status = http.StatusInternalServerError
	if _, err := r.albumInformation("123", "us", "token", current); err == nil || len(requests) != 1 {
		t.Fatalf("server failure should not fall back: %v; requests %v", err, requests)
	}
}

func TestAlbumInformationBlankOverridesUseStandardStorefront(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Path != "/v1/catalog/us/albums/123" || req.URL.Query().Get("l") != "en-US" {
			t.Errorf("unexpected standard request: %s", req.URL.String())
		}
		body := `{"data":[{"attributes":{"name":"Standard"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	cfg := config.Default()
	cfg.General.Language = "en-US"
	got, err := NewRunner(cfg).albumInformation("123", "jp", "token", &ampapi.AlbumRespData{})
	if err != nil || got.Attributes.Name != "Standard" {
		t.Fatalf("standard metadata = %v, %v", got, err)
	}
}

func TestGetURLsResolvesAlbumsWithoutDownloading(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	requests := 0
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Path != "/v1/catalog/jp/albums/12345" {
			t.Fatalf("unexpected request: %s", req.URL.Path)
		}
		body := `{"data":[{"relationships":{"tracks":{"data":[{"id":"111","type":"songs"},{"id":"222","type":"music-videos"},{"id":"111","type":"songs"}]}}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	r := NewRunner(config.Default())
	got, err := r.getPublicURLs("https://music.apple.com/jp/album/test/12345", "token", true)
	want := []string{"https://music.apple.com/jp/album/test/12345", "https://music.apple.com/jp/song/111", "https://music.apple.com/jp/music-video/222", "https://music.apple.com/jp/song/111"}
	if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("album links = %v, %v", got, err)
	}
	got, err = r.getPublicURLs("https://music.apple.com/jp/album/test/12345?i=111", "token", true)
	if err != nil || len(got) != 1 || got[0] != want[1] {
		t.Fatalf("song link = %v, %v", got, err)
	}
	playlist := "https://music.apple.com/jp/playlist/test/pl.abc"
	got, err = r.getPublicURLs(playlist, "token", false)
	if err != nil || len(got) != 1 || got[0] != playlist || requests != 1 {
		t.Fatalf("playlist link = %v, %v; requests %d", got, err, requests)
	}
	got, err = r.getPublicURLs("https://music.apple.com/jp/album/test/12345", "token", false)
	if err != nil || len(got) != 1 || requests != 1 {
		t.Fatalf("default album link = %v, %v; requests %d", got, err, requests)
	}
}

func TestGetURLsFullPlaylistAndArtistViews(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body string
		status := http.StatusOK
		switch req.URL.Path {
		case "/v1/catalog/us/playlists/pl.test":
			body = `{"data":[{"relationships":{"tracks":{"data":[{"type":"songs","id":"11"},{"type":"music-videos","id":"22"},{"type":"songs","id":"11"}]}}}]}`
		case "/v1/catalog/us/artists/12345/view/full-albums":
			if req.URL.Query().Get("offset") == "25" {
				body = `{"data":[{"type":"albums","id":"102"}]}`
			} else {
				body = `{"data":[{"type":"albums","id":"101"}],"next":"/v1/catalog/us/artists/12345/view/full-albums?offset=25"}`
			}
		case "/v1/catalog/us/artists/12345/view/singles":
			body = `{"data":[{"type":"albums","id":"201"}]}`
		default:
			status, body = http.StatusNotFound, `{}`
		}
		return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	r := NewRunner(config.Default())
	playlist := "https://music.apple.com/us/playlist/test/pl.test"
	got, err := r.getPublicURLs(playlist, "token", true)
	want := []string{playlist, "https://music.apple.com/us/song/11", "https://music.apple.com/us/music-video/22", "https://music.apple.com/us/song/11"}
	if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("playlist URLs = %v, %v", got, err)
	}
	artist := "https://music.apple.com/us/artist/test/12345"
	got, err = r.getPublicURLs(artist, "token", true)
	want = []string{artist, "", "Albums:", "https://music.apple.com/us/album/101", "https://music.apple.com/us/album/102", "", "Singles & EPs:", "https://music.apple.com/us/album/201"}
	if err != nil || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("artist URLs = %v, %v", got, err)
	}
}

func TestGetURLFullStacksWithSearch(t *testing.T) {
	cases := []struct {
		args, want []string
		full       bool
	}{
		{[]string{"--get-url", "full", "--search", "album", "sample"}, []string{"--get-url", "--search", "album", "sample"}, true},
		{[]string{"--search", "album", "sample", "--get-url", "full"}, []string{"--search", "album", "sample", "--get-url"}, true},
		{[]string{"--get-url", "--search", "song", "full"}, []string{"--get-url", "--search", "song", "full"}, false},
		{[]string{"--", "--get-url", "full"}, []string{"--", "--get-url", "full"}, false},
	}
	for _, tc := range cases {
		got, full := extractGetURLFull(tc.args)
		if full != tc.full || strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("extractGetURLFull(%v) = %v, %v; want %v, %v", tc.args, got, full, tc.want, tc.full)
		}
	}
	r := NewRunner(config.Default())
	r.Flags.GetURL = true
	quality, err := r.promptForQuality(SearchResultItem{Type: "Album", Name: "Sample"}, "token")
	if err != nil || quality != "default" {
		t.Fatalf("get-url search prompted for quality: %q %v", quality, err)
	}
}

func TestPlaylistSearchSupportsGetURL(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Query().Get("types") != "playlists" {
			t.Errorf("types = %q", req.URL.Query().Get("types"))
		}
		body := `{"results":{"playlist":{"data":[{"id":"pl.test","type":"playlists"}]}},"resources":{"playlists":{"pl.test":{"id":"pl.test","type":"playlists","attributes":{"name":"Playlist","curatorName":"Curator","url":"https://music.apple.com/us/playlist/test/pl.test"}}}}}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	results, _, err := ampapi.SearchWeb("us", "test", "playlist", "en-US", "token", 15, 0)
	if err != nil || len(results) != 1 {
		t.Fatalf("playlist search = %v, %v", results, err)
	}
	item, label, ok := topSearchItem(results[0], "us")
	if !ok || item.Type != "Playlist" || !strings.Contains(label, "Curator") {
		t.Fatalf("playlist result = %+v, %q, %v", item, label, ok)
	}
	if scope, query := parseSearchInput("playlist", []string{"test"}); scope != "playlist" || len(query) != 1 {
		t.Fatalf("playlist scope = %q, %v", scope, query)
	}
}

func TestArtistMetadataOverridesAndBiographyFallback(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	status := http.StatusOK
	var requests []string
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, req.URL.Path+"?l="+req.URL.Query().Get("l"))
		if strings.Contains(req.URL.Path, "/jp/") && status != http.StatusOK {
			return &http.Response{StatusCode: status, Status: http.StatusText(status), Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{}")), Request: req}, nil
		}
		body := `{"data":[{"id":"123","attributes":{"name":"日本語名","origin":"日本","artistBio":""}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	cfg := config.Default()
	cfg.General.Storefront, cfg.General.Language = "us", "en-US"
	cfg.General.MetadataStorefront, cfg.General.MetadataLanguage = "jp", "ja-JP"
	r := NewRunner(cfg)
	source := ampapi.ArtistMetadata{Name: "English Name", ArtistBio: "English biography"}
	got, err := r.artistInformation("123", "us", "token", "", source)
	if err != nil || got.Name != "日本語名" || got.Origin != "日本" || got.ArtistBio != "English biography" || len(requests) != 1 {
		t.Fatalf("localized artist fallback = %+v, %v; requests=%v", got, err, requests)
	}
	status = http.StatusNotFound
	got, err = r.artistInformation("123", "us", "token", "", source)
	if err != nil || got.Name != source.Name || got.ArtistBio != source.ArtistBio {
		t.Fatalf("missing artist fallback = %+v, %v", got, err)
	}
	status = http.StatusInternalServerError
	if _, err := r.artistInformation("123", "us", "token", "", source); err == nil {
		t.Fatal("server errors must not silently fall back")
	}
}

func TestAlbumMetadataDescriptionFallbackPreservesLocalizedFields(t *testing.T) {
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"data":[{"attributes":{"name":"日本語のアルバム"}}]}`
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	cfg := config.Default()
	cfg.General.Language = "en-US"
	cfg.General.MetadataStorefront, cfg.General.MetadataLanguage = "jp", "ja-JP"
	r := NewRunner(cfg)
	originalAlbum := &ampapi.AlbumRespData{}
	originalAlbum.Attributes.Name = "English album"
	originalAlbum.Attributes.EditorialNotes.Standard = "English description"
	got, err := r.albumInformation("123", "us", "token", originalAlbum)
	if err != nil || got.Attributes.Name != "日本語のアルバム" || got.Attributes.EditorialNotes.Standard != "English description" {
		t.Fatalf("album fallback = %+v, %v", got, err)
	}
	if originalAlbum.Attributes.Name != "English album" {
		t.Fatal("source album metadata was modified")
	}
}

func TestRefreshSkipsQualitySelectionWithoutAudio(t *testing.T) {
	r := NewRunner(config.ConfigSet{})
	r.Flags.Refresh = true
	r.refreshSelection = map[string]bool{"Lyrics": true}
	for _, kind := range []string{"Song", "Album", "Artist"} {
		quality, err := r.promptForQuality(SearchResultItem{Type: kind}, "")
		if err != nil || quality != "default" {
			t.Fatalf("%s: got quality %q, error %v", kind, quality, err)
		}
	}
}

func TestArtistInformationOnlyRefresh(t *testing.T) {
	r := NewRunner(config.ConfigSet{})
	r.Flags.Refresh = true
	r.refreshSelection = map[string]bool{"Artist information": true}
	if !r.artistInformationOnlyRefresh() {
		t.Fatal("artist-only refresh should avoid the album picker")
	}
	r.refreshSelection["Lyrics"] = true
	if r.artistInformationOnlyRefresh() {
		t.Fatal("lyrics refresh needs album selection")
	}
}
