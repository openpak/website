#!/usr/bin/env bash
# Apply only to a disposable Fluxer checkout or exported source tree.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cd "${1:?Pass the Fluxer source directory}"
target=fluxer_app/src/features/openpak
test -d fluxer_app/src/features && test ! -e "$target" || exit 1
# Context uses git diff --output-indicator-context='|' so blank lines survive whitespace cleanup.
sed 's/^|/ /' "$here/upstream.patch" "$here/community.patch" "$here/tray.patch" "$here/account.patch" "$here/avatar.patch" | git apply --check --whitespace=error -
sed 's/^|/ /' "$here/upstream.patch" "$here/community.patch" "$here/tray.patch" "$here/account.patch" "$here/avatar.patch" | git apply --whitespace=error -
mkdir "$target"
cp "$here/instance.ts" fluxer_common/js/fluxer-instance-bootstrap/src/OpenPakInstance.ts
cp "$here"/{avatar.ts,Lobbies.tsx,AccountSecurity.tsx,Welcome.tsx,community.ts,guides.ts,BoardView.tsx,Views.tsx,Views.module.css,instance.ts,boards.ts} "$target/"
cp "$here/../../assets/images/pakka.png" fluxer_app/src/media/images/openpak-pakka.png
python3 "$here/brand.py" "$PWD"
