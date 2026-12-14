package playreadyrip

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"

	widevine "amdl/internal/widevine-rip"
	"amdl/internal/wrapper"

	puppyready "git.gay/itouakirai/puppyready"
)

const playReadyKeyFormat = "com.microsoft.playready"

// FetchStream obtains a PlayReady content key from wrapper-lite and returns
// the stream in the same form as the Widevine backends, ready for
// widevinerip.DownloadStream. A clear playlist yields a stream without key.
func FetchStream(ctx context.Context, adamID string, playlistURL string, liteServerURL string) (widevine.Stream, error) {
	if liteServerURL == "" {
		return widevine.Stream{}, errors.New("lite-server is not configured")
	}

	return fetchStream(ctx, playlistURL, func(_ context.Context, challenge []byte, uri string) ([]byte, error) {
		return requestLicense(adamID, base64.StdEncoding.EncodeToString(challenge), uri, liteServerURL)
	})
}

// FetchStreamDirect uses the supplied account credentials with the direct
// Apple exchange rather than routing the license request through wrapper.
func FetchStreamDirect(ctx context.Context, adamID, playlistURL string, creds widevine.Credentials) (widevine.Stream, error) {
	return fetchStream(ctx, playlistURL, func(ctx context.Context, challenge []byte, uri string) ([]byte, error) {
		return widevine.ApplePlayReadyLicenseExchange(creds, "", adamID, uri)(ctx, challenge)
	})
}

type licenseExchange func(context.Context, []byte, string) ([]byte, error)

func fetchStream(ctx context.Context, playlistURL string, exchange licenseExchange) (widevine.Stream, error) {
	playlist, err := widevine.FetchMediaPlaylist(ctx, playlistURL, playReadyKeyFormat)
	if err != nil {
		return widevine.Stream{}, err
	}
	if !playlist.Encrypted() {
		return widevine.Stream{URLs: playlist.StreamURLs()}, nil
	}

	key, err := getContentKey(ctx, playlist.KeyPayload, playlist.KeyURIPrefix, exchange)
	if err != nil {
		return widevine.Stream{}, err
	}

	return widevine.Stream{Key: key, URLs: playlist.StreamURLs()}, nil
}

func getContentKey(ctx context.Context, keyPayload string, uriPrefix string, exchange licenseExchange) ([]byte, error) {
	device, err := puppyready.DefaultDevice()
	if err != nil {
		return nil, fmt.Errorf("initialize PlayReady device: %w", err)
	}

	cdm := puppyready.NewCDM(device)
	sessionID, err := cdm.Open()
	if err != nil {
		return nil, fmt.Errorf("open PlayReady session: %w", err)
	}
	defer cdm.Close(sessionID)

	wrmHeader, licenseURI, err := buildWRMHeader(keyPayload, uriPrefix)
	if err != nil {
		return nil, err
	}

	challenge, err := cdm.GetLicenseChallenge(sessionID, wrmHeader)
	if err != nil {
		return nil, fmt.Errorf("create PlayReady challenge: %w", err)
	}

	licenseXML, err := exchange(ctx, []byte(challenge), licenseURI)
	if err != nil {
		return nil, err
	}
	if err := cdm.ParseLicense(sessionID, licenseXML); err != nil {
		return nil, fmt.Errorf("parse PlayReady license: %w", err)
	}

	keys, err := cdm.GetKeys(sessionID)
	if err != nil {
		return nil, fmt.Errorf("get PlayReady content key: %w", err)
	}
	if len(keys) == 0 {
		return nil, errors.New("PlayReady license returned no content keys")
	}
	if len(keys[0].Key) == 0 {
		return nil, errors.New("PlayReady license returned an empty content key")
	}
	return append([]byte(nil), keys[0].Key...), nil
}

func buildWRMHeader(keyPayload string, uriPrefix string) (string, string, error) {
	licenseURI := uriPrefix + "," + keyPayload
	if pssh, err := puppyready.ParsePSSH(keyPayload); err == nil {
		if len(pssh.WRMHeaders) == 0 {
			return "", "", errors.New("PlayReady PSSH contains no WRM header")
		}
		return pssh.WRMHeaders[0], licenseURI, nil
	}

	decodedInput, err := base64.StdEncoding.DecodeString(keyPayload)
	if err != nil {
		return "", "", fmt.Errorf("decode PlayReady PSSH/KID: %w", err)
	}
	if len(decodedInput) != 16 {
		return "", "", errors.New("PlayReady key data is neither PSSH nor a 16-byte KID")
	}

	wrmHeader := `<WRMHEADER xmlns="http://schemas.microsoft.com/DRM/2007/03/PlayReadyHeader" version="4.0.0.0"><DATA><PROTECTINFO><KEYLEN>16</KEYLEN><ALGID>AESCTR</ALGID></PROTECTINFO><KID>` + keyPayload + `</KID></DATA></WRMHEADER>`
	return wrmHeader, "data:;base64," + keyPayload, nil
}

func requestLicense(adamID string, challenge string, uri string, liteServerURL string) ([]byte, error) {
	return wrapper.GetPlayReadyLicense(liteServerURL, adamID, challenge, uri)
}
