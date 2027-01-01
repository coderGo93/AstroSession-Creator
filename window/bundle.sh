#!/bin/sh
# Builds the macOS app: window/bundle.sh <folder> [version]
# For Intel and Apple Silicon. It is signed only locally, without an Apple account.
set -e
cd "$(dirname "$0")/.."
out=$1/AstroSession.app/Contents
version=${2:-dev}
export CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=12.0
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for arch in arm64 amd64; do
	GOOS=darwin GOARCH=$arch go build -tags "window production $EXTRA_TAGS" -trimpath -ldflags "-s -w -X main.version=$2" -o "$tmp/$arch" .
done
mkdir -p "$out/MacOS" "$out/Resources"
lipo -create -output "$out/MacOS/AstroSession" "$tmp/arm64" "$tmp/amd64"
cp window/icon.icns "$out/Resources/icon.icns"
sed "s/@VERSION@/${version#v}/" window/Info.plist > "$out/Info.plist"
codesign --force --sign - "$1/AstroSession.app"
