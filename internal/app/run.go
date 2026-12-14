package app

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/AlecAivazis/survey/v2"
	"github.com/spf13/pflag"
	"golang.org/x/term"

	ampapi "amdl/internal/amp-api"
	"amdl/internal/config"
	"amdl/internal/download"
	"amdl/internal/hiroenv"
	"amdl/internal/updater"
	"amdl/internal/version"
	"amdl/internal/wrapper"
)

func Main() {
	r := NewRunner(config.ConfigSet{})

	var (
		configFile  string
		search_type string
		hiroSetup   bool
	)
	pflag.StringVarP(&configFile, "config", "c", "", "Path to custom config file (default: config.yaml)")
	pflag.StringVar(&search_type, "search", "", "Search the catalog or your library.")
	pflag.BoolVar(&hiroSetup, "hiro-setup", false, "Set up the local Hiro device and sign in interactively")
	pflag.BoolVar(&r.Flags.Atmos, "atmos", false, "Enable atmos download mode")
	pflag.BoolVar(&r.Flags.DolbyAudio, "dolby-audio", false, "Download Dolby Audio (AC-3)")
	pflag.BoolVar(&r.Flags.AAC, "aac", false, "Enable adm-aac download mode")
	pflag.BoolVar(&r.Flags.Select, "select", false, "Enable selective download")
	pflag.BoolVar(&r.Flags.ArtistSelect, "all-album", false, "Download all artist albums")
	pflag.BoolVar(&r.Flags.Debug, "debug", false, "Enable debug mode to show audio quality information")
	pflag.BoolVar(&r.Flags.PrintJSON, "json", false, "Output JSON summary at the end")
	pflag.BoolVar(&r.Flags.GetURL, "get-url", false, "Print Apple Music URLs; add 'full' to expand albums, playlists, and artists")
	pflag.BoolVar(&r.Flags.SaveM3U8, "save-m3u8-playlist", false, "Save M3U8 playlist file")
	pflag.BoolVar(&r.Flags.LyricOnly, "lyric", false, "Download lyrics only, without songs or videos")
	pflag.BoolVar(&r.Flags.Refresh, "refresh", false, "Choose existing content to refresh")
	pflag.StringVar(&r.Flags.LiteServerFlag, "lite-server", "", "wrapper-lite HTTP API endpoint for this run")
	pflag.Int("alac-max", 0, "Specify the max quality for download alac")
	pflag.Int("atmos-max", 0, "Specify the max quality for download atmos")
	pflag.String("aac-type", "", "Select AAC type, aac aac-binaural aac-downmix")
	pflag.String("mv-audio-type", "", "Select MV audio type, atmos ac3 aac")
	pflag.Int("mv-max", 0, "Specify the max quality for download MV")
	pflag.BoolVarP(&r.Flags.Version, "version", "v", false, "Print version information and exit")
	pflag.BoolVarP(&r.Flags.Update, "update", "U", false, "Perform self-update and interactive config migration")
	pflag.BoolVar(&r.Flags.CheckUpdate, "check-update", false, "Check for available updates without downloading")
	pflag.BoolVarP(&r.Flags.Yes, "yes", "y", false, "Automatically accept defaults during update")
	pflag.BoolVar(&r.Flags.ForceUpdate, "force-update", false, "With --update, reinstall the latest release even if already up to date")
	// Invoked by --update on the freshly installed binary, so migration uses that release's config.yaml.example.
	pflag.BoolVar(&r.Flags.MigrateConfig, "migrate-config", false, "Add options introduced by this version to the config file")
	_ = pflag.CommandLine.MarkHidden("migrate-config")

	pflag.Usage = func() {
		prog := progName()
		fmt.Fprintf(os.Stderr, "Usage: %s [options] [url1 url2 ...]\n", prog)
		fmt.Fprintf(os.Stderr, "Search Usage: %s --search [album|song|artist|video|playlist|label] <query>\n", prog)
		fmt.Fprintf(os.Stderr, "Library Search: %s --search library [recent|playlist|song|album] [query]\n", prog)
		fmt.Println("\nOptions:")
		pflag.PrintDefaults()
	}

	parsedArgs, getURLFull := extractGetURLFull(os.Args[1:])
	if err := pflag.CommandLine.Parse(parsedArgs); err != nil {
		return
	}
	if hiroSetup {
		if err := hiroenv.Setup(); err != nil {
			fmt.Fprintf(os.Stderr, "Hiro setup failed: %v\n", err)
			os.Exit(1)
		}
		return
	}
	if err := hiroenv.Activate(); err != nil {
		fmt.Fprintf(os.Stderr, "Hiro configuration error: %v\n", err)
		os.Exit(1)
	}
	if r.Flags.DolbyAudio {
		r.Flags.Atmos = true
	}

	if r.Flags.Version {
		fmt.Println(version.Info())
		return
	}

	if r.Flags.MigrateConfig {
		if err := updater.RunConfigMigration(configFile, r.Flags.Yes); err != nil {
			fmt.Printf("Config migration failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if r.Flags.CheckUpdate || r.Flags.Update {
		_ = r.loadConfig(config.LoadOptions{
			ConfigFile:             configFile,
			FlagSet:                pflag.CommandLine,
			DisableMissingWarnings: true,
		})
		proxyURL := r.Config.General.Proxy

		if r.Flags.CheckUpdate {
			if err := updater.CheckUpdateOnly(proxyURL); err != nil {
				fmt.Printf("Update check error: %v\n", err)
			}
			return
		}

		if r.Flags.Update {
			if err := updater.ExecuteSelfUpdate(configFile, proxyURL, r.Flags.Yes, r.Flags.ForceUpdate); err != nil {
				fmt.Printf("Self-update failed: %v\n", err)
				os.Exit(1)
			}
			return
		}
	}

	if version.ReleaseChannel == "hiro" && os.Getenv("AMDL_HIRO_STATE") == "" && (search_type != "" || len(pflag.Args()) > 0) {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			fmt.Fprintln(os.Stderr, "Hiro needs first-time interactive setup; run --hiro-setup in a terminal.")
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "First run: preparing Hiro and signing in...")
		if err := hiroenv.Setup(); err != nil {
			fmt.Fprintf(os.Stderr, "Hiro setup failed: %v\n", err)
			os.Exit(1)
		}
		if err := hiroenv.Activate(); err != nil {
			fmt.Fprintf(os.Stderr, "Hiro configuration error: %v\n", err)
			os.Exit(1)
		}
	}

	err := r.loadConfig(config.LoadOptions{
		ConfigFile: configFile,
		FlagSet:    pflag.CommandLine,
	})
	if err != nil {
		fmt.Printf("load Config failed: %v\n", err)
		return
	}
	for name, value := range map[string]string{
		"AMDL_WIDEVINE_KEY_FILE":       r.Config.General.WidevineKeyFile,
		"AMDL_WIDEVINE_CLIENT_ID_FILE": r.Config.General.WidevineClientFile,
	} {
		if value != "" && os.Getenv(name) == "" {
			if err := os.Setenv(name, value); err != nil {
				fmt.Fprintf(os.Stderr, "Widevine configuration error: %v\n", err)
				return
			}
		}
	}

	if r.Flags.GetURL && (r.Flags.Refresh || r.Flags.LyricOnly || r.Flags.Debug) {
		fmt.Println("--get-url cannot be combined with --refresh, --lyric, or --debug.")
		return
	}
	if r.Flags.Refresh {
		if r.Flags.LyricOnly {
			fmt.Println("--refresh and --lyric cannot be used together.")
			return
		}
		var selected []string
		prompt := &survey.MultiSelect{Message: "What do you want to refresh?", Options: []string{"Audio", "Lyrics", "Covers", "Motion Artwork", "Album information", "Artist information"}}
		if err := survey.AskOne(prompt, &selected); err != nil {
			fmt.Printf("Refresh selection cancelled: %v\n", err)
			return
		}
		if len(selected) == 0 {
			fmt.Println("No refresh options selected.")
			return
		}
		r.refreshSelection = make(map[string]bool)
		for _, category := range selected {
			r.refreshSelection[category] = true
		}
		if r.wantsRefresh("Motion Artwork") {
			r.Config.Metadata.Artwork.SaveReleaseAnimated = true
			r.Config.Metadata.Artwork.SaveArtistAnimated = true
			r.Config.Metadata.Extras.SaveReleaseExtras = true
			r.Config.Metadata.Extras.SaveArtistExtras = true
		}
		if r.wantsRefresh("Covers") {
			r.Config.Metadata.Artwork.SaveArtist = true
		}
		if r.wantsRefresh("Artist information") {
			r.Config.Metadata.Extras.SaveArtistExtras = true
		}
		if r.wantsRefresh("Album information") {
			r.Config.Metadata.Extras.SaveReleaseExtras = true
		}

	}
	updater.PrintStartupUpdateNotice(r.Config.General.Proxy)
	if r.Flags.LiteServerFlag == "" {
		r.Flags.LiteServerFlag = r.Config.General.LiteServer
	}

	if os.Getenv("AMDL_HIRO_STATE") == "" {
		if regions, err := r.getLiteRegions(); err != nil {
			fmt.Println("Warning: failed to query lite-server /status:", err)
		} else {
			fmt.Printf("lite-server regions: %s\n", regions)
		}
	}
	if err := download.Init(r.Config.General.Proxy); err != nil {
		fmt.Printf("proxy config error: %v\n", err)
		return
	}
	libraryAccess := search_type == "library"
	for _, arg := range pflag.Args() {
		if strings.Contains(arg, "/private-library/") {
			libraryAccess = true
			break
		}
	}
	token, err := startupCredentials(&r.Config.General, os.Getenv("AMDL_HIRO_STATE") != "", libraryAccess, os.Getenv("WLITE_PWD"), credentialSources{
		hiro:    wrapper.HiroTokens,
		wrapper: wrapper.New(r.Flags.LiteServerFlag).Tokens,
		catalog: ampapi.GetToken,
	})
	if err != nil {
		fmt.Println("Failed to get credentials:", err)
		return
	}

	args := pflag.Args()

	if search_type != "" {
		scope, searchArgs := parseSearchInput(search_type, args)
		classicalArtist := search_type == "classical"
		if classicalArtist {
			if len(args) == 0 || (args[0] != "artist" && args[0] != "album" && args[0] != "track" && args[0] != "playlist") {
				fmt.Println("Use --search classical artist|album|track|playlist <query>.")
				return
			}
			searchArgs = args[1:]
		}
		if search_type != "library" && strings.TrimSpace(strings.Join(searchArgs, " ")) == "" {
			fmt.Println("Error: --search flag requires a query.")
			pflag.Usage()
			return
		}
		var selectedUrl string
		if search_type == "library" {
			selectedUrl, err = r.searchLibrary(args, &token)
		} else if classicalArtist {
			selectedUrl, err = r.searchClassical(strings.Join(searchArgs, " "), args[0], token)
		} else {
			selectedUrl, err = r.handleSearch(scope, searchArgs, token)
		}
		if err != nil {
			fmt.Printf("\nSearch process failed: %v\n", err)
			return
		}
		if selectedUrl == "" {
			fmt.Println("\nExiting.")
			return
		}
		os.Args = []string{selectedUrl}
	} else {
		if len(args) == 0 {
			fmt.Println("No URLs provided. Please provide at least one URL.")
			pflag.Usage()
			return
		}
		os.Args = args
	}
	if r.Flags.GetURL {
		for _, input := range os.Args {
			links, err := r.getPublicURLs(input, token, getURLFull)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Could not get URLs: %v\n", err)
				continue
			}
			for _, link := range links {
				fmt.Println(link)
			}
		}
		return
	}

	if strings.Contains(os.Args[0], "/artist/") {
		urlArtistName, urlArtistID, err := r.getUrlArtistName(os.Args[0], token)
		if err != nil {
			fmt.Println("Failed to get artistname.")
			return
		}
		r.Config.Paths.ArtistFolder = strings.NewReplacer(
			"{UrlArtistName}", r.LimitString(urlArtistName),
			"{ArtistId}", urlArtistID,
		).Replace(r.Config.Paths.ArtistFolder)
		if r.artistInformationOnlyRefresh() {
			storefront, _ := checkUrl(os.Args[0], "artist")
			folderName := strings.ReplaceAll(r.Config.Paths.ArtistFolder, "{ArtistName}", r.LimitString(urlArtistName))
			folderName = strings.TrimSpace(strings.TrimSuffix(folderName, "."))
			artistDir := filepath.Join(r.audioOutputRoot(), forbiddenNames.ReplaceAllString(folderName, "_"))
			masterDir := filepath.Join(r.Config.Paths.Master, assetFolderName(r.LimitString(urlArtistName), urlArtistID))
			if err := r.registerSharedAssetDir(artistDir, masterDir); err != nil {
				fmt.Printf("Failed to refresh artist information: %v\n", err)
				return
			}
			if err := r.withSharedAssets(artistDir, "artist-extra", func(dir string) error {
				return r.saveArtistDetails(dir, storefront, urlArtistID, token, r.Config.General.MediaUserToken)
			}); err != nil {
				fmt.Printf("Failed to refresh artist information: %v\n", err)
			}
			return
		}
		albumArgs, err := r.checkArtist(os.Args[0], token, "albums")
		if err != nil {
			fmt.Println("Failed to get artist albums.")
			return
		}
		var mvArgs []string
		if !r.Flags.LyricOnly && !r.Flags.Refresh {
			mvArgs, err = r.checkArtist(os.Args[0], token, "music-videos")
			if err != nil {
				fmt.Println("Failed to get artist music-videos.")
			}
		}
		os.Args = append(albumArgs, mvArgs...)
	}
	albumTotal := len(os.Args)
	for {
		for albumNum, urlRaw := range os.Args {
			fmt.Printf("Queue %d of %d: ", albumNum+1, albumTotal)
			var storefront, albumId string
			if handled, err := r.handlePrivateLibrary(urlRaw, token); handled {
				if err != nil {
					fmt.Println("Failed to download library item:", err)
					r.State.Counter.Error++
				}
				continue
			}
			if handled, err := r.handleClassicalRecording(urlRaw, token); handled {
				if err != nil {
					fmt.Println("Failed to download Classical recording:", err)
					r.State.Counter.Error++
				}
				continue
			}

			if strings.Contains(urlRaw, "/music-video/") {
				if r.Flags.LyricOnly || r.Flags.Refresh {
					fmt.Println("Music video skipped in this mode.")
					continue
				}
				fmt.Println("Music Video")
				if r.Flags.Debug {
					continue
				}
				r.State.Counter.Total++
				if r.Config.General.LiteServer == "" {
					fmt.Println(": lite-server is not set, skip MV dl")
					r.State.Counter.Success++
					continue
				}
				mvSaveDir := strings.NewReplacer(
					"{ArtistName}", "",
					"{UrlArtistName}", "",
					"{ArtistId}", "",
				).Replace(r.Config.Paths.ArtistFolder)
				if mvSaveDir != "" {
					mvSaveDir = filepath.Join(r.Config.Paths.MV, forbiddenNames.ReplaceAllString(mvSaveDir, "_"))
				} else {
					mvSaveDir = r.Config.Paths.MV
				}
				storefront, albumId = checkUrl(urlRaw, "mv")
				err := r.mvDownloader(albumId, mvSaveDir, token, storefront, nil)
				if err != nil {
					fmt.Println("\u26A0 Failed to dl MV:", err)
					r.State.Counter.Error++
					continue
				}
				r.State.Counter.Success++
				continue
			}
			if strings.Contains(urlRaw, "/song/") {
				fmt.Println("Song")
				storefront, songId := checkUrl(urlRaw, "song")
				if storefront == "" || songId == "" {
					fmt.Println("Invalid song URL format.")
					continue
				}
				err := r.ripSong(songId, token, storefront, r.Config.General.MediaUserToken)
				if err != nil {
					fmt.Println("Failed to rip song:", err)
				}
				continue
			}
			parse, err := url.Parse(urlRaw)
			if err != nil {
				fmt.Printf("Invalid URL: %v\n", err)
				r.State.Counter.Error++
				continue
			}
			var urlArg_i = parse.Query().Get("i")

			if strings.Contains(urlRaw, "/album/") {
				fmt.Println("Album")
				storefront, albumId = checkUrl(urlRaw, "album")
				err := r.ripAlbum(albumId, token, storefront, r.Config.General.MediaUserToken, urlArg_i)
				if err != nil {
					fmt.Println("Failed to rip album:", err)
				}
			} else if strings.Contains(urlRaw, "/playlist/") {
				fmt.Println("Playlist")
				storefront, albumId = checkUrl(urlRaw, "playlist")
				err := r.ripPlaylist(albumId, token, storefront, r.Config.General.MediaUserToken)
				if err != nil {
					fmt.Println("Failed to rip playlist:", err)
				}
			} else if strings.Contains(urlRaw, "/station/") {
				fmt.Printf("Station")
				storefront, albumId = checkUrl(urlRaw, "station")
				if len(r.Config.General.MediaUserToken) <= 50 {
					fmt.Println(": meida-user-token is not set, skip station dl")
					continue
				}
				err := r.ripStation(albumId, token, storefront, r.Config.General.MediaUserToken)
				if err != nil {
					fmt.Println("Failed to rip station:", err)
				}
			} else {
				fmt.Println("Invalid type")
			}
		}
		fmt.Printf("=======  [\u2714 ] Completed: %d/%d  |  [\u26A0 ] Warnings: %d  |  [\u2716 ] Errors: %d  =======\n", r.State.Counter.Success, r.State.Counter.Total, r.State.Counter.Unavailable+r.State.Counter.NotSong, r.State.Counter.Error)
		if r.State.Counter.Error == 0 {
			break
		} else if r.Config.General.ExitOnError {
			fmt.Println("Error detected, exiting...")
			os.Exit(1)
		} else {
			fmt.Println("Error detected, press Enter to try again...")
			fmt.Scanln()
			fmt.Println("Start trying again...")
		}

		r.State.Counter = Counter{}
	}

	// Print JSON output
	if r.Flags.PrintJSON {
		jsonOutput, err := json.Marshal(r.State.AddedTracks)
		if err != nil {
			fmt.Println("Error generating JSON output:", err)
		} else {
			fmt.Println(string(jsonOutput))
		}
	}
}

func getProgName(arg0 string) string {
	if arg0 == "" {
		return "amdl"
	}
	if strings.Contains(arg0, "go-build") {
		return "go run main.go"
	}
	// Normalize backslashes to forward slashes so Windows paths work across platforms (e.g. Linux CI).
	s := strings.ReplaceAll(arg0, "\\", "/")
	s = strings.TrimRight(s, "/")
	if idx := strings.LastIndex(s, "/"); idx != -1 {
		s = s[idx+1:]
	}
	// Strip Windows volume/drive prefix if present (e.g. C:amdl.exe)
	if len(s) >= 2 && s[1] == ':' && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= 'A' && s[0] <= 'Z')) {
		s = s[2:]
	}
	if s != "" && s != "." && s != "/" {
		return s
	}
	return "amdl"
}

func progName() string {
	if len(os.Args) > 0 {
		return getProgName(os.Args[0])
	}
	return "amdl"
}
