#!/bin/sh
# overlay-go.sh <dir>: prints what goes in front of PATH for a build with
# footprint-overlay.sh's -overlay: nothing where Go itself is installed at
# go.mod's version (release CI), and "<dir>/goroot/bin:" where an older go
# fetched that version by itself. A fetched toolchain lives in the module
# cache, and go refuses an overlay of a file there ("Files beneath
# GOMODCACHE must not be replaced"). Run through a link from outside the
# cache, the same toolchain is its own GOROOT at the link's path, and takes
# it, unless a GOROOT in the environment says otherwise: unset that when
# this prints something. footprint-overlay.sh must run with the same PATH,
# since it names the file by GOROOT.
set -eu
root=$(go env GOROOT)
case "$root/" in
"$(go env GOMODCACHE)"/*) ;;
*) exit 0 ;;
esac
mkdir -p "$1"
dir=$(cd "$1" && pwd)
ln -sfn "$root" "$dir/goroot"
echo "$dir/goroot/bin:"
