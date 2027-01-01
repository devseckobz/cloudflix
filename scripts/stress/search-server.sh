#!/bin/bash
set -eu
if [ "$1" = automatic ] && [ "$(id -u)" = 0 ]; then
 # Model an existing trusted helper in a disposable container.
 test -f /.dockerenv && test ! -e /var/lib/cloudflix || exit 1
 install -d /etc/systemd/system /usr/local/libexec/cloudflix /var/lib/cloudflix-prowlarr
 install -d -o tester -g tester -m 0700 /var/lib/cloudflix
 touch /etc/systemd/system/cloudflix-prowlarr.path /usr/local/libexec/cloudflix/prowlarr-worker.sh
 printf '%s\n' "$FIXTURE_KEY" > /var/lib/cloudflix-prowlarr/api-key
 chgrp tester /var/lib/cloudflix-prowlarr/api-key
 chmod 0640 /var/lib/cloudflix-prowlarr/api-key
 (
  until [ -f /var/lib/cloudflix/prowlarr.request ]; do sleep .2; done
  grep -qx enable /var/lib/cloudflix/prowlarr.request
  printf '{"enabled":true,"state":"success","version":"3.2.1.5871"}' > /var/lib/cloudflix-prowlarr/status.json
  rm /var/lib/cloudflix/prowlarr.request
 ) &
 exec runuser -u tester -- bash /stress/search-server.sh automatic
fi
export CLOUDFLIX_TORZNAB_URL=http://127.0.0.1:8914/native/api
export CLOUDFLIX_SEARCH_PROVIDERS='[{"id":"extra","kind":"indexer","name":"Extra","url":"http://127.0.0.1:8914/extra/api"}]'
if [ "$1" != native ]; then
 mkdir -p /tmp/worker
 tar -xzf /fixture/prowlarr.tar.gz -C /tmp/worker
 port=19697
 if [ "$1" = hybrid ]; then
  port=19696
  export CLOUDFLIX_PROWLARR_URL=http://127.0.0.1:19696
  export CLOUDFLIX_PROWLARR_KEY="$FIXTURE_KEY"
 fi
 DOTNET_PROCESSOR_COUNT=2 DOTNET_GCHeapHardLimit=0x10000000 \
 PROWLARR__SERVER__BINDADDRESS=127.0.0.1 PROWLARR__SERVER__PORT="$port" \
 PROWLARR__AUTH__APIKEY="$FIXTURE_KEY" PROWLARR__AUTH__REQUIRED=Enabled \
 PROWLARR__LOG__ANALYTICSENABLED=false PROWLARR__UPDATE__AUTOMATICALLY=false \
 /tmp/worker/Prowlarr/Prowlarr -nobrowser -data=/tmp/profile >/tmp/prowlarr.log 2>&1 &
fi
if [ "$1" = automatic ]; then
 export AUTOMATIC_FIXTURE=1
fi
exec python3 /stress/server.py hybrid
