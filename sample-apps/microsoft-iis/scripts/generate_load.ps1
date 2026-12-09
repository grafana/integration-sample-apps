# Generate the load that gives the Microsoft IIS integration's panels and alerts data
param(
    [int]$DurationSeconds = 600
)

$ErrorActionPreference = "Continue"
Import-Module WebAdministration

$failureIntervalSeconds = 40
$queueHoldSeconds = 15
$suspensionCycles = 3

$helpers = {
    function Invoke-Http {
        param([string]$Method, [string]$Url, [string]$Body = "", [switch]$UseDefaultCredentials)
        $request = [System.Net.HttpWebRequest]::Create($Url)
        $request.Method = $Method
        $request.Timeout = 10000
        $request.UseDefaultCredentials = [bool]$UseDefaultCredentials
        try {
            if ($Body) {
                $bytes = [System.Text.Encoding]::UTF8.GetBytes($Body)
                $request.ContentType = "text/xml"
                $request.ContentLength = $bytes.Length
                $stream = $request.GetRequestStream()
                $stream.Write($bytes, 0, $bytes.Length)
                $stream.Close()
            }
            $request.GetResponse().Close()
        } catch [System.Net.WebException] {
            if ($_.Exception.Response) {
                $_.Exception.Response.Close()
            }
        } catch {
        }
    }
}

$endTime = (Get-Date).AddSeconds($DurationSeconds)
$jobs = @()

Write-Host "Starting web traffic to every site..."
$jobs += Start-Job -InitializationScript $helpers -ArgumentList $endTime -ScriptBlock {
    param($EndTime)
    $i = 0
    while ((Get-Date) -lt $EndTime) {
        $i++
        foreach ($port in 8081, 8082, 8083, 8084, 8085, 8086, 8087) {
            foreach ($path in "/", "/static/site.css", "/static/logo.svg", "/cached.aspx", "/missing-$i.html", "/broken/") {
                Invoke-Http -Method GET -Url "http://localhost:$port$path"
            }
            Invoke-Http -Method HEAD -Url "http://localhost:$port/"
            Invoke-Http -Method POST -Url "http://localhost:$port/cached.aspx" -Body "<form />"
        }
        Start-Sleep -Milliseconds 500
    }
}

Write-Host "Starting WebSocket connections..."
$jobs += Start-Job -ArgumentList $endTime -ScriptBlock {
    param($EndTime)
    $none = [System.Threading.CancellationToken]::None
    while ((Get-Date) -lt $EndTime) {
        foreach ($url in "ws://localhost:8081/echo.ashx", "ws://localhost:8081/cached.aspx") {
            $socket = New-Object System.Net.WebSockets.ClientWebSocket
            try {
                $socket.ConnectAsync([Uri]$url, $none).Wait(10000) | Out-Null
                if ($socket.State -eq [System.Net.WebSockets.WebSocketState]::Open) {
                    $message = [System.Text.Encoding]::UTF8.GetBytes("hello")
                    $buffer = New-Object byte[] 1024
                    for ($m = 1; $m -le 3; $m++) {
                        $socket.SendAsync((New-Object System.ArraySegment[byte] -ArgumentList @(, $message)), [System.Net.WebSockets.WebSocketMessageType]::Text, $true, $none).Wait(5000) | Out-Null
                        $socket.ReceiveAsync((New-Object System.ArraySegment[byte] -ArgumentList @(, $buffer)), $none).Wait(5000) | Out-Null
                    }
                    $socket.CloseAsync([System.Net.WebSockets.WebSocketCloseStatus]::NormalClosure, "", $none).Wait(5000) | Out-Null
                }
            } catch {
            } finally {
                $socket.Dispose()
            }
        }
        Start-Sleep -Seconds 2
    }
}

Write-Host "Starting WebDAV uploads and locked-file writes..."
$jobs += Start-Job -InitializationScript $helpers -ArgumentList $endTime -ScriptBlock {
    param($EndTime)
    $dav = "http://localhost:8081/dav"
    $lockBody = '<?xml version="1.0" encoding="utf-8"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>sample-app</D:owner></D:lockinfo>'
    Invoke-Http -Method PUT -Url "$dav/locked.txt" -Body "locked" -UseDefaultCredentials
    Invoke-Http -Method LOCK -Url "$dav/locked.txt" -Body $lockBody -UseDefaultCredentials
    $i = 0
    while ((Get-Date) -lt $EndTime) {
        $i++
        Invoke-Http -Method PUT -Url "$dav/upload-$($i % 20).txt" -Body "upload $i" -UseDefaultCredentials
        Invoke-Http -Method PUT -Url "$dav/locked.txt" -Body "write $i" -UseDefaultCredentials
        Start-Sleep -Seconds 1
    }
}

Write-Host "Filling pool-queue's request queue every $failureIntervalSeconds seconds..."
$jobs += Start-Job -ArgumentList $endTime, $failureIntervalSeconds, $queueHoldSeconds -ScriptBlock {
    param($EndTime, $IntervalSeconds, $HoldSeconds)
    Import-Module WebAdministration
    [System.Net.ServicePointManager]::DefaultConnectionLimit = 100
    $none = [System.Threading.CancellationToken]::None
    while ((Get-Date) -lt $EndTime) {
        # The open WebSocket keeps the old worker from shutting down, so no worker takes
        # requests from the queue until the socket closes.
        $socket = New-Object System.Net.WebSockets.ClientWebSocket
        try {
            $socket.ConnectAsync([Uri]"ws://localhost:8087/echo.ashx", $none).Wait(10000) | Out-Null
        } catch {
        }
        Restart-WebAppPool -Name "pool-queue" -ErrorAction SilentlyContinue
        $requests = 1..60 | ForEach-Object {
            $request = [System.Net.HttpWebRequest]::Create("http://localhost:8087/")
            $request.Timeout = 60000
            $request.KeepAlive = $false
            $request.GetResponseAsync()
        }
        Start-Sleep -Seconds $HoldSeconds
        try {
            $socket.CloseAsync([System.Net.WebSockets.WebSocketCloseStatus]::NormalClosure, "", $none).Wait(5000) | Out-Null
        } catch {
        } finally {
            $socket.Dispose()
        }
        foreach ($response in $requests) {
            try {
                $response.Wait(60000) | Out-Null
                $response.Result.Close()
            } catch {
            }
        }
        Start-Sleep -Seconds ($IntervalSeconds - $HoldSeconds)
    }
}

Add-Type -Namespace SampleApp -Name Native -MemberDefinition '[DllImport("ntdll.dll")] public static extern int NtSuspendProcess(IntPtr processHandle);'
. $helpers

function Get-PoolWorker([string]$pool) {
    Get-CimInstance Win32_Process -Filter "Name='w3wp.exe'" |
        Where-Object { $_.CommandLine -match "-ap `"$pool`"" } |
        ForEach-Object { Get-Process -Id $_.ProcessId -ErrorAction SilentlyContinue }
}

Write-Host "Causing worker process failures every $failureIntervalSeconds seconds..."
$cycle = 0
while ((Get-Date) -lt $endTime) {
    $cycle++
    Invoke-Http -Method GET -Url "http://localhost:8082/"
    Get-PoolWorker "pool-crash" | Stop-Process -Force -ErrorAction SilentlyContinue

    # A suspended worker can stall IIS's W3SVC counter refresh, and the exporter then returns
    # no worker metrics for that read. The metrics test checks each metric's latest read.
    # Suspending only in the first cycles keeps a stalled read from being the latest when the
    # test runs.
    if ($cycle -le $suspensionCycles) {
        Invoke-Http -Method GET -Url "http://localhost:8083/"
        Get-PoolWorker "pool-hang" | ForEach-Object { [SampleApp.Native]::NtSuspendProcess($_.Handle) | Out-Null }

        Invoke-Http -Method GET -Url "http://localhost:8084/"
        Get-PoolWorker "pool-stuck" | ForEach-Object { [SampleApp.Native]::NtSuspendProcess($_.Handle) | Out-Null }
        Restart-WebAppPool -Name "pool-stuck" -ErrorAction SilentlyContinue
    }

    if ((Get-WebAppPoolState -Name "pool-badid").Value -ne "Started") {
        Start-WebAppPool -Name "pool-badid" -ErrorAction SilentlyContinue
    }
    Invoke-Http -Method GET -Url "http://localhost:8085/"

    Start-Sleep -Seconds $failureIntervalSeconds
}

$jobs | Stop-Job -PassThru | Remove-Job
Write-Host "Load generation completed."
