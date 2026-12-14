package app

import "testing"

func TestTrustedStationURL(t *testing.T) {
	tests := []struct {
		raw           string
		license, want bool
	}{
		{"https://aod.itunes.apple.com/path/master.m3u8", false, true},
		{"https://play.itunes.apple.com/WebObjects/MZPlay.woa/wa/acquireWebPlaybackLicense", true, true},
		{"https://evil.example/path", false, false},
		{"https://apple.com.evil.example/path", false, false},
		{"https://user@apple.com/path", false, false},
		{"http://apple.com/path", false, false},
		{"https://apple.com:444/path", false, false},
		{"https://apple.com/not-a-license", true, false},
		{"https://cdn.mzstatic.com/WebObjects/MZPlay.woa/wa/acquireWebPlaybackLicense", true, false},
	}
	for _, tc := range tests {
		if got := trustedStationURL(tc.raw, tc.license); got != tc.want {
			t.Errorf("trustedStationURL(%q, %v) = %v", tc.raw, tc.license, got)
		}
	}
}
