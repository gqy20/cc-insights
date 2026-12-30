#!/bin/sh
# Install a verified macOS or Linux binary from the latest GitHub Release.
set -eu
fail() { printf '%s\n' "$*" >&2; exit 1; }
case $(uname -s) in
  Darwin) os=darwin ;;
  Linux) os=linux ;;
  *) fail "Supported systems: macOS and Linux" ;;
esac
case $(uname -m) in
  x86_64|amd64) arch=amd64 ;;
  arm64|aarch64) arch=arm64 ;;
  *) fail "Unsupported architecture: $(uname -m)" ;;
esac

dest=${CC_INSIGHTS_BIN_DIR:-"$HOME/.local/bin"}
target="$dest/cc-insights"
[ ! -L "$target" ] || fail "Refusing to overwrite symlink $target. Rebuild the checkout or choose CC_INSIGHTS_BIN_DIR."
[ ! -d "$target" ] || fail "$target is a directory"
tmp=$(mktemp -d "${TMPDIR:-/tmp}/cc-insights.XXXXXXXX")
stage=
cleanup() {
  if [ -n "$stage" ]; then rm -f "$stage"; fi
  rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
releases=https://github.com/gqy20/cc-insights/releases
download() {
  curl -fsSL --proto '=https' --proto-redir '=https' --retry 2 -o "$2" "$1"
}
# The release manifest lists actual filenames. Pin the second download to
# its tag so that a concurrent release cannot mix two versions.
download "$releases/latest/download/checksums.txt" "$tmp/checksums"
asset=$(awk -v platform="${os}_${arch}" '
  length($1)==64 && $1 ~ /^[0-9a-fA-F]+$/ && $2 ~ ("^cc-insights_v[0-9]+[.][0-9]+[.][0-9]+_" platform "[.]tar[.](gz|xz)$") {
    print $2
  }' "$tmp/checksums")
[ -n "$asset" ] && [ "$(printf '%s\n' "$asset" | wc -l)" -eq 1 ] || fail "Expected one release archive for $os/$arch"
version=${asset#cc-insights_}
version=${version%%_*}
download "$releases/download/$version/$asset" "$tmp/$asset"
if command -v sha256sum >/dev/null 2>&1; then
  digest=$(sha256sum "$tmp/$asset")
else
  digest=$(shasum -a 256 "$tmp/$asset")
fi
expected=$(awk -v file="$asset" '$2==file {print tolower($1)}' "$tmp/checksums")
[ "${digest%% *}" = "$expected" ] || fail "SHA-256 mismatch for $asset"
tar -xOf "$tmp/$asset" "${asset%.tar.*}/cc-insights" > "$tmp/cc-insights"
test -s "$tmp/cc-insights" || fail "Missing binary"
mkdir -p "$dest"
stage=$(mktemp "$dest/.cc-insights.XXXXXXXX")
install -m 755 "$tmp/cc-insights" "$stage"
mv "$stage" "$target"
stage=
printf 'Installed %s at %s\n' "$version" "$target"
