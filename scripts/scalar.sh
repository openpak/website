#!/bin/sh
# Install the pinned, standalone browser client outside the public static tree.
set -eu
dest=web/developer
mkdir -p "$dest"
archive="$dest/scalar.tgz"
trap 'rm -f "$archive"' EXIT
curl -fsSL https://registry.npmjs.org/@scalar/api-reference/-/api-reference-1.88.2.tgz -o "$archive"
echo "79d8c304dd6efdaa32f9498fd67b10926d0a52b2f7676f521620d9f755f81cf0  $archive" | sha256sum -c -
tar -xzOf "$archive" package/dist/browser/standalone.js > "$dest/scalar.js"
tar -xzOf "$archive" package/LICENSE > "$dest/LICENSE"
