#!/bin/sh
# Builds the packages twice, compares them, and starts the program from those
# for this system. Needs npm and Python, and downloads nothing for them.
set -eu
cd "$(dirname "$0")/.."

case $(uname -m) in
  x86_64) node=x64 wheel=x86_64 ;;
  aarch64) node=arm64 wheel=aarch64 ;;
esac
other=$(mktemp -d)
trap 'rm -rf "$other"' EXIT

go run ./release
cp -r dist "$other"
go run ./release
diff -r dist "$other/dist"

# Other commands than setup would run the copy that is installed here.
npm install --offline --ignore-scripts --prefix "$other" dist/npm/agent-mcp-for-firefox-[0-9]*.tgz dist/npm/*-linux-$node-*.tgz
"$other/node_modules/.bin/agent-mcp-for-firefox" setup -h
python3 -m venv "$other/python"
"$other/python/bin/pip" install --no-index dist/pypi/*-manylinux*_$wheel.whl
"$other/python/bin/agent-mcp-for-firefox" setup -h
tar -xzf dist/github/*-linux-$node.tar.gz -C "$other"
"$other"/agent-mcp-for-firefox-[0-9]*/agent-mcp-for-firefox setup -h
cd dist/github && sha256sum --check SHA256SUMS
