#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-or-later
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source_dir=$(realpath "${1:?pass the clean Fluxer checkout}")
export BUILD_VERSION=${2:?pass a numeric YYYY.MMDD.HHMMSS version}
export BUILD_CHANNEL=stable NODE_OPTIONS=--max-old-space-size=6144
test "$(git -C "$source_dir" rev-parse HEAD)" = a53b83280dd9b1d233504110477bef3e9e721511
cp "$here/../../../web/static/pakka.png" "$here/assets/images/pakka.png"
bash "$here/tool/fluxer-views/apply.sh" "$source_dir"
cd "$source_dir"
rustup target add wasm32-unknown-unknown
pnpm --filter './fluxer_app...' --filter '@fluxer/schema...' --filter '@fluxer/date_utils...' install --frozen-lockfile --ignore-scripts
export NODE_PATH="$source_dir/fluxer_app/node_modules"
node "$here/tool/fluxer-views/check-community.cjs" "$source_dir"
node "$here/tool/fluxer-views/check-creation.cjs" "$source_dir"
cd fluxer_app
export NODE_ENV=production
pnpm build
pnpm typecheck:only
node "$here/verify.mjs" dist "$BUILD_VERSION" --prepare
