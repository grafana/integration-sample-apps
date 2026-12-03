# Install Microsoft IIS with the role services the sample app's sites use
$ErrorActionPreference = "Stop"

$features = @(
    "Web-Server",
    "Web-Asp-Net45",
    "Web-WebSockets",
    "Web-DAV-Publishing",
    "Web-Windows-Auth"
)

Write-Host "Installing IIS features: $($features -join ', ')..."
$result = Install-WindowsFeature -Name $features
if (-not $result.Success) {
    Write-Error "IIS installation failed with exit code: $($result.ExitCode)"
    exit 1
}
if ($result.RestartNeeded -eq "Yes") {
    Write-Warning "Windows reports that a restart is needed to finish the IIS installation."
}

$version = (Get-ItemProperty "HKLM:\SOFTWARE\Microsoft\InetStp").VersionString
Write-Host "Installed IIS $version."

exit 0
