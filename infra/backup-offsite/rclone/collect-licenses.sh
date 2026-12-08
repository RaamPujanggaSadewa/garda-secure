#!/bin/sh
# Build step: copy the licence files of every Go module linked into this rclone
# build to $1 and list the modules in $1/modules.txt. Fails when a module has no
# licence file, or one under the GPL, LGPL or AGPL (D-107).
set -eu
out=$1
mkdir -p "$out"
list=$(mktemp)
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' . > "$list"
sort -u -o "$list" "$list"
[ -s "$list" ] || { echo "no modules listed" >&2; exit 1; }
while read -r path version dir; do
  files=$(cd "$dir" && find . -type f \( -iname 'licen[cs]e*' -o -iname 'copying*' -o -iname 'notice*' -o -iname 'copyright*' \) ! -name '*.go')
  [ -n "$files" ] || { echo "no licence file in $path $version" >&2; exit 1; }
  echo "$files" | while read -r f; do
    # Upper-case headline only: the MPL text merely mentions the GNU licences.
    if grep -qE 'GNU (LESSER |AFFERO )?GENERAL PUBLIC LICENSE' "$dir/$f"; then
      echo "GNU licence in $path $version ($f): decide before shipping it" >&2; exit 1
    fi
    mkdir -p "$out/$path/$(dirname "$f")"
    cp "$dir/$f" "$out/$path/$f"
  done
  echo "$path $version" >> "$out/modules.txt"
done < "$list"
rm "$list"
