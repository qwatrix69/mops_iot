param([Parameter(Mandatory)][ValidatePattern('^mops-load-[a-f0-9]{12}$')][string]$Project)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
function Invoke-Stack {
    docker compose --progress quiet -p $Project -f compose.yaml -f tests/e2e/compose.yaml --profile logs --profile metrics --profile simulation @args
}
function Read-Logs($query) {
    Invoke-Stack exec -T elasticsearch curl -fsS localhost:9200/mops-logs-*/_search -H 'Content-Type: application/json' -d $query | ConvertFrom-Json
}
$container = Invoke-Stack ps -aq data-simulator
$state = docker inspect --format '{{json .State}}' $container | ConvertFrom-Json
if ($state.Status -ne 'exited' -or $state.ExitCode -ne 0) { throw 'Simulator incomplete' }
$from = ([datetimeoffset]$state.StartedAt).AddSeconds(-5)
# A successful HTTP receipt does not imply the queue or Logstash has drained.
# Keep the original measurement window when delivery completed on time.
$finish = [datetimeoffset]$state.FinishedAt
$deadline = $finish.AddSeconds(90)
do {
    $processed = Read-Logs '{"size":0,"track_total_hits":true,"query":{"term":{"action":"delivery.processed"}},"aggs":{"last":{"max":{"field":"@timestamp"}}}}'
    if ($processed.hits.total.value -ge 6000) { break }
    if ([datetimeoffset]::UtcNow -ge $deadline) { throw "Timed out after $($processed.hits.total.value) processed deliveries" }
    Start-Sleep 2
} while ($true)
$lastEvent = [datetimeoffset]::FromUnixTimeMilliseconds([long]$processed.aggregations.last.value)
$to = ($finish -gt $lastEvent ? $finish : $lastEvent).AddSeconds(12)
while ([datetimeoffset]::UtcNow -lt $to) { Start-Sleep 1 }
$summary = Invoke-Stack logs --no-log-prefix data-simulator | Where-Object { $_ -match '^\{"Sent":' } | ConvertFrom-Json
$grafana = 'http://' + (Invoke-Stack port grafana 3000) + '/api'
$series = & "$PSScriptRoot/check-monitoring.ps1" -RequireSimulator -Summarize -Base $grafana -From $from.ToUnixTimeMilliseconds() -To $to.ToUnixTimeMilliseconds()
$mongo = Invoke-Stack exec -T mongo mongosh mops --quiet --eval '
 const streams=db.packets.aggregate([{$group:{_id:"$deviceId",n:{$sum:1},seq:{$addToSet:"$sequence"},first:{$min:{$toDate:"$measuredAt"}},last:{$max:{$toDate:"$measuredAt"}}}}]).toArray()
 const rates=streams.map(s=>59000/(s.last-s.first))
 print(JSON.stringify({
 packets:db.packets.countDocuments(),devices:streams.length,
 complete:streams.filter(s=>Number(s.n)===60 && s.seq.length===60 && Math.min(...s.seq)===1 && Math.max(...s.seq)===60).length,
 minHz:Math.min(...rates),maxHz:Math.max(...rates),outbox:db.outbox.countDocuments(),pending:db.pending_packets.countDocuments(),
 alerts:db.alerts.countDocuments(),instant:db.alerts.countDocuments({ruleId:"instant-a"}),
 streak:db.alerts.find({ruleId:"streak-a"}).sort({sequence:1}).toArray().map(a=>Number(a.sequence))
 }))' | ConvertFrom-Json
$broker = Invoke-Stack exec -T rabbitmq rabbitmqctl -q list_queues name messages --formatter json | ConvertFrom-Json
$logs = Read-Logs '{
 "size":0,"track_total_hits":true,
 "aggs":{
   "services":{"terms":{"field":"service"}},
   "actions":{"terms":{"field":"action","size":50}},
   "levels":{"terms":{"field":"level"}},
   "rules":{"terms":{"field":"ruleId"}},
   "start":{"min":{"field":"@timestamp"}},"end":{"max":{"field":"@timestamp"}}
 }}'
# The disposable project holds exactly one run. Count actions for every ID, not just totals.
$traces = Read-Logs '{
 "size":0,"aggs":{"packets":{"terms":{"field":"packetId","size":6000},
 "aggs":{"actions":{"terms":{"field":"action","size":8}},
         "measured":{"min":{"field":"measuredAt"}},
         "published":{"filter":{"term":{"action":"outbox.published"}},"aggs":{"finish":{"max":{"field":"@timestamp"}}}},
         "processed":{"filter":{"term":{"action":"delivery.processed"}},"aggs":{"finish":{"max":{"field":"@timestamp"}}}}}}}}'
$latencies = [Collections.Generic.List[double]]::new()
$confirmations = [Collections.Generic.List[double]]::new()
$complete = 0
foreach ($packet in $traces.aggregations.packets.buckets) {
    $counts = @{}
    foreach ($b in $packet.actions.buckets) { $counts[$b.key] = $b.doc_count }
    if ($counts['telemetry.sent'] -eq 1 -and $counts['telemetry.accepted'] -eq 1 -and
        $counts['outbox.published'] -eq 1 -and $counts['delivery.processed'] -eq 1) {
        $complete++
        if ($null -ne $packet.measured.value -and $null -ne $packet.processed.finish.value) {
            $confirmations.Add($packet.published.finish.value - $packet.measured.value)
            $latencies.Add($packet.processed.finish.value - $packet.measured.value)
        }
    }
}
function Get-Distribution($values) {
    $values.Sort()
    $n = $values.Count
    if (!$n) { throw 'No latency measurements' }
    [ordered]@{
        count = $n
        min = $values[0]
        p50 = $values[[math]::Ceiling(0.50 * $n) - 1]
        p95 = $values[[math]::Ceiling(0.95 * $n) - 1]
        p99 = $values[[math]::Ceiling(0.99 * $n) - 1]
        max = $values[-1]
    }
}
$report = [ordered]@{
    from = $from.UtcDateTime.ToString('o')
    to = $to.UtcDateTime.ToString('o')
    simulator = $summary
    mongo = $mongo
    broker = $broker
    grafana = $series
    documents = $logs.hits.total.value
    completeTraces = $complete
    measurementToBrokerConfirmMs = Get-Distribution $confirmations
    measurementToProcessingMs = Get-Distribution $latencies
    logs = $logs.aggregations
}
$report | ConvertTo-Json -Depth 12
if ($summary.Accepted -ne 6000 -or $summary.Sent -ne 6000 -or $summary.Failed -or $summary.Retries -or
    $summary.Seconds -lt 59 -or $summary.Seconds -gt 61 -or
    $mongo.packets -ne 6000 -or $mongo.complete -ne 100 -or $mongo.devices -ne 100 -or
    $mongo.minHz -lt 0.98 -or $mongo.maxHz -gt 1.02 -or $mongo.outbox -or $mongo.pending -or
    $mongo.alerts -ne 60 -or $mongo.instant -ne 57 -or ($mongo.streak -join ',') -ne '10,22,44' -or
    $broker.Count -ne 2 -or ($broker | Where-Object messages -ne 0)) { throw 'Delivery or rule mismatch' }
if ($processed.hits.total.value -ne 6000 -or $complete -ne 6000 -or $latencies.Count -ne 6000 -or $latencies[0] -lt 0 -or
    $traces.aggregations.packets.sum_other_doc_count -or
    ($logs.aggregations.levels.buckets | Where-Object key -ne 'INFO') -or
    ($logs.aggregations.rules.buckets | Where-Object key -eq 'instant-a').doc_count -ne 57 -or
    ($logs.aggregations.rules.buckets | Where-Object key -eq 'streak-a').doc_count -ne 3) { throw 'Log mismatch' }
$expected = @{
    'Симулятор · подтверждено' = 6000
    'Принято новых пакетов' = 6000
    'Опубликовано в RabbitMQ' = 6000
    'Обработано доставок' = 6000
    'Мгновенные' = 57
    'За серию' = 3
    'Outbox' = 0
    'Ожидают номера' = 0
}
foreach ($key in $expected.Keys) {
    if (($series | Where-Object series -eq $key).last -ne $expected[$key]) { throw "Grafana mismatch: $key" }
}
if ($series.Count -ne 31 -or ($series | Where-Object samples -eq 0)) { throw 'Missing Grafana series' }
