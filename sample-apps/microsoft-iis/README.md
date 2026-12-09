# Microsoft IIS sample app

This sample app installs Microsoft IIS on Windows Server, creates sites whose load produces the metrics and logs the Microsoft IIS integration reads, and collects them with Alloy using the integration's snippets. It uses PowerShell scripts, and CI runs it in GitHub Actions on Windows Server 2022 and 2025.

## Prerequisites

The sample app installs IIS on the machine it runs on and changes that machine's configuration. Run it on a virtual machine you can discard.

Before you begin, ensure you have the following:

- A Windows Server 2022 or 2025 VM, with administrator rights
- A Prometheus-compatible endpoint and a Loki endpoint

### Suggested setup

Microsoft's free 180-day evaluation editions of [Windows Server 2025](https://www.microsoft.com/evalcenter/download-windows-server-2025) and [Windows Server 2022](https://www.microsoft.com/evalcenter/download-windows-server-2022) run the sample app. CI runs it with 4 vCPUs and 16 GB of memory.

## Quick Start for new users

To get started with the sample app, follow these steps in an administrator PowerShell window:

1. **Download the repository** into a new folder:
   ```powershell
   New-Item -ItemType Directory -Path C:\iis-sample-app
   cd C:\iis-sample-app
   Invoke-WebRequest -Uri https://github.com/grafana/integration-sample-apps/archive/refs/heads/main.zip -OutFile integration-sample-apps.zip
   Expand-Archive -Path integration-sample-apps.zip -DestinationPath .
   cd integration-sample-apps-main\sample-apps\microsoft-iis
   ```
   If you download the ZIP in a browser instead, run `Unblock-File` on it before you extract it. Otherwise Windows blocks the scripts.

2. **Set up default config**:
   Create `config\alloy-config.alloy` with your endpoints' push URLs. For a Grafana Cloud stack, use the stack's push URLs and add `-PrometheusUser`, `-PrometheusPass`, `-LokiUser` and `-LokiPass`, as [Default configuration variables](#default-configuration-variables) describes.
   ```powershell
   .\scripts\create_default_config.ps1 -PrometheusUrl http://<your-prometheus-host:port>/api/v1/push -LokiUrl http://<your-loki-host:port>/loki/api/v1/push
   ```

3. **Run the sample app**:
   Install IIS, create the sites, install and start Alloy, then generate load for 10 minutes. The script keeps the window busy for about 15 minutes.
   ```powershell
   .\scripts\run.ps1
   ```

4. **Stop and clean up**:
   Stop Alloy and remove the generated Alloy configuration.
   ```powershell
   .\scripts\stop_alloy.ps1
   Remove-Item config\alloy-config.alloy
   ```

## Make commands

If GNU Make is installed, the Makefile gives each step a short name. Use it to rerun one step, such as `make generate-load` for another 10 minutes of load. Run the commands from the sample app's directory.

- `make run`: Runs `defaultconfig`, then `scripts\run.ps1`.
- `make run-ci`: Recreates the configuration file, then runs `scripts\run.ps1` with the load in the background.
- `make install-iis`: Installs IIS with ASP.NET 4.8, WebSocket, WebDAV and Windows authentication support.
- `make setup-sites`: Creates the sites and their application pools.
- `make defaultconfig`: Creates `config\alloy-config.alloy` from the integration's snippets, if it does not already exist.
- `make install-alloy`: Installs the latest Alloy as a Windows service.
- `make configure-alloy`: Copies `config\alloy-config.alloy` to the Alloy service and stops the service.
- `make start-alloy`: Starts the Alloy service.
- `make generate-load`: Generates load for 10 minutes.
- `make stop`: Stops the Alloy service.
- `make clean`: Removes `config\alloy-config.alloy`.

## Make variables

Set these on the command line, e.g. `make defaultconfig PROMETHEUS_INSTANCE=mimir.example.com:9009`. They apply when `make defaultconfig` or `make run-ci` creates the configuration file.

- `PROMETHEUS_INSTANCE`: `host:port` of the Prometheus-compatible endpoint. Alloy writes to `http://<host:port>/api/v1/push`.
- `LOKI_INSTANCE`: `host:port` of the Loki endpoint. Alloy writes to `http://<host:port>/loki/api/v1/push`.

## Default configuration variables

`scripts\create_default_config.ps1` takes these parameters:

- `PrometheusUrl`, `LokiUrl`: The push URLs Alloy writes metrics and logs to.
- `PrometheusUser`, `PrometheusPass`, `LokiUser`, `LokiPass`: Basic auth credentials. Empty by default, which sends no credentials. For Grafana Cloud, each user is the stack's Prometheus or Loki user ID, and each password is a Grafana Cloud access policy token with write access to metrics and logs.

The script writes the URLs to the `prometheus.remote_write "metrics_service"` and `loki.write "grafana_cloud_loki"` components in `config\alloy-config.alloy`. To change them later, edit the file, then run `.\scripts\configure_alloy.ps1` and `.\scripts\start_alloy.ps1` so that Alloy runs the new configuration.

## Validating services

### Alloy
- **Check service status**: Confirm that Alloy is running.
  ```powershell
  Get-Service -Name Alloy
  ```
- **Review configuration**: Verify the configuration in `C:\Program Files\GrafanaLabs\Alloy\config.alloy` matches `config\alloy-config.alloy`.
- **Check components**: Open `http://localhost:12345` to see each component's health.

### Microsoft IIS
- **Check sites**: Confirm that the sites are started.
  ```powershell
  Get-Website
  ```
- **Check logs**: Review each site's access log under `C:\inetpub\logs\LogFiles\W3SVC<site-id>\`. `web-badid` and `web-stopped` write none, because their pools never start a worker process.

Every site gets page requests, including 404 and 500 responses. Each site's pool also gets one kind of load:

| Site | Site ID | Port | Application pool | Load |
|---|---|---|---|---|
| `web-main` | 2 | 8081 | `pool-main` | WebSocket connections, WebDAV uploads and writes to a locked file |
| `web-crash` | 3 | 8082 | `pool-crash` | Its worker process is killed |
| `web-hang` | 4 | 8083 | `pool-hang` | In the load's first minutes, its worker process is suspended until WAS pings fail |
| `web-stuck` | 5 | 8084 | `pool-stuck` | In the load's first minutes, its worker process is suspended before the pool recycles |
| `web-badid` | 6 | 8085 | `pool-badid` | Runs as a user that doesn't exist, so WAS disables the pool |
| `web-stopped` | 7 | 8086 | `pool-stopped` | Stopped, as an administrator would stop it |
| `web-queue` | 8 | 8087 | `pool-queue` | Every 40 seconds, the pool recycles while a WebSocket keeps its old worker process busy, and a burst of 60 requests fills its HTTP.sys queue of 10. HTTP.sys rejects the rest with a 503 |

The sample app does not produce data for three of its expected metrics:

- `windows_iis_server_metadata_cache_hits_total`: Stays at zero on IIS 10, while `windows_iis_worker_metadata_cache_hits_total` counts the same cache's hits.
- `windows_iis_total_worker_process_startup_failures`: Counts only a worker process that starts but doesn't report to WAS within the pool's startup time limit.
- `windows_iis_worker_threads`: ASP.NET hands each request off IIS's worker threads, so the count stays near zero.

From v0.32.0, windows_exporter reports the four worker process failure metrics and three of the HTTP.sys request queue metrics under new names, such as `windows_iis_worker_process_failures_total` in place of `windows_iis_total_worker_process_failures`. It also reports `windows_iis_worker_responses_total`. The expected metrics include the names from both versions. Alloy collects the v0.32.0 names once it includes windows_exporter v0.32.0 or later.
