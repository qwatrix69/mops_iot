#!/bin/sh
# A stopped Compose profile has no endpoint. Preserve real HTTP failures.
curl --fail --silent --max-time 1 http://data-simulator:8081/metrics
case $? in
  0|6|7|28) exit 0 ;;
  *) echo "Simulator metrics request failed" >&2; exit 1 ;;
esac
