#Requires -Version 7.4
param([switch]$Full, [switch]$AutoClean)

$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$project = 'mops-demo-' + [guid]::NewGuid().ToString('N').Substring(0,12)
$base = @('compose','--progress','quiet','-p',$project,'-f','compose.yaml','-f','deploy/demo.yaml')
if ($Full) { $base += @('--profile','metrics','--profile','logs') }
function Invoke-DemoCompose {
    docker @base @args
}

Push-Location $PSScriptRoot
try {
    Write-Host "Demo project $project"
    Invoke-DemoCompose up -d --wait --build iot-controller rule-engine
    if ($Full) {
        Invoke-DemoCompose up -d
        Invoke-DemoCompose wait kibana-init | Out-Host
        Write-Host "Grafana  http://$(Invoke-DemoCompose port grafana 3000)/d/mops-overview/"
        Write-Host "Kibana   http://$(Invoke-DemoCompose port kibana 5601)/app/dashboards#/view/mops-flow"
    }
    foreach ($service in @('iot-controller','rule-engine')) {
        $port = if ($service -eq 'iot-controller') { 8080 } else { 8082 }
        $url = "http://$(Invoke-DemoCompose port $service $port)/readyz"
        Invoke-WebRequest $url -TimeoutSec 5 | Out-Null
        Write-Host "Ready    $url"
    }
    Write-Host "Compass  mongodb://$(Invoke-DemoCompose port mongo 27017)/mops?replicaSet=rs0&directConnection=true"
    Write-Host "RabbitMQ http://$(Invoke-DemoCompose port rabbitmq 15672)"
    Invoke-DemoCompose build data-simulator
    $summary = Invoke-DemoCompose run --rm --no-deps --use-aliases -T data-simulator -listen :8081 -devices 42 -hz 2 -samples 22 -mode demo -metrics-grace 5s 2> $null | ConvertFrom-Json
    if ($summary.Accepted -ne 924 -or $summary.Failed -ne 0) { throw 'Incomplete simulation' }
    $query = @'
const p = db.packets.findOne({deviceId:"42",sequence:10})
print(JSON.stringify({
  packetId:p?.packetId,
  packets:db.packets.countDocuments(),
  outbox:db.outbox.countDocuments(), pending:db.pending_packets.countDocuments(),
  progress:db.rule_evaluations.countDocuments({deviceId:"42",lastSequence:22}),
  instant:db.alerts.countDocuments({ruleId:"instant-a"}),
  streak:db.alerts.find({ruleId:"streak-a"}).sort({sequence:1}).toArray().map(a=>Number(a.sequence)),
  linked:p ? db.alerts.countDocuments({packetId:p.packetId}) : 0
}))
'@
    $deadline = [datetime]::UtcNow.AddSeconds(60)
    do {
        $result = Invoke-DemoCompose exec -T mongo mongosh mops --quiet --eval $query | ConvertFrom-Json
        if ($result.progress -eq 2 -and !$result.outbox -and !$result.pending) { break }
        Start-Sleep -Milliseconds 500
    } while ([datetime]::UtcNow -lt $deadline)
    $result | ConvertTo-Json
    if ($result.packets -ne 924 -or $result.progress -ne 2 -or $result.outbox -or $result.pending -or
        $result.instant -ne 21 -or ($result.streak -join ',') -ne '10,22' -or $result.linked -ne 2) {
        throw 'Unexpected delivery or rule results'
    }
    Write-Host ('Compass filter  { "packetId": "' + $result.packetId + '" }')
} finally {
    try {
        if ($AutoClean) { Invoke-DemoCompose --profile simulation down --volumes }
        else { Write-Host "Cleanup from project root: docker $($base -join ' ') --profile simulation down --volumes" }
    } finally { Pop-Location }
}
