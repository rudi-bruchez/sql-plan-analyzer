#!/usr/bin/env bash
# release.sh builds the release binaries of sql-plan-analyzer for the five
# targets of the specification (section 6), without CGO, into dist-release/,
# and writes their SHA-256 checksums to dist-release/SHA256SUMS.
#
#   scripts/release.sh <version>        for example scripts/release.sh 1.0.0
#
# The front end is not rebuilt: the committed build in internal/server/dist is
# what the binaries embed, so a release needs Go only.
set -euo pipefail

if [ $# -ne 1 ] || [ -z "$1" ]; then
	echo "usage: scripts/release.sh <version>" >&2
	exit 2
fi
version=$1

cd "$(dirname "$0")/.."
out=dist-release
rm -rf "$out"
mkdir -p "$out"

# target name, GOOS, GOARCH
targets=(
	"linux_x64 linux amd64"
	"linux_arm64 linux arm64"
	"osx_x64 darwin amd64"
	"osx_arm64 darwin arm64"
	"win_x64 windows amd64"
)

for t in "${targets[@]}"; do
	read -r name goos goarch <<<"$t"
	bin="sql-plan-analyzer_${version}_${name}"
	if [ "$goos" = windows ]; then
		bin="$bin.exe"
	fi
	echo "building $bin"
	CGO_ENABLED=0 GOOS=$goos GOARCH=$goarch go build -trimpath \
		-ldflags "-s -w -X main.version=$version" \
		-o "$out/$bin" ./cmd/sql-plan-analyzer
done

# sha256sum on Linux; macOS has shasum instead, with the same output format.
if command -v sha256sum >/dev/null 2>&1; then
	sum=(sha256sum)
else
	sum=(shasum -a 256)
fi
(cd "$out" && "${sum[@]}" sql-plan-analyzer_* >SHA256SUMS)
echo "checksums written to $out/SHA256SUMS"
