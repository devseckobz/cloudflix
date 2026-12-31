#!/bin/bash
set -eu
export CLOUDFLIX_TORZNAB_URL=http://127.0.0.1:8914/native/api
export CLOUDFLIX_SEARCH_PROVIDERS='[{"id":"extra","kind":"indexer","name":"Extra","url":"http://127.0.0.1:8914/extra/api"}]'
if [ "$1" = hybrid ]; then
 mkdir -p /tmp/worker
 tar -xzf /fixture/prowlarr.tar.gz -C /tmp/worker
 export CLOUDFLIX_PROWLARR_URL=http://127.0.0.1:19696
 export CLOUDFLIX_PROWLARR_KEY="$FIXTURE_KEY"
 DOTNET_PROCESSOR_COUNT=2 DOTNET_GCHeapHardLimit=0x10000000 \
 PROWLARR__SERVER__BINDADDRESS=127.0.0.1 PROWLARR__SERVER__PORT=19696 \
 PROWLARR__AUTH__APIKEY="$FIXTURE_KEY" PROWLARR__AUTH__REQUIRED=Enabled \
 PROWLARR__LOG__ANALYTICSENABLED=false PROWLARR__UPDATE__AUTOMATICALLY=false \
 /tmp/worker/Prowlarr/Prowlarr -nobrowser -data=/tmp/profile >/tmp/prowlarr.log 2>&1 &
fi
exec python3 /stress/server.py hybrid
