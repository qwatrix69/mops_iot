# Read-only smoke test for the local Compose stack. Run with PowerShell 7.
param(
    [switch]$RequireSimulator,
    [switch]$Summarize,
    [ValidatePattern('^http://127\.0\.0\.1:[0-9]+/api$')]
    [string]$Base = 'http://127.0.0.1:3000/api',
    [string]$From = 'now-15m',
    [string]$To = 'now'
)
$ErrorActionPreference = 'Stop'
$password = $env:MOPS_GRAFANA_PASSWORD ?? 'mops-local'
$headers = @{ Authorization = 'Basic ' + [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes("admin:$password")) }
$health = Invoke-RestMethod -NoProxy "$base/datasources/uid/mops-pg/health" -Headers $headers
if ($health.status -ne 'OK') { throw $health.message }

foreach ($uid in 'mops-overview', 'mops-reliability') {
    $dashboard = (Invoke-RestMethod -NoProxy "$base/dashboards/uid/$uid" -Headers $headers).dashboard
    if (!$dashboard.panels) { throw "No panels in $uid" }
    $checked = 0
    foreach ($panel in $dashboard.panels) {
        $body = @{
            from = $From
            to = $To
            queries = @($panel.targets)
        } | ConvertTo-Json -Depth 15
        $data = Invoke-RestMethod -NoProxy "$base/ds/query" -Headers $headers -Method Post -ContentType 'application/json; charset=utf-8' -Body $body
        foreach ($target in $panel.targets) {
            $result = $data.results.($target.refId)
            if (!$result -or $result.error) { throw "$($panel.title) $($target.refId) $($result.error)" }
            $optional = $target.rawSql -match "data-simulator|target_per_second"
            if (!$optional -or $RequireSimulator) {
                if (!$result.frames -or !$result.frames[0].data.values[0].Count) {
                    throw "No samples for $($panel.title) $($target.refId)"
                }
            }
            if ($Summarize) {
                foreach ($frame in $result.frames) {
                    for ($i = 1; $i -lt $frame.data.values.Count; $i++) {
                        $series = @($frame.data.values[$i] | Where-Object { $null -ne $_ })
                        $stats = $series | Measure-Object -Minimum -Maximum -Average
                        [pscustomobject]@{
                            dashboard = $uid
                            panel = $panel.title
                            series = $frame.schema.fields[$i].name
                            samples = $series.Count
                            min = $stats.Minimum
                            mean = $stats.Average
                            max = $stats.Maximum
                            last = $series[-1]
                        }
                    }
                }
            }
            $checked++
        }
    }
    if (!$Summarize) { Write-Output "$uid - $checked queries OK" }
}
