package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFindUpdate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		current  string
		response string
		wantTag  string
		wantBody string
		invalid  bool
	}{
		{name: "same", current: "0.2.0", response: `{"tag_name":"v0.2.0"}`},
		{name: "older", current: "0.3.0", response: `{"tag_name":"v0.2.0"}`},
		{name: "numeric order", current: "0.9.0", response: `{"tag_name":"v0.10.0","body":"## English"}`, wantTag: "v0.10.0", wantBody: "## English"},
		{name: "without v prefix", current: "0.2.0", response: `{"tag_name":"0.3.0"}`, wantTag: "0.3.0"},
		{name: "draft", current: "0.2.0", response: `{"tag_name":"v0.3.0","draft":true}`, invalid: true},
		{name: "prerelease", current: "0.2.0", response: `{"tag_name":"v0.3.0","prerelease":true}`, invalid: true},
		{name: "prerelease tag", current: "0.2.0", response: `{"tag_name":"v0.3.0-beta"}`, invalid: true},
		{name: "invalid tag", current: "0.2.0", response: `{"tag_name":"../../other"}`, invalid: true},
		{name: "invalid bundle version", current: "", response: `{"tag_name":"v0.3.0"}`, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(tc.response))
			}))
			defer server.Close()

			release, err := findUpdate(t.Context(), tc.current, server.URL)
			if tc.invalid {
				if !errors.Is(err, errReleaseVersion) || release.Tag != "" {
					t.Fatalf("got tag %q and error %v, want version error", release.Tag, err)
				}
			} else if err != nil || release.Tag != tc.wantTag || release.Body != tc.wantBody {
				t.Fatalf("got tag %q, body %q and error %v, want tag %q and body %q", release.Tag, release.Body, err, tc.wantTag, tc.wantBody)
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
