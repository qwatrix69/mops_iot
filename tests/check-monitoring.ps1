# Read-only smoke test for the local Compose stack. Run with PowerShell 7.
param([switch]$RequireSimulator)
$ErrorActionPreference = 'Stop'
$base = 'http://127.0.0.1:3000/api'
$password = $env:MOPS_GRAFANA_PASSWORD ?? 'mops-local'
$headers = @{ Authorization = 'Basic ' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes("admin:$password")) }
$health = Invoke-RestMethod "$base/datasources/uid/mops-pg/health" -Headers $headers
if ($health.status -ne 'OK') { throw $health.message }

foreach ($uid in 'mops-overview', 'mops-reliability') {
    $dashboard = (Invoke-RestMethod "$base/dashboards/uid/$uid" -Headers $headers).dashboard
    if (!$dashboard.panels) { throw "No panels in $uid" }
    $checked = 0
    foreach ($panel in $dashboard.panels) {
        $body = @{
            from = 'now-15m'
            to = 'now'
            queries = @($panel.targets)
        } | ConvertTo-Json -Depth 15
        $data = Invoke-RestMethod "$base/ds/query" -Headers $headers -Method Post -ContentType 'application/json; charset=utf-8' -Body $body
        foreach ($target in $panel.targets) {
            $result = $data.results.($target.refId)
            if (!$result -or $result.error) { throw "$($panel.title) $($target.refId) $($result.error)" }
            $optional = $target.rawSql -match "data-simulator|target_per_second"
            if (!$optional -or $RequireSimulator) {
                if (!$result.frames -or !$result.frames[0].data.values[0].Count) {
                    throw "No samples for $($panel.title) $($target.refId)"
                }
            }
            $checked++
        }
    }
    Write-Output "$uid - $checked queries OK"
}
