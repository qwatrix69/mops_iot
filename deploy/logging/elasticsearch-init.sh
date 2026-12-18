#!/bin/sh
set -eu

es=http://elasticsearch:9200
request() {
  curl --fail-with-body --silent --show-error --retry 3 --connect-timeout 5 --max-time 30 \
    -H 'Content-Type: application/json' "$@"
}

request -X PUT "$es/_ilm/policy/mops-logs" --data-binary @/config/ilm.json
request -X PUT "$es/_index_template/mops-logs" --data-binary @/config/template.json

# Templates apply only to new indices. Preserve any policy already assigned.
indices=$(request "$es/_cat/indices/mops-logs-*?h=index&format=txt")
for index in $indices; do
  case "$index" in
    mops-logs-20[0-9][0-9].[01][0-9].[0-3][0-9]) ;;
    *) continue ;;
  esac
  settings=$(request "$es/$index/_settings/index.lifecycle.name?flat_settings=true")
  case "$settings" in
    *'"index.lifecycle.name"'*) continue ;;
  esac
  printf '\nEnabling ILM for %s\n' "$index"
  request -X PUT "$es/$index/_settings" -d '{"index.lifecycle.name":"mops-logs"}'
done
