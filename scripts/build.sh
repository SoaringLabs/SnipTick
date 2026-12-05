#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ $(uname -s) != Darwin ]]; then
    echo "SnipTick requires macOS and the Xcode command-line tools." >&2
    exit 1
fi

sign_identity=${SNIPTICK_SIGN_IDENTITY:-}
if [[ -z "$sign_identity" && -f .sniptick-signing-identity ]]; then
    sign_identity=$(<.sniptick-signing-identity)
fi
sign_identity=${sign_identity:--}

output_dir=dist/Builds.noindex
mkdir -p "$output_dir"
staging=$(mktemp -d "$output_dir/.build.XXXXXX")
trap 'rm -rf "$staging"' EXIT
app="$staging/SnipTick.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp Info.plist "$app/Contents/Info.plist"
cp assets/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"
cp assets/Assets.car "$app/Contents/Resources/Assets.car"
cp -R locales/*.lproj "$app/Contents/Resources/"
build_commit=$(git rev-parse --short HEAD 2>/dev/null || true)
if [[ -n "$build_commit" && -n "$(git status --porcelain --untracked-files=no 2>/dev/null || true)" ]]; then
    build_commit="${build_commit}-dirty"
fi
ldflags="-s -w -X github.com/egoist/mygo.production=1"
if [[ -n "$build_commit" ]]; then
    ldflags="$ldflags -X main.buildCommit=$build_commit"
fi
export MACOSX_DEPLOYMENT_TARGET=14.2
export CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
export CGO_LDFLAGS="${CGO_LDFLAGS:--O2 -g} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
CGO_ENABLED=1 go build -trimpath \
    -tags mygo_noinspector,sniptick_release -ldflags "$ldflags" \
    -o "$app/Contents/MacOS/SnipTick" .
codesign --force --sign "$sign_identity" --timestamp=none --identifier dev.sniptick.mac "$app"
codesign --verify --strict "$app"

output="$output_dir/SnipTick.app"
if [[ -e "$output" ]]; then
    mv "$output" "$staging/previous.app"
fi
if ! mv "$app" "$output"; then
    if [[ -e "$staging/previous.app" ]]; then
        mv "$staging/previous.app" "$output"
    fi
    exit 1
fi
codesign --verify --strict "$output"
printf '%s\n' "$PWD/$output"
