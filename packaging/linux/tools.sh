#!/usr/bin/env bash
# Install into a temporary build directory only. Verify before extracting or running.
set -euo pipefail
dest=$1
case $(uname -m) in
  x86_64)
    cpu=x86_64
    nfpm_sha=494554fc9105c0bcea5c5e8e6cb9b4ac155ff5b22f27501c9e9e8d8803ca1c15
    runtime_sha=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d ;;
  aarch64)
    cpu=arm64
    nfpm_sha=c8fbda66464c76d0dff238ac6edbca5d818c14b333a10611f7dd9a492b7cefde
    runtime_sha=00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444 ;;
  *) exit 1 ;;
esac
mkdir -p "$dest"
cd "$dest"
get() {
  curl -fLsS --proto '=https' --proto-redir '=https' --retry 4 --max-time 180 "$1" -o "$2"
  echo "$3  $2" | sha256sum -c -
}
get "https://github.com/goreleaser/nfpm/releases/download/v2.49.2/nfpm_2.49.2_Linux_$cpu.tar.gz" nfpm.tar.gz "$nfpm_sha"
tar xzf nfpm.tar.gz nfpm
get "https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-$(uname -m)" runtime "$runtime_sha"
chmod 755 runtime
