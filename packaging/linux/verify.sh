#!/usr/bin/env bash
# Compare extracted payloads, including the nested Debian and opkg archives.
set -euo pipefail
binary=$1
prefix=$2/golter-linux-$3
version=$4
for ext in deb ipk; do
  bsdtar -xOf "$prefix.$ext" '*data.tar.gz' | bsdtar -xOf - usr/bin/golter | cmp "$binary" -
done
for ext in rpm apk pkg.tar.zst; do
  bsdtar -xOf "$prefix.$ext" usr/bin/golter | cmp "$binary" -
done
bsdtar -xOf "$prefix.tar.gz" golter | cmp "$binary" -
bsdtar -xOf "$2/golter-$version-$(uname -m)-1.txz" usr/bin/golter | cmp "$binary" -
grep -Fq "$(sha256sum "$binary" | cut -d' ' -f1)" "$prefix.nix"
echo "Verified native packages, archives and Nix digest for $3"
