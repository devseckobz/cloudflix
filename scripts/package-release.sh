#!/usr/bin/env bash
# Run inside the Linux test image immediately after the gates, with their UI.
set -euo pipefail
cd "$(dirname "$0")/.."
tag=${1:?release tag required}
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]
test -s static/dist/index.html
test "$(uname -m)" = x86_64
payload=internal/mediatools/payload
for tool in ffmpeg ffprobe; do
 test "$(gzip -dc "$payload/$tool.gz" | sha256sum | cut -d' ' -f1)" = "$(cat "$payload/$tool.sha256")"
done
mkdir dist
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false \
 -ldflags "-s -w -X main.version=$tag" -o cloudflix ./cmd/cloudflix
if readelf -l cloudflix | grep INTERP; then echo 'Unexpected dynamic loader' >&2; exit 1; fi
tar -czf dist/cloudflix-linux-amd64.tar.gz cloudflix
cp tmp/cloudflix-media-sources.tar.gz dist/
cat "$payload"/{VERSIONS.txt,FFmpeg-COPYING.txt,x264-COPYING.txt,musl-COPYRIGHT.txt} > dist/cloudflix-media-notices.txt
cd dist
for file in cloudflix-{linux-amd64,media-sources}.tar.gz; do
 sha256sum "$file" > "$file.sha256"
 sha256sum -c "$file.sha256"
done
test "$(tar -tzf cloudflix-linux-amd64.tar.gz)" = cloudflix
test -s cloudflix-media-notices.txt
tar -xOzf cloudflix-media-sources.tar.gz build-media-tools.sh | cmp - ../scripts/build-media-tools.sh
for pattern in '^ffmpeg-.*\.tar\.xz$' '^x264-.*\.tar\.bz2$'; do
 tar -tzf cloudflix-media-sources.tar.gz | grep -E "$pattern"
done
# Exercise the extracted shipping executable, including its embedded Svelte UI.
work=$(mktemp -d)
tar -xzf cloudflix-linux-amd64.tar.gz -C "$work"
cmp "$work/cloudflix" ../cloudflix
cd "$work"
CLOUDFLIX_LISTEN=127.0.0.1:18776 ./cloudflix >server.log 2>&1 &
pid=$!
trap 'kill "$pid" 2>/dev/null || true; wait "$pid" || true' EXIT
for _ in {1..100}; do
 if curl -fs --max-time 2 http://127.0.0.1:18776/api/health -o health.json; then break; fi
 kill -0 "$pid" || { tail server.log; exit 1; }
 sleep .1
done
node -e "const h=require('./health.json'); if(h.status!=='ok'||h.version!==process.argv[1])process.exit(1)" "$tag"
curl -fsS --max-time 5 http://127.0.0.1:18776/ -o index.html
grep -F '/assets/' index.html
echo "Verified Cloudflix $tag for Linux amd64"
