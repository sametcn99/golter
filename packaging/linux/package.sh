#!/usr/bin/env bash
# Usage: package.sh GOARCH VERSION BINARY OUTPUT_DIRECTORY TOOL_DIRECTORY
set -euo pipefail
export ARCH=$1 VERSION=$2 BINARY
BINARY=$(realpath "$3")
mkdir -p "$4"
out=$(realpath "$4")
tools=$(realpath "$5")
prefix="$out/golter-linux-$ARCH"
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
case "$ARCH/$(uname -m)" in
  amd64/x86_64|arm64/aarch64) ;;
  *) echo "Build on a native Linux runner" >&2; exit 1 ;;
esac
test "$("$BINARY" --version)" = "golter $VERSION"
if readelf -lW "$BINARY" | grep 'INTERP'; then
  echo "Linux release requires a statically linked binary" >&2
  exit 1
fi
envsubst < packaging/linux/nfpm.yaml > "$root/nfpm.yaml"
for format in deb rpm apk archlinux ipk; do
  ext=$format
  if [[ $format == archlinux ]]; then ext=pkg.tar.zst; fi
  "$tools/nfpm" package --config "$root/nfpm.yaml" --packager "$format" --target "$prefix.$ext"
done

# A portable archive and a Slackware pkgtools package.
install -Dm755 "$BINARY" "$root/portable/golter"
install -m644 README.md LICENSE "$root/portable/"
tar -C "$root/portable" --owner=0 --group=0 -czf "$prefix.tar.gz" golter LICENSE README.md
slack="$root/slack"
install -Dm755 "$BINARY" "$slack/usr/bin/golter"
install -Dm644 LICENSE "$slack/usr/doc/golter-$VERSION/LICENSE"
mkdir -p "$slack/install"
printf '%s\n' 'golter: golter (terminal file converter)' 'golter:' 'golter: https://github.com/sametcn99/golter' > "$slack/install/slack-desc"
for i in {1..8}; do echo 'golter:' >> "$slack/install/slack-desc"; done
XZ_OPT=-T1 tar -C "$slack" --owner=0 --group=0 -cJf "$out/golter-$VERSION-$(uname -m)-1.txz" usr install

# Type 2 AppImage. The runtime starts at byte 0, the payload at its ELF end.
app="$root/AppDir"
install -Dm755 "$BINARY" "$app/usr/bin/golter"
install -Dm644 LICENSE "$app/usr/share/licenses/golter/LICENSE"
install -m644 packaging/linux/golter.{desktop,svg} "$app/"
ln -s usr/bin/golter "$app/AppRun"
ln -s golter.svg "$app/.DirIcon"
mksquashfs "$app" "$root/image" -all-root -noappend -no-progress -processors 1 -comp gzip
cat "$tools/runtime" "$root/image" > "$prefix.AppImage"
chmod 755 "$prefix.AppImage"
test "$("$prefix.AppImage" --appimage-extract-and-run --version)" = "golter $VERSION"
(cd "$root" && "$prefix.AppImage" --appimage-extract >/dev/null)
cmp "$BINARY" "$root/squashfs-root/usr/bin/golter"

# A strict, locally installable Snap. The static CLI requires no base libraries.
snap="$root/snap"
install -Dm755 "$BINARY" "$snap/bin/golter"
install -m644 LICENSE "$snap/"
mkdir -p "$snap/meta"
cat > "$snap/meta/snap.yaml" <<EOF
name: golter
version: '$VERSION'
summary: Terminal file converter
description: Convert files interactively in the terminal.
license: GPL-3.0-only
architectures: [$ARCH]
base: bare
grade: stable
confinement: strict
apps:
  golter:
    command: bin/golter
    plugs: [home, removable-media, network]
EOF
mksquashfs "$snap" "$prefix.snap" -all-root -noappend -no-progress -processors 1 -comp xz
unsquashfs -processors 1 -no-progress -d "$root/snap-out" "$prefix.snap"
cmp "$BINARY" "$root/snap-out/bin/golter"

# Flatpak bundle, built without an SDK since the application is already static.
id=io.github.sametcn99.Golter
flat="$root/flat"
install -Dm755 "$BINARY" "$flat/files/bin/golter"
install -Dm644 LICENSE "$flat/files/share/licenses/golter/LICENSE"
mkdir -p "$flat/files/share/applications" "$flat/export"
cat > "$flat/metadata" <<EOF
[Application]
name=$id
runtime=org.freedesktop.Platform/$(uname -m)/26.08
command=golter
[Context]
shared=network;
filesystems=home;
EOF
flatpak build-export "$root/repo" "$flat" stable
flatpak build-bundle "$root/repo" "$prefix.flatpak" "$id" stable --runtime-repo=https://dl.flathub.org/repo/flathub.flatpakrepo
ostree init --repo="$root/check" --mode=archive-z2
flatpak build-import-bundle "$root/check" "$prefix.flatpak"
ostree --repo="$root/check" cat "app/$id/$(uname -m)/stable" /files/bin/golter | cmp "$BINARY" -

# A Nix expression tied to this exact release and payload.
cat > "$prefix.nix" <<EOF
{ pkgs ? import <nixpkgs> {} }:
assert pkgs.stdenv.hostPlatform.system == "$(uname -m)-linux";
pkgs.stdenvNoCC.mkDerivation {
  pname = "golter";
  version = "$VERSION";
  src = pkgs.fetchurl {
    url = "https://github.com/sametcn99/golter/releases/download/v$VERSION/golter-linux-$ARCH";
    sha256 = "$(sha256sum "$BINARY" | cut -d' ' -f1)";
  };
  dontUnpack = true;
  dontStrip = true;
  installPhase = "install -Dm755 \$src \$out/bin/golter";
}
EOF
