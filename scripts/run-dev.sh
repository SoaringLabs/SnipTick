#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."

install_dir="$HOME/Applications"
mkdir -p "$install_dir"
install_dir=$(cd "$install_dir" && pwd -P)
installed="$install_dir/SnipTick Dev.app"
executable="$installed/Contents/MacOS/SnipTick"
bundle_id=$(/usr/libexec/PlistBuddy -c 'Print CFBundleIdentifier' Info.plist).dev

dev_pids() {
    local pid
    for pid in $(/usr/bin/pgrep -x SnipTick || true); do
        if [[ $(/bin/ps -ww -p "$pid" -o comm=) == "$executable" ]]; then
            printf '%s\n' "$pid"
        fi
    done
}

lock="$install_dir/.sniptick-dev-install.lock"
if ! mkdir "$lock" 2>/dev/null; then
    echo "Could not lock the SnipTick Dev installation at $lock." >&2
    exit 1
fi

staging=""
replaced=false
ready=false
cleanup() {
    if [[ -n "$staging" ]]; then
        if [[ "$ready" == false && "$replaced" == true ]]; then
            mv "$installed" "$staging/failed.app" || true
        fi
        if [[ "$ready" == false && -d "$staging/previous.app" ]]; then
            if [[ -e "$installed" ]] || ! mv "$staging/previous.app" "$installed"; then
                echo "Previous SnipTick Dev retained at $staging/previous.app." >&2
                rmdir "$lock"
                return
            fi
            open "$installed" || true
        fi
        rm -rf "$staging"
    fi
    rmdir "$lock"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

built=$(./scripts/build.sh dev)
staging=$(mktemp -d "$install_dir/.sniptick-dev.XXXXXX")
candidate="$staging/SnipTick Dev.app"
/usr/bin/ditto "$built" "$candidate"
requirement="identifier \"$bundle_id\" and anchor apple generic and certificate leaf[subject.CN] = \"Apple Development: \"*"
/usr/bin/codesign --verify --strict -R="$requirement" "$candidate"

if [[ -e "$installed" || -L "$installed" ]]; then
    if [[ ! -d "$installed" || -L "$installed" ]]; then
        echo "Expected an app bundle at $installed." >&2
        exit 1
    fi
    previous_requirement=$(/usr/bin/codesign -d -r- "$installed" 2>&1 | sed -n 's/^designated => //p')
    if [[ -z "$previous_requirement" ]] ||
        ! /usr/bin/codesign --verify --strict -R="$previous_requirement" "$candidate"; then
        echo "The build has a different signing identity from the installed SnipTick Dev." >&2
        exit 1
    fi
fi

for pid in $(dev_pids); do
    kill "$pid" 2>/dev/null || true
done
for ((attempt=0; attempt<50; attempt++)); do
    [[ -z $(dev_pids) ]] && break
    sleep 0.1
done
if [[ -n $(dev_pids) ]]; then
    echo "SnipTick Dev did not quit." >&2
    exit 1
fi

if [[ -d "$installed" ]]; then
    mv "$installed" "$staging/previous.app"
fi
mv "$candidate" "$installed"
replaced=true

if open -n "$installed" --args "$@"; then
    for ((attempt=0; attempt<50; attempt++)); do
        pids=$(dev_pids)
        if [[ -n "$pids" ]]; then
            build_commit=$(/usr/libexec/PlistBuddy -c 'Print SnipTickBuildCommit' "$installed/Contents/Info.plist" 2>/dev/null || true)
            ready=true
            printf 'Running %s (PID %s, build %s)\n' "$installed" "$pids" "${build_commit:-unknown}" >&2
            printf '%s\n' "$installed"
            exit 0
        fi
        sleep 0.1
    done
fi

echo "SnipTick Dev failed to launch from $installed." >&2
exit 1
