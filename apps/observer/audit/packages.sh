#!/usr/bin/env bash
# Validate the bundled payloads without installing packages or using FUSE.
set -euo pipefail
cd "$(dirname "$0")/.."
release="$PWD/src-tauri/target/release"
debs=("$release"/bundle/deb/*.deb)
images=("$release"/bundle/appimage/*.AppImage)
[[ ${#debs[@]} == 1 && ${#images[@]} == 1 ]]
deb=${debs[0]}
image=${images[0]}
[[ -x "$release/ar-observer" && -x "$image" && -f "$deb" ]]
mkdir -p .audit
scratch=$(mktemp -d "$PWD/.audit/package-XXXXXX")
trap 'rm -rf -- "$scratch"' EXIT

# A nine-digit host UID or GID overflows the ar header fields of some CLI
# versions. Check the real package reader, even after a successful bundle.
dpkg-deb --info "$deb"
[[ $(dpkg-deb -f "$deb" Package) == autoresearcher-observer ]]
[[ $(dpkg-deb -f "$deb" Version) == 1.4.0 ]]
dpkg-deb -R "$deb" "$scratch/deb"
(
  cd "$scratch/deb"
  md5sum --check DEBIAN/md5sums
  test -x usr/bin/ar-observer
  grep -qx 'Exec=ar-observer' usr/share/applications/*.desktop
)
(
  cd "$scratch"
  "$image" --appimage-extract >/dev/null
  test -x squashfs-root/AppRun
  test -x squashfs-root/usr/bin/ar-observer
  grep -qx 'Exec=ar-observer' squashfs-root/*.desktop
)
file "$release/ar-observer" "$scratch/deb/usr/bin/ar-observer" "$scratch/squashfs-root/usr/bin/ar-observer"
sha256sum ../../bin/ar-observer "$release/ar-observer" "$deb" "$image"
