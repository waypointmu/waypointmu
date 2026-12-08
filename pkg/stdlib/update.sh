#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
# Refresh the built-in cairn from the library's two repositories, at a commit of each (not the
# working tree). Usage: pkg/stdlib/update.sh [cairn-lua] [cairn-js] [lua-ref] [js-ref]
set -eu
here=$(cd "$(dirname "$0")" && pwd)
lua=${1:-"$here/../../../cairn-lua"}
js=${2:-"$here/../../../cairn-js"}
luaref=$(git -C "$lua" rev-parse "${3:-main}")
jsref=$(git -C "$js" rev-parse "${4:-main}")
out="$here/cairn"
rm -rf "$out"
mkdir -p "$out/lua/host" "$out/js"
for f in $(git -C "$lua" ls-tree --name-only "$luaref" src/); do
	git -C "$lua" show "$luaref:$f" >"$out/lua/${f#src/}"
done
git -C "$lua" show "$luaref:hosts/cairn.wpmu.lua" >"$out/lua/host/wpmu.lua"
git -C "$lua" show "$luaref:LICENCE" >"$out/LICENCE"
git -C "$js" show "$jsref:dist/cairn.wpmu.js" >"$out/js/cairn.js"
luaver=$(sed -n 's/^M\.VERSION = "\(.*\)"$/\1/p' "$out/lua/scope.lua")
jsver=$(git -C "$js" show "$jsref:manifest.json" | sed -n 's/.*"version": *"\([^"]*\)".*/\1/p')
[ -n "$luaver" ] && [ -n "$jsver" ]
cat >"$out/source.json" <<JSON
{
  "lua": { "repository": "cairn-lua", "commit": "$luaref", "version": "$luaver" },
  "js": { "repository": "cairn-js", "commit": "$jsref", "version": "$jsver" }
}
JSON
echo "cairn-lua $luaver ($luaref), cairn-js $jsver ($jsref)"
