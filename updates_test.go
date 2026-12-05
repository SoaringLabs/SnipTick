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
		invalid  bool
	}{
		{name: "same", current: "0.2.0", response: `{"tag_name":"v0.2.0"}`},
		{name: "older", current: "0.3.0", response: `{"tag_name":"v0.2.0"}`},
		{name: "numeric order", current: "0.9.0", response: `{"tag_name":"v0.10.0"}`, wantTag: "v0.10.0"},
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

			tag, err := findUpdate(t.Context(), tc.current, server.URL)
			if tc.invalid {
				if !errors.Is(err, errReleaseVersion) || tag != "" {
					t.Fatalf("got tag %q and error %v, want version error", tag, err)
				}
			} else if err != nil || tag != tc.wantTag {
				t.Fatalf("got tag %q and error %v, want %q", tag, err, tc.wantTag)
			}
		})
	}
}

func TestFindUpdateMissingRelease(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()

	tag, err := findUpdate(t.Context(), "0.2.0", server.URL)
	if !errors.Is(err, errReleaseUnavailable) || tag != "" {
		t.Fatalf("got tag %q and error %v, want unavailable release error", tag, err)
	}
}

func TestFindUpdateServerFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()

	tag, err := findUpdate(t.Context(), "0.2.0", server.URL)
	if err == nil || tag != "" {
		t.Fatalf("got tag %q and error %v, want server error", tag, err)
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
