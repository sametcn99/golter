#!/usr/bin/env bash
# Run before tests write anything. Never hide dirty builds by disabling VCS stamping.
set -euo pipefail
binary=$1
test "$(git rev-parse HEAD)" = "$GITHUB_SHA"
status=$(git status --porcelain --untracked-files=all)
if [[ -n "$status" ]]; then
  echo "Refusing to build a release from a modified checkout" >&2
  echo "$status" >&2
  exit 1
fi
export CGO_ENABLED=1
flags=(-buildvcs=true)
ldflags="-s -w -X github.com/sametcn99/golter/internal/version.Current=$VERSION"
if [[ $GOOS == linux ]]; then
  export CC=musl-gcc
  flags+=(-tags netgo,osusergo)
  ldflags+=" -linkmode external -extldflags=-static"
fi
go build "${flags[@]}" -ldflags="$ldflags" -o "$binary" .
info=$(go version -m "$binary" | tr -d '\r')
for field in vcs=git vcs.revision="$GITHUB_SHA" vcs.modified=false GOOS="$GOOS" GOARCH="$GOARCH"; do
  grep -Fx $'\tbuild\t'"$field" <<<"$info"
done
test "$("$binary" --version | tr -d '\r')" = "golter $VERSION"
