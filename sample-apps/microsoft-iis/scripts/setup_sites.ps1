# Create the sample app's application pools and sites
param(
    [string]$ContentRoot = "C:\inetpub\sample-app"
)

$ErrorActionPreference = "Stop"
Import-Module WebAdministration

$siteSource = Join-Path $PSScriptRoot "..\site"

# Each site has its own application pool, so each pool's metrics come from one kind of load.
$sites = @(
    @{ Name = "web-main";  Id = 2; Port = 8081; Pool = "pool-main" },
    @{ Name = "web-crash"; Id = 3; Port = 8082; Pool = "pool-crash" },
    @{ Name = "web-hang";  Id = 4; Port = 8083; Pool = "pool-hang" },
    @{ Name = "web-stuck"; Id = 5; Port = 8084; Pool = "pool-stuck" },
    @{ Name = "web-badid"; Id = 6; Port = 8085; Pool = "pool-badid" },
    @{ Name = "web-stopped"; Id = 7; Port = 8086; Pool = "pool-stopped" },
    @{ Name = "web-queue"; Id = 8; Port = 8087; Pool = "pool-queue" }
)

foreach ($site in $sites) {
    $path = Join-Path $ContentRoot $site.Name
    Write-Host "Creating site $($site.Name) on port $($site.Port) in $path..."
    New-Item -ItemType Directory -Path $path -Force | Out-Null
    Copy-Item -Path (Join-Path $siteSource "*") -Destination $path -Recurse -Force

    if (-not (Test-Path "IIS:\AppPools\$($site.Pool)")) {
        New-WebAppPool -Name $site.Pool | Out-Null
    }
    if (-not (Get-Website -Name $site.Name)) {
        New-Website -Name $site.Name -Id $site.Id -Port $site.Port -PhysicalPath $path -ApplicationPool $site.Pool | Out-Null
    }
}

# The load kills pool-crash's worker every 40 seconds, which gives the "Total worker process
# failures" panel data. Rapid-fail protection is off so that IIS keeps starting new workers.
Set-ItemProperty "IIS:\AppPools\pool-crash" -Name failure.rapidFailProtection -Value $false

# The load suspends pool-hang's worker, which gives the "Worker process ping failures" panel
# data. Short ping times make WAS count the failure within seconds.
Set-ItemProperty "IIS:\AppPools\pool-hang" -Name processModel.pingInterval -Value "00:00:05"
Set-ItemProperty "IIS:\AppPools\pool-hang" -Name processModel.pingResponseTime -Value "00:00:05"

# The load suspends pool-stuck's worker and recycles the pool, which gives the "Worker process
# shutdown failures" panel data. With pinging off, WAS counts a shutdown failure, not a ping failure.
Set-ItemProperty "IIS:\AppPools\pool-stuck" -Name processModel.pingingEnabled -Value $false
Set-ItemProperty "IIS:\AppPools\pool-stuck" -Name processModel.shutdownTimeLimit -Value "00:00:05"

# pool-badid runs as a user that doesn't exist, so WAS disables the pool on its first request.
# The "Application pool state" panel then shows a stopped pool.
Set-ItemProperty "IIS:\AppPools\pool-badid" -Name processModel -Value @{
    identityType = 3
    userName     = ".\iis-sample-app-missing-user"
    password     = "not-a-password"
}

# pool-stopped is stopped as an administrator would stop it, alongside pool-badid, which WAS
# disables. autoStart keeps it stopped after a restart.
Set-ItemProperty "IIS:\AppPools\pool-stopped" -Name autoStart -Value $false

# The load recycles pool-queue while a WebSocket keeps its old worker busy, then sends a burst.
# With overlapping rotation off, no worker takes requests until the old worker shuts down, so
# HTTP.sys holds 10 requests in pool-queue's queue and rejects the rest. 10 is IIS's minimum
# queue length. The request queue panels and the queue rejection alert then have data.
Set-ItemProperty "IIS:\AppPools\pool-queue" -Name queueLength -Value 10
Set-ItemProperty "IIS:\AppPools\pool-queue" -Name recycling.disallowOverlappingRotation -Value $true

# WebDAV on web-main's dav folder lets the load script upload files and lock them.
$apphost = "MACHINE/WEBROOT/APPHOST"
Set-WebConfigurationProperty -PSPath $apphost -Location "web-main" -Filter "system.webServer/webdav/authoring" -Name enabled -Value $true
$davRule = Get-WebConfigurationProperty -PSPath $apphost -Location "web-main/dav" -Filter "system.webServer/webdav/authoringRules" -Name Collection |
    Where-Object { $_.users -eq "*" -and $_.path -eq "*" }
if (-not $davRule) {
    Add-WebConfigurationProperty -PSPath $apphost -Location "web-main/dav" -Filter "system.webServer/webdav/authoringRules" -Name "." -Value @{ users = "*"; path = "*"; access = "Read,Write,Source" }
}
Set-WebConfigurationProperty -PSPath $apphost -Location "web-main/dav" -Filter "system.webServer/security/authentication/anonymousAuthentication" -Name enabled -Value $false
Set-WebConfigurationProperty -PSPath $apphost -Location "web-main/dav" -Filter "system.webServer/security/authentication/windowsAuthentication" -Name enabled -Value $true

foreach ($site in $sites) {
    Start-Website -Name $site.Name
}
if ((Get-WebAppPoolState -Name "pool-stopped").Value -ne "Stopped") {
    Stop-WebAppPool -Name "pool-stopped"
}

Get-Website | Format-Table -AutoSize Id, Name, State, PhysicalPath
Write-Host "IIS sites are ready."
exit 0
