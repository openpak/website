#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
# Run from the matching, unmodified fluxer_gateway directory.
set -eu
here=$(CDPATH='' cd "$(dirname "$0")" && pwd)
source_file=src/fluxer_gateway/presence/rpc.gleam
printf '%s  %s\n' 268264117f4de6bcddc56a282f88368fd0060c14dc16c50adf903a4ad715761a "$source_file" | sha256sum -c -
patch -p1 --fuzz=0 < "$here/idle.patch"
export ERL_COMPILER_OPTIONS=deterministic
gleam build --target erlang
sha256sum build/dev/erlang/fluxer_gateway/ebin/fluxer_gateway@presence@rpc.beam
