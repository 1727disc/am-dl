package wrapper

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Tokens are the current web authorization and media user credentials.
type Tokens struct {
	AuthorizationToken string `json:"authorization_token"`
	MediaUserToken     string `json:"media_user_token"`
	Storefront         string `json:"storefront"`
}

// Tokens requests credentials using the wrapper administrator password.
func (c *Client) Tokens(password string) (Tokens, error) {
	var zero Tokens
	if c.BaseURL == "" {
		return zero, ErrNotConfigured
	}
	if password == "" || strings.ContainsAny(password, "\r\n") {
		return zero, errors.New("wrapper admin password is missing or invalid")
	}
	req, err := http.NewRequest(http.MethodPost, c.BaseURL+"/tokens", nil)
	if err != nil {
		return zero, err
	}
	req.Header.Set("Authorization", "Bearer "+password)
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	// Do not forward credentials automatically to a redirect target.
	safeClient := *client
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := safeClient.Do(req)
	if err != nil {
		return zero, fmt.Errorf("wrapper token request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("wrapper token request returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil {
		return zero, err
	}
	if len(body) > 65536 {
		return zero, errors.New("wrapper token response too large")
	}
	var envelope Response[Tokens]
	if err := json.Unmarshal(body, &envelope); err != nil {
		return zero, errors.New("invalid wrapper token response")
	}
	if envelope.Code != 0 || envelope.Data.MediaUserToken == "" {
		return zero, errors.New("wrapper did not return a media user token")
	}
	return envelope.Data, nil
}
