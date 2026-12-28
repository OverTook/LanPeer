#!/bin/sh
# Installs or updates the lanpeer release that matches this plugin, then registers its service.
set -eu
repo=OverTook/LanPeer
root=$(cd "$(dirname "$0")/.." && pwd)
tag=v$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' "$root/.claude-plugin/plugin.json")

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case $os in darwin | linux) ;; *) echo "Unsupported OS: $os" >&2; exit 1 ;; esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) echo "Unsupported CPU: $(uname -m)" >&2; exit 1 ;;
esac
file=lanpeer-$os-$arch.tar.gz

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading $file $tag"
if ! gh release download "$tag" -R "$repo" -p "$file" -p SHA256SUMS -D "$tmp" 2>/dev/null; then
  for f in "$file" SHA256SUMS; do
    curl -fsSL -o "$tmp/$f" "https://github.com/$repo/releases/download/$tag/$f" ||
      { echo "Could not download $f from $repo $tag." >&2; exit 1; }
  done
fi
sha="shasum -a 256"
command -v sha256sum >/dev/null && sha=sha256sum
(cd "$tmp" && grep " $file\$" SHA256SUMS | $sha -c -)
tar xzf "$tmp/$file" -C "$tmp"

dir=$HOME/.local/bin
old=$(command -v lanpeer || true)
[ -z "$old" ] || dir=$(dirname "$old")
mkdir -p "$dir"
mv -f "$tmp/lanpeer" "$dir/lanpeer"
echo "Installed $dir/lanpeer"
"$dir/lanpeer" install
case ":$PATH:" in *":$dir:"*) ;; *) echo "WARNING: $dir is not on PATH, so the hooks cannot run." ;; esac
