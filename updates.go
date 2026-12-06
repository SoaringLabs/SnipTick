package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const (
	githubReleaseAPI   = "https://api.github.com/repos/SoaringLabs/SnipTick/releases/latest"
	githubReleasePage  = "https://github.com/SoaringLabs/SnipTick/releases/tag/"
	githubDownloadBase = "https://github.com/SoaringLabs/SnipTick/releases/download/"
)

var (
	buildCommit           string
	errReleaseUnavailable = errors.New("release unavailable")
	errReleaseVersion     = errors.New("invalid release version")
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
	Tag        string         `json:"tag_name"`
	Body       string         `json:"body"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

func (r githubRelease) macOSAsset(arch string) (releaseAsset, bool) {
	if arch != "arm64" && arch != "amd64" {
		return releaseAsset{}, false
	}
	for _, target := range []string{"universal", arch} {
		name := fmt.Sprintf("SnipTick-%s-macos-%s.zip", r.Tag, target)
		for _, asset := range r.Assets {
			if asset.Name == name && asset.Size > 0 && asset.Size <= 128<<20 {
				return asset, true
			}
		}
	}
	return releaseAsset{}, false
}

// findUpdate returns an empty release when the installed version is up to date.
func findUpdate(ctx context.Context, current, endpoint string) (githubRelease, error) {
	installed, err := releaseVersion(current)
	if err != nil {
		return githubRelease{}, err
	}
	release, err := latestRelease(ctx, endpoint)
	if err != nil {
		return githubRelease{}, err
	}
	if release.Draft || release.Prerelease {
		return githubRelease{}, errReleaseVersion
	}
	latest, err := releaseVersion(release.Tag)
	if err != nil {
		return githubRelease{}, err
	}
	if slices.Compare(latest[:], installed[:]) <= 0 {
		return githubRelease{}, nil
	}
	return release, nil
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
		return release, errReleaseUnavailable
	default:
		return release, fmt.Errorf("GitHub release check returned HTTP %d", resp.StatusCode)
	}
}
