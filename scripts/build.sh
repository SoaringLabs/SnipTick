#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."

if [[ $(uname -s) != Darwin ]]; then
    echo "SnipTick requires macOS and the Xcode command-line tools." >&2
    exit 1
fi

app_name=SnipTick
bundle_id=$(/usr/libexec/PlistBuddy -c 'Print CFBundleIdentifier' Info.plist)
sign_options=(--timestamp=none)
case "${1-dev}" in
    dev)
        app_name="SnipTick Dev"
        bundle_id="$bundle_id.dev"
        signing_authority="Apple Development"
        signing_variable=SNIPTICK_SIGN_IDENTITY
        sign_identity=${SNIPTICK_SIGN_IDENTITY:-}
        if [[ -z "$sign_identity" && -f .sniptick-signing-identity ]]; then
            sign_identity=$(<.sniptick-signing-identity)
        fi
        ;;
    prod)
        signing_authority="Developer ID Application"
        signing_variable=SNIPTICK_RELEASE_SIGN_IDENTITY
        sign_identity=${SNIPTICK_RELEASE_SIGN_IDENTITY:-}
        sign_options=(--timestamp --options runtime)
        ;;
    *)
        echo "Usage: $0 [dev | prod {arm64|amd64}]" >&2
        exit 2
        ;;
esac
if [[ "${1-dev}" == prod ]]; then
    if [[ $# != 2 || ( "$2" != arm64 && "$2" != amd64 ) ]]; then
        echo "Usage: $0 prod {arm64|amd64}" >&2
        exit 2
    fi
elif [[ $# -gt 1 ]]; then
    echo "Usage: $0 [dev | prod {arm64|amd64}]" >&2
    exit 2
fi

if [[ -z "$sign_identity" ]]; then
    sign_identity=$(security find-identity -v -p codesigning |
        awk -v authority="$signing_authority" 'index($0, "\"" authority ": ") { print $2 }')
    if [[ -z "$sign_identity" || "$sign_identity" == *$'\n'* ]]; then
        echo "Set $signing_variable to a valid $signing_authority code-signing identity." >&2
        exit 1
    fi
fi

requirement="identifier \"$bundle_id\""
if [[ "${1-dev}" != dev || "$sign_identity" != - ]]; then
    requirement="$requirement and anchor apple generic and certificate leaf[subject.CN] = \"$signing_authority: \"*"
fi

output_dir=dist/Builds.noindex
if [[ "${1-dev}" == prod ]]; then
    output_dir="$output_dir/$2"
fi
mkdir -p "$output_dir"
staging=$(mktemp -d "$output_dir/.build.XXXXXX")
trap 'rm -rf "$staging"' EXIT
app="$staging/$app_name.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
plist="$app/Contents/Info.plist"
cp Info.plist "$plist"
plutil -replace CFBundleIdentifier -string "$bundle_id" "$plist"
plutil -replace CFBundleName -string "$app_name" "$plist"
plutil -replace CFBundleDisplayName -string "$app_name" "$plist"
cp assets/AppIcon.icns "$app/Contents/Resources/AppIcon.icns"
cp assets/Assets.car "$app/Contents/Resources/Assets.car"
cp -R locales/*.lproj "$app/Contents/Resources/"
build_commit=$(git rev-parse --short HEAD 2>/dev/null || true)
if [[ -n "$build_commit" && -n "$(git status --porcelain 2>/dev/null || true)" ]]; then
    build_commit="${build_commit}-dirty"
fi
ldflags="-s -w -X github.com/egoist/mygo.production=1 -X main.appBundleID=$bundle_id"
if [[ -n "$build_commit" ]]; then
    plutil -insert SnipTickBuildCommit -string "$build_commit" "$plist"
    ldflags="$ldflags -X main.buildCommit=$build_commit"
fi
export MACOSX_DEPLOYMENT_TARGET
MACOSX_DEPLOYMENT_TARGET=$(/usr/libexec/PlistBuddy -c 'Print LSMinimumSystemVersion' "$plist")
export CGO_CFLAGS="${CGO_CFLAGS:--O2 -g} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET -Werror=unguarded-availability"
export CGO_LDFLAGS="${CGO_LDFLAGS:--O2 -g} -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET"
build_binary() {
    GOOS=darwin GOARCH="$1" CGO_ENABLED=1 go build -trimpath \
        -tags mygo_noinspector,sniptick_release -ldflags "$ldflags" \
        -o "$2" .
}

executable="$app/Contents/MacOS/SnipTick"
if [[ "${1-dev}" == prod ]]; then
    build_binary "$2" "$executable"
    expected=$2
    if [[ "$expected" == amd64 ]]; then expected=x86_64; fi
    if [[ "$(xcrun lipo -archs "$executable")" != "$expected" ]]; then
        echo "Unexpected architecture for $2" >&2
        exit 1
    fi
else
    build_binary "$(go env GOARCH)" "$executable"
fi
codesign --force --sign "$sign_identity" "${sign_options[@]}" --identifier "$bundle_id" "$app"
codesign --verify --strict -R="$requirement" "$app"

output="$output_dir/$app_name.app"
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
