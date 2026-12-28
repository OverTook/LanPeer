#!/bin/sh
# Prints the license of Go and of every module linked into the released programs.
set -eu
echo "lanpeer includes the following third-party software."
show() {
  printf '\n%s\n%s\n\n' "================================================================" "$1"
  cat "$2"
}
show "Go standard library ($(go env GOVERSION))" "$(go env GOROOT)/LICENSE"
for os in windows darwin linux; do
  GOOS=$os go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .
done | sort -u | while read -r path version dir; do
  for f in "$dir/LICENSE" "$dir/COPYING" ""; do
    [ -z "$f" ] && { echo "No license file for $path" >&2; exit 1; }
    [ -f "$f" ] && break
  done
  show "$path $version" "$f"
done
