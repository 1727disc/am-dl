package app

import (
	"errors"
	"testing"

	"amdl/internal/config"
	"amdl/internal/wrapper"
)

func TestStartupCredentialsUsesHiroForNormalRuns(t *testing.T) {
	cfg := config.GeneralConfig{MediaUserToken: "old"}
	catalogCalled := false
	token, err := startupCredentials(&cfg, true, false, "", credentialSources{
		hiro: func() (wrapper.Tokens, error) {
			return wrapper.Tokens{AuthorizationToken: "test-dev", MediaUserToken: "test-media"}, nil
		},
		catalog: func() (string, error) { catalogCalled = true; return "fallback", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if token != "test-dev" || cfg.MediaUserToken != "test-media" || catalogCalled {
		t.Fatal("Hiro credentials were not applied")
	}
}

func TestStartupCredentialsFallsBackWhenHiroUnavailable(t *testing.T) {
	cfg := config.GeneralConfig{MediaUserToken: "configured-user"}
	token, err := startupCredentials(&cfg, true, false, "", credentialSources{
		hiro:    func() (wrapper.Tokens, error) { return wrapper.Tokens{}, errors.New("offline") },
		catalog: func() (string, error) { return "fallback-dev", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if token != "fallback-dev" || cfg.MediaUserToken != "configured-user" {
		t.Fatal("fallback credentials were not preserved")
	}
}

func TestStartupCredentialsLibraryRequiresHiroWhenActive(t *testing.T) {
	cfg := config.GeneralConfig{}
	_, err := startupCredentials(&cfg, true, true, "", credentialSources{
		hiro:    func() (wrapper.Tokens, error) { return wrapper.Tokens{}, errors.New("offline") },
		catalog: func() (string, error) { t.Fatal("unexpected catalog fallback"); return "", nil },
	})
	if err == nil {
		t.Fatal("expected a library credential error")
	}
}

func TestStartupCredentialsWrapperFallbackForLibrary(t *testing.T) {
	cfg := config.GeneralConfig{}
	token, err := startupCredentials(&cfg, false, true, "test-password", credentialSources{
		wrapper: func(password string) (wrapper.Tokens, error) {
			if password != "test-password" {
				t.Fatal("wrong password")
			}
			return wrapper.Tokens{AuthorizationToken: "test-dev", MediaUserToken: "test-user"}, nil
		},
		catalog: func() (string, error) { t.Fatal("unexpected catalog fallback"); return "", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if token != "test-dev" || cfg.MediaUserToken != "test-user" {
		t.Fatal("wrapper credentials were not applied")
	}
}
