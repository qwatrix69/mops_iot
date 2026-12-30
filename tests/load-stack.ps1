param([switch]$Keep)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$project = 'mops-load-' + [guid]::NewGuid().ToString('N').Substring(0,12)
function Invoke-Stack {
    docker compose --progress quiet -p $project -f compose.yaml -f tests/e2e/compose.yaml --profile logs --profile metrics @args
}

Push-Location "$PSScriptRoot/.."
try {
    Write-Host "Project $project"
    Invoke-Stack up -d --build
    Invoke-Stack wait kibana-init | Out-Host
    Invoke-Stack build data-simulator
    $grafana = 'http://' + (Invoke-Stack port grafana 3000)
    $kibana = 'http://' + (Invoke-Stack port kibana 5601)
    Write-Host "Grafana $grafana Kibana $kibana"
    Invoke-Stack exec -T iot-controller /probe 8080/readyz
    Invoke-Stack exec -T rule-engine /probe 8082/readyz
    Invoke-Stack up -d --no-deps data-simulator
    Invoke-Stack wait data-simulator | Out-Host
    & "$PSScriptRoot/measure-stack.ps1" -Project $project
} finally {
    if (!$Keep) { Invoke-Stack --profile simulation down --volumes --timeout 10 }
    Pop-Location
}
