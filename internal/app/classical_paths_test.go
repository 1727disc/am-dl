package app

import (
	"io"
	"net/http"
	"strings"

	"amdl/internal/download"
	"amdl/internal/model"
	"os"
	"path/filepath"
	"testing"

	"amdl/internal/config"
)

func TestClassicalCodecPathsMirrorNormalHierarchy(t *testing.T) {
	cfg := config.Default()
	cfg.Paths.ClassicalMaster = "Classical"
	cfg.Paths.Alac = filepath.Join("Music", "Lossless")
	cfg.Paths.Surround = filepath.Join("Music", "Surround")
	cfg.Paths.Aac = filepath.Join("Music", "AAC")
	for _, tc := range []struct {
		name              string
		atmos, dolby, aac bool
		profile           string
		want              []string
	}{
		{"alac", false, false, false, "", []string{"Music", "Lossless", "Classical"}},
		{"aac", false, false, true, "aac-lc", []string{"Music", "AAC", "Classical"}},
		{"atmos", true, false, false, "", []string{"Music", "Surround", "Dolby Atmos", "Classical"}},
		{"dolby", true, true, false, "", []string{"Music", "Surround", "Dolby Audio", "Classical"}},
		{"binaural", false, false, true, "aac-binaural", []string{"Music", "Surround", "Binaural", "Classical"}},
		{"downmix", false, false, true, "aac-downmix", []string{"Music", "Surround", "Downmix", "Classical"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRunner(cfg)
			r.Flags.Atmos, r.Flags.DolbyAudio, r.Flags.AAC = tc.atmos, tc.dolby, tc.aac
			r.Config.Media.AacType = tc.profile
			if got, want := r.classicalAudioOutputRoot(), filepath.Join(tc.want...); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

func TestClassicalCodecOverridesSupportRelativeAndAbsolutePaths(t *testing.T) {
	cfg := config.Default()
	cfg.Paths.ClassicalMaster = "Classical"
	cfg.Paths.ClassicalAlac = filepath.Join("Custom", "Lossless")
	cfg.Paths.ClassicalSurround = filepath.Join("Custom", "Surround")
	cfg.Paths.ClassicalAac = filepath.Join(t.TempDir(), "Custom AAC")
	r := NewRunner(cfg)
	if got, want := r.classicalAudioOutputRoot(), filepath.Join("Custom", "Lossless"); got != want {
		t.Fatalf("alac = %q, want %q", got, want)
	}
	r.Flags.Atmos = true
	if got, want := r.classicalAudioOutputRoot(), filepath.Join("Custom", "Surround", "Dolby Atmos"); got != want {
		t.Fatalf("atmos = %q, want %q", got, want)
	}
	r.Flags.Atmos = false
	r.Flags.AAC = true
	if got := r.classicalAudioOutputRoot(); got != cfg.Paths.ClassicalAac {
		t.Fatalf("aac = %q, want %q", got, cfg.Paths.ClassicalAac)
	}
}

func TestClassicalAssetsAreSharedAcrossCodecFolders(t *testing.T) {
	requireSymlinks(t)
	root := t.TempDir()
	cfg := config.Default()
	cfg.Paths.Symlinking = true
	cfg.Paths.Master = filepath.Join(root, "General Master")
	cfg.Paths.ClassicalMaster = filepath.Join(root, "Classical Master")
	cfg.Paths.Alac = filepath.Join(root, "Lossless")
	cfg.Paths.Aac = filepath.Join(root, "AAC")
	r := NewRunner(cfg)
	master := filepath.Join(r.classicalMasterRoot(), "Recordings", "Composer", "Work [123]")
	var outputs []string
	for _, aac := range []bool{false, true} {
		r.Flags.AAC = aac
		local := filepath.Join(r.classicalAudioOutputRoot(), "Composer", "Work [123]")
		if err := r.registerSharedAssetDirInRoot(local, master, r.classicalMasterRoot()); err != nil {
			t.Fatal(err)
		}
		if err := r.withSharedAssets(local, "release-extra", func(dir string) error {
			dest := filepath.Join(dir, "release-extra")
			if err := os.MkdirAll(dest, 0755); err != nil {
				return err
			}
			return writeFileIfAbsent(filepath.Join(dest, "release-info.txt"), []byte("shared info"))
		}); err != nil {
			t.Fatal(err)
		}
		outputs = append(outputs, filepath.Join(local, "release-extra", "release-info.txt"))
	}
	expected := filepath.Join(master, "release-extra", "release-info.txt")
	if data, err := os.ReadFile(expected); err != nil || string(data) != "shared info" {
		t.Fatalf("master data = %q, %v", data, err)
	}
	canonicalExpected, err := filepath.EvalSymlinks(expected)
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range outputs {
		if info, err := os.Lstat(out); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("expected symlink at %s: %v", out, err)
		}
		resolved, err := filepath.EvalSymlinks(out)
		if err != nil {
			t.Fatal(err)
		}
		if resolved != canonicalExpected {
			t.Fatalf("target = %q, want %q", resolved, canonicalExpected)
		}
	}
	if _, err := os.Stat(cfg.Paths.Master); !os.IsNotExist(err) {
		t.Fatalf("general master should not be used: %v", err)
	}
}

func TestClassicalRecordingUsesConfiguredFolderTemplates(t *testing.T) {
	fixture := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", "classical", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	recordingID := "ludwig-van-beethoven-1770-pp193-1873004116"
	responseByPath := map[string]string{
		"/api/classical/v10/query/view/us/recording/" + recordingID:                     fixture("api/us_beethoven_en-US.json"),
		"/api/classical/v10/query/view/us/recording/" + recordingID + "/tracksMetadata": fixture("metadata/us_beethoven_en-US.json"),
		"/v1/catalog/us/albums/1873004116":                                              fixture("catalog/us_beethoven_en-US.json"),
	}
	original := download.Client
	t.Cleanup(func() { download.Client = original })
	download.Client = &http.Client{Transport: searchRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, ok := responseByPath[req.URL.Path]
		if !ok {
			t.Fatalf("unexpected request: %s", req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	cfg := config.Default()
	cfg.General.Language = "en-US"
	cfg.General.LiteServer = ""
	cfg.Paths.Alac = filepath.Join(t.TempDir(), "Lossless")
	cfg.Paths.ArtistFolder = "{ArtistName} [{ArtistId}]"
	cfg.Paths.AlbumFolder = "{ArtistName} - {AlbumName} ({ReleaseYear}) [{Codec}]"
	cfg.Paths.ClassicalRecordingFolder = "{ComposerName} - {WorkName} [{RecordingId}]"
	r := NewRunner(cfg)
	r.Flags.LyricOnly = true
	handled, err := r.handleClassicalRecording("https://classical.music.apple.com/us/recording/"+recordingID, "fake-token")
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	expected := filepath.Join(cfg.Paths.Alac, "Classical", "Christian Leotta [276516283]", "Christian Leotta - Beethoven_ Piano Sonatas - Vol. 5 (2014) [ALAC]", "Ludwig van Beethoven - Piano Sonata No. 16 in G Major, Op. 31_1 ["+recordingID+"]")
	if info, err := os.Stat(expected); err != nil || !info.IsDir() {
		t.Fatalf("expected recording directory %q: %v", expected, err)
	}
}

func TestTrackFilenameISRCForNormalAndClassical(t *testing.T) {
	cfg := config.Default()
	cfg.Paths.SongFile = "{SongNumber} - {SongName} [{ISRC}]"
	for _, tc := range []struct {
		name       string
		classical  bool
		isrc, want string
	}{
		{"normal", false, "USRC17607839", "01 - Example [USRC17607839]"},
		{"classical", true, "GBAYC9000011", "01 - Example [GBAYC9000011]"},
		{"missing", false, "", "01 - Example []"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewRunner(cfg)
			track := &model.Track{TaskNum: 1}
			track.Resp.Attributes.Name = "Example"
			track.Resp.Attributes.Isrc = tc.isrc
			if tc.classical {
				track.Classical = &model.ClassicalContext{WorkTitle: "Example work"}
			}
			if got := r.trackFileName(track, ""); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStationStreamFilenameHasNoISRC(t *testing.T) {
	cfg := config.Default()
	cfg.Paths.SongFile = "{SongName} [{ISRC}]"
	if got := NewRunner(cfg).stationStreamFileName("ra.test", "Station"); got != "Station []" {
		t.Fatalf("filename = %q", got)
	}
}
