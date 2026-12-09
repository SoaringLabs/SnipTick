package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFindUpdate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		current string
		release releaseManifest
		wantTag string
		invalid bool
	}{
		{name: "same", current: "0.2.0", release: releaseManifest{Tag: "v0.2.0"}},
		{name: "older", current: "0.3.0", release: releaseManifest{Tag: "v0.2.0"}},
		{name: "numeric order", current: "0.9.0", release: releaseManifest{Tag: "v0.10.0"}, wantTag: "v0.10.0"},
		{name: "without v prefix", current: "0.2.0", release: releaseManifest{Tag: "0.3.0"}, wantTag: "0.3.0"},
		{name: "draft", current: "0.2.0", release: releaseManifest{Tag: "v0.3.0", Draft: true}, invalid: true},
		{name: "prerelease", current: "0.2.0", release: releaseManifest{Tag: "v0.3.0", Prerelease: true}, invalid: true},
		{name: "prerelease tag", current: "0.2.0", release: releaseManifest{Tag: "v0.3.0-beta"}, invalid: true},
		{name: "invalid tag", current: "0.2.0", release: releaseManifest{Tag: "../../other"}, invalid: true},
		{name: "invalid bundle version", current: "", release: releaseManifest{Tag: "v0.3.0"}, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const manifestPath = "/releases/latest/download/update.json"
			const assetPath = "/objects/update.json"
			tc.release.Body = "## English\n\nRelease notes."
			tc.release.Assets = []releaseAsset{{
				Name: "SnipTick-" + tc.release.Tag + "-macos-universal.zip", Size: 42, Digest: "sha256:" + strings.Repeat("a", 64),
			}}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case manifestPath:
					http.Redirect(w, r, assetPath, http.StatusFound)
				case assetPath:
					w.Header().Set("Content-Type", "application/octet-stream")
					if err := json.NewEncoder(w).Encode(tc.release); err != nil {
						t.Error(err)
					}
				default:
					t.Errorf("unexpected request to %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()

			release, err := findUpdate(t.Context(), tc.current, server.URL+manifestPath)
			if tc.invalid {
				if !errors.Is(err, errReleaseVersion) || release.Tag != "" {
					t.Fatalf("got tag %q and error %v, want version error", release.Tag, err)
				}
				return
			}
			var wantBody string
			if tc.wantTag != "" {
				wantBody = tc.release.Body
			}
			if err != nil || release.Tag != tc.wantTag || release.Body != wantBody {
				t.Fatalf("got tag %q, body %q and error %v, want tag %q and body %q", release.Tag, release.Body, err, tc.wantTag, wantBody)
			}
			if tc.wantTag != "" {
				asset, ok := release.macOSAsset("arm64")
				if !ok || asset != tc.release.Assets[0] {
					t.Fatalf("got asset %+v, want %+v", asset, tc.release.Assets[0])
				}
			}
		})
	}
}

func TestFindUpdateRejectsInvalidManifest(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "invalid JSON", body: "<html>"},
		{name: "trailing data", body: `{"tag_name":"v0.3.0"} {}`},
		{name: "oversized", body: `{"tag_name":"v0.3.0"}` + strings.Repeat(" ", maxManifestSize)},
		{name: "missing assets", body: `{"tag_name":"v0.3.0"}`},
		{name: "missing digest", body: `{"tag_name":"v0.3.0","assets":[{"name":"SnipTick-v0.3.0-macos-universal.zip","size":42}]}`},
		{name: "wrong tag in asset", body: `{"tag_name":"v0.3.0","assets":[{"name":"SnipTick-v0.2.0-macos-universal.zip","size":42,"digest":"sha256:` + strings.Repeat("a", 64) + `"}]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(tc.body))
			}))
			defer server.Close()

			release, err := findUpdate(t.Context(), "0.2.0", server.URL)
			if release.Tag != "" || !errors.Is(err, errReleaseManifest) {
				t.Fatalf("got tag %q and error %v, want invalid manifest error", release.Tag, err)
			}
		})
	}
}

func TestFindUpdateMissingRelease(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	release, err := findUpdate(t.Context(), "0.2.0", server.URL)
	if !errors.Is(err, errReleaseUnavailable) || release.Tag != "" {
		t.Fatalf("got tag %q and error %v, want unavailable release error", release.Tag, err)
	}
}

func TestFindUpdateServerFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	release, err := findUpdate(t.Context(), "0.2.0", server.URL)
	if err == nil || release.Tag != "" {
		t.Fatalf("got tag %q and error %v, want server error", release.Tag, err)
	}
}

func TestFormatDisplayVersion(t *testing.T) {
	cases := []struct {
		version, commit, want string
	}{
		{"0.2.1", "d8695dd", "0.2.1 (d8695dd)"},
		{"0.2.1", "", "0.2.1"},
		{"", "d8695dd", ""},
	}
	for _, tc := range cases {
		if got := formatDisplayVersion(tc.version, tc.commit); got != tc.want {
			t.Errorf("formatDisplayVersion(%q, %q) = %q; want %q", tc.version, tc.commit, got, tc.want)
		}
	}
}
