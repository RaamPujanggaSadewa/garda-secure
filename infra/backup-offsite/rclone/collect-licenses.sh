#!/bin/sh
# Build step: for every Go module linked into the binary $1 (as recorded in the
# binary itself), copy its licence and notice files to $2 and list it in
# $2/modules.txt. Fails when a module has no such file, or one is headed as a
# GPL, LGPL or AGPL text (D-107). It does not detect a licence only named.
set -eu
bin=$1
# Source is only downloaded, never built: let go fetch a newer toolchain if a
# module asks for one.
export GOTOOLCHAIN="${COLLECT_GOTOOLCHAIN:-auto}"
mkdir -p "$2"
out=$(cd "$2" && pwd)
work=$(mktemp -d)
cd "$work" # outside any module: nothing rewrites a go.mod
go version -m "$bin" > info
# A "=>" line replaces the "dep" line before it.
awk '$1 == "dep" { if (p != "") print p, v; p = $2; v = $3 }
     $1 == "=>"  { p = $2; v = $3 }
     END         { if (p != "") print p, v }' info | sort -u > list
[ -s list ] || { echo "no modules recorded in $bin" >&2; exit 1; }
while read -r path version; do
  json=$(go mod download -json "$path@$version") || { echo "$json" >&2; exit 1; }
  dir=$(echo "$json" | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",*$/\1/p')
  [ -d "$dir" ] || { echo "no source for $path $version" >&2; exit 1; }
  files=$(cd "$dir" && find . -type f \( -iname 'licen[cs]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'copyright*' \) ! -name '*.go')
  [ -n "$files" ] || { echo "no licence file in $path $version" >&2; exit 1; }
  echo "$files" | while read -r f; do
    # Upper-case headline only: the MPL text merely mentions the GNU licences.
    if grep -qE 'GNU (LESSER |LIBRARY |AFFERO )?GENERAL PUBLIC LICENSE' "$dir/$f"; then
      echo "GNU licence in $path $version ($f): decide before shipping it" >&2; exit 1
    fi
    mkdir -p "$out/$path/$(dirname "$f")"
    cp "$dir/$f" "$out/$path/$f"
  done
  echo "$path $version" >> "$out/modules.txt"
done < list
rm -rf "$work"
