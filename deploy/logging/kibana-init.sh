#!/bin/sh
set -eu
api=http://kibana:5601/api/data_views
request() {
  curl --fail-with-body --silent --show-error --retry 5 --retry-delay 3 \
    -H 'kbn-xsrf: mops' -H 'Content-Type: application/json' "$@"
}
request "$api/data_view" -d '{"override":true,"data_view":{"id":"mops-logs","title":"mops-logs-*","name":"МОПС · Журналы сервисов","timeFieldName":"@timestamp","allowNoIndex":true}}' >/dev/null
request "$api/default" -d '{"data_view_id":"mops-logs","force":true}'

exec /usr/share/kibana/node/glibc-217/bin/node /config/dashboards.mjs
