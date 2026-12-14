package app

import (
	"net/url"
	"strings"
)

// trustedStationURL checks destinations before sending account credentials.
func trustedStationURL(raw string, license bool) bool {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil || u.Fragment != "" {
		return false
	}
	if port := u.Port(); port != "" && port != "443" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	trusted := false
	for _, domain := range []string{"apple.com", "applemusic.com", "mzstatic.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			trusted = true
			break
		}
	}
	if !trusted {
		return false
	}
	if !license {
		return true
	}
	if host != "apple.com" && !strings.HasSuffix(host, ".apple.com") {
		return false
	}
	// Match the license paths already accepted by Hiro's radio implementation.
	switch u.EscapedPath() {
	case "/WebObjects/MZPlay.woa/wa/acquireWebPlaybackLicense", "/WebObjects/MZPlay.woa/web/radio/versions/1/license", "/v1/radio/streaming-key-delivery", "/v1/hls/streaming-key-delivery", "/v1/hls/anonymous/streaming-key-delivery", "/WebObjects/MZPlay.woa/wa/fpsRequest", "/WebObjects/MZPlayLocal.woa/wa/fpsRequest", "/WebObjects/MZPlay.woa/podcast/hls/license/streaming/start":
		return true
	default:
		return false
	}
}
