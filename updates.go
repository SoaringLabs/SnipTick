package main

import (
	"context"
	"encoding/hex"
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
	githubReleases      = "https://github.com/SoaringLabs/SnipTick/releases/"
	githubLatestRelease = githubReleases + "latest"
	updateManifestURL   = githubLatestRelease + "/download/update.json"
	githubReleasePage   = githubReleases + "tag/"
	githubDownloadBase  = githubReleases + "download/"
	maxManifestSize     = 1 << 20
)

var (
	buildCommit           string
	errReleaseUnavailable = errors.New("release unavailable")
	errReleaseVersion     = errors.New("invalid release version")
	errReleaseManifest    = errors.New("invalid update manifest")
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

type releaseManifest struct {
	Tag        string         `json:"tag_name"`
	Body       string         `json:"body"`
	Draft      bool           `json:"draft"`
	Prerelease bool           `json:"prerelease"`
	Assets     []releaseAsset `json:"assets"`
}

type releaseAsset struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Digest    string `json:"digest"`
	Signature string `json:"signature,omitempty"`
}

func (r releaseManifest) macOSAsset(arch string) (releaseAsset, bool) {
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

func (r releaseManifest) hasValidAssets() bool {
	if len(r.Assets) == 0 {
		return false
	}
	prefix := "SnipTick-" + r.Tag + "-macos-"
	seen := make(map[string]bool, len(r.Assets))
	for _, asset := range r.Assets {
		target, ok := strings.CutPrefix(asset.Name, prefix)
		if !ok || (target != "universal.zip" && target != "arm64.zip" && target != "amd64.zip") || seen[target] {
			return false
		}
		seen[target] = true
		digest, ok := strings.CutPrefix(asset.Digest, "sha256:")
		if !ok || len(digest) != 64 || asset.Size <= 0 || asset.Size > 128<<20 {
			return false
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return false
		}
	}
	return true
}

// findUpdate returns an empty release when the installed version is up to date.
func findUpdate(ctx context.Context, current, endpoint string) (releaseManifest, error) {
	return findDesktopUpdate(ctx, current, endpoint, releaseManifest.hasValidAssets)
}
func findDesktopUpdate(ctx context.Context, current, endpoint string, valid func(releaseManifest) bool) (releaseManifest, error) {
	installed, err := releaseVersion(current)
	if err != nil {
		return releaseManifest{}, err
	}
	release, err := fetchUpdateManifest(ctx, endpoint)
	if err != nil {
		return releaseManifest{}, err
	}
	if release.Draft || release.Prerelease {
		return releaseManifest{}, errReleaseVersion
	}
	latest, err := releaseVersion(release.Tag)
	if err != nil {
		return releaseManifest{}, err
	}
	if !valid(release) {
		return releaseManifest{}, errReleaseManifest
	}
	if slices.Compare(latest[:], installed[:]) <= 0 {
		return releaseManifest{}, nil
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

func fetchUpdateManifest(ctx context.Context, endpoint string) (releaseManifest, error) {
	var release releaseManifest
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return release, err
	}
	client := http.Client{CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || (via[0].URL.Scheme == "https" && next.URL.Scheme != "https") {
			return errors.New("invalid update manifest redirect")
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		return release, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestSize+1))
		if err != nil {
			return release, err
		}
		if len(data) > maxManifestSize || json.Unmarshal(data, &release) != nil {
			return releaseManifest{}, errReleaseManifest
		}
		return release, nil
	case http.StatusNotFound:
		return release, errReleaseUnavailable
	default:
		return release, fmt.Errorf("update manifest request returned HTTP %d", resp.StatusCode)
	}
}
