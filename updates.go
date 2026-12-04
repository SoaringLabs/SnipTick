package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

const (
	githubReleaseEndpoint = "repos/SoaringLabs/SnipTick/releases/latest"
	githubReleaseAPI      = "https://api.github.com/" + githubReleaseEndpoint
	githubReleasePage     = "https://github.com/SoaringLabs/SnipTick/releases/tag/"
)

var (
	buildCommit       string
	errReleaseAccess  = errors.New("release unavailable")
	errReleaseVersion = errors.New("invalid release version")
)

func formatDisplayVersion(version, commit string) string {
	version = strings.TrimSpace(version)
	commit = strings.TrimSpace(commit)
	if version == "" {
		return ""
	}
	if commit == "" {
		return version
	}
	return fmt.Sprintf("%s (%s)", version, commit)
}

type githubRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// findUpdate returns an empty tag when the installed version is up to date.
func findUpdate(ctx context.Context, current, endpoint string, authenticated func(context.Context) (githubRelease, error)) (string, error) {
	installed, err := releaseVersion(current)
	if err != nil {
		return "", err
	}
	release, err := latestRelease(ctx, endpoint)
	if errors.Is(err, errReleaseAccess) {
		release, err = authenticated(ctx)
	}
	if err != nil {
		return "", err
	}
	if release.Draft || release.Prerelease {
		return "", errReleaseVersion
	}
	latest, err := releaseVersion(release.Tag)
	if err != nil {
		return "", err
	}
	if slices.Compare(latest[:], installed[:]) <= 0 {
		return "", nil
	}
	return release.Tag, nil
}

func releaseVersion(tag string) ([3]uint64, error) {
	var version [3]uint64
	parts := strings.Split(strings.TrimPrefix(tag, "v"), ".")
	if len(parts) != len(version) {
		return version, errReleaseVersion
	}
	for i, part := range parts {
		number, err := strconv.ParseUint(part, 10, 64)
		if err != nil || strconv.FormatUint(number, 10) != part {
			return version, errReleaseVersion
		}
		version[i] = number
	}
	return version, nil
}

func latestRelease(ctx context.Context, endpoint string) (githubRelease, error) {
	var release githubRelease
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return release, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return release, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release)
		return release, err
	case http.StatusNotFound:
		// GitHub also returns 404 for private repositories without authentication.
		return release, errReleaseAccess
	default:
		return release, fmt.Errorf("GitHub release check returned HTTP %d", resp.StatusCode)
	}
}

func authenticatedLatestRelease(ctx context.Context) (githubRelease, error) {
	var release githubRelease
	gh, err := exec.LookPath("gh")
	if err != nil {
		gh = ""
		// Finder-launched apps often do not inherit the user's shell PATH.
		for _, path := range []string{"/opt/homebrew/bin/gh", "/usr/local/bin/gh"} {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
				gh = path
				break
			}
		}
	}
	if gh == "" {
		return release, errReleaseAccess
	}
	cmd := exec.CommandContext(ctx, gh, "api", "--hostname", "github.com", githubReleaseEndpoint,
		"--jq", "{tag_name, draft, prerelease}")
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1")
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return release, ctx.Err()
		}
		return release, errReleaseAccess
	}
	err = json.Unmarshal(out, &release)
	return release, err
}
