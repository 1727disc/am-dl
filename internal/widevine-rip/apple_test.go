package widevinerip

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDirectLicenseExchangeWithMockServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-developer" || r.Header.Get("X-Apple-Music-User-Token") != "test-user" {
			t.Error("missing synthetic credentials")
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload["adamId"] != "123" {
			t.Error("unexpected item")
		}
		_, _ = w.Write([]byte(`{"license":"dGVzdC1saWNlbnNl","status":0}`))
	}))
	defer server.Close()
	exchange := AppleLicenseExchange(Credentials{AuthToken: "test-developer", MediaUserToken: "test-user"}, server.URL, "123", "test-uri")
	got, err := exchange(context.Background(), []byte("test-challenge"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "test-license" {
		t.Fatal("unexpected license")
	}
}

func TestDirectLicenseExchangeDoesNotFollowRedirects(t *testing.T) {
	contacted := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { contacted = true }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	exchange := AppleLicenseExchange(Credentials{AuthToken: "test-developer", MediaUserToken: "test-user"}, server.URL, "123", "test-uri")
	if _, err := exchange(context.Background(), []byte("test-challenge")); err == nil {
		t.Fatal("expected redirect error")
	}
	if contacted {
		t.Fatal("redirect target received credentials")
	}
}

func TestPlaylistFetchDoesNotForwardMediaTokenOnRedirect(t *testing.T) {
	contacted := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { contacted = true }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	_, err := fetch(context.Background(), server.URL, map[string]string{"Media-User-Token": "synthetic-token"})
	if err == nil {
		t.Fatal("expected redirect error")
	}
	if contacted {
		t.Fatal("redirect target received a request")
	}
}

func TestDirectPlayReadyExchangeUsesPlayReadyKeySystem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload["key-system"] != "com.microsoft.playready" || payload["challenge"] != "dGVzdC1jaGFsbGVuZ2U=" {
			t.Error("unexpected PlayReady request")
		}
		if r.Header.Get("X-Apple-Music-User-Token") != "test-user" {
			t.Error("missing synthetic media token")
		}
		_, _ = w.Write([]byte(`{"license":"dGVzdC1saWNlbnNl","status":0}`))
	}))
	defer server.Close()
	exchange := ApplePlayReadyLicenseExchange(Credentials{AuthToken: "test-developer", MediaUserToken: "test-user"}, server.URL, "123", "test-uri")
	got, err := exchange(context.Background(), []byte("test-challenge"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "test-license" {
		t.Fatal("unexpected license response")
	}
}
