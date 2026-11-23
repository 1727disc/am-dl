package ampapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"amdl/internal/download"
)

type LabelDetails struct {
	Name    string `json:"name"`
	Artwork struct {
		URL    string `json:"url"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	} `json:"artwork"`
	EditorialArtwork struct {
		BannerUber struct {
			URL    string `json:"url"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
		} `json:"bannerUber"`
	} `json:"editorialArtwork"`
	Description struct {
		Short    string `json:"short"`
		Standard string `json:"standard"`
	} `json:"description"`
}

func GetLabelDetails(storefront, id, language, token, userToken string) (LabelDetails, error) {
	var result LabelDetails
	u := fmt.Sprintf("https://amp-api.music.apple.com/v1/catalog/%s/record-labels/%s", url.PathEscape(storefront), url.PathEscape(id))
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return result, err
	}
	q := url.Values{"art[url]": {"f"}, "extend": {"editorialArtwork"}, "format[resources]": {"map"}, "platform": {"web"}}
	if language != "" {
		q.Set("l", language)
	}
	req.URL.RawQuery = q.Encode()
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", "https://music.apple.com")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	if userToken != "" {
		req.Header.Set("media-user-token", userToken)
	}
	resp, err := download.Client.Do(req)
	if err != nil {
		return result, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("label metadata request failed: %s", resp.Status)
	}
	var payload struct {
		Data []struct {
			Attributes LabelDetails `json:"attributes"`
		} `json:"data"`
		Resources map[string]map[string]struct {
			Attributes LabelDetails `json:"attributes"`
		} `json:"resources"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return result, err
	}
	if item, ok := payload.Resources["record-labels"][id]; ok {
		return item.Attributes, nil
	}
	if len(payload.Data) > 0 && payload.Data[0].Attributes.Name != "" {
		return payload.Data[0].Attributes, nil
	}
	return result, fmt.Errorf("label metadata missing from response")
}
