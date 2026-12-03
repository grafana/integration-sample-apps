# vSphere sample app

This sample application creates an Ubuntu VM that runs a vCenter simulator and Alloy. Alloy collects metrics from the simulator with the vSphere integration's filtered metrics snippet, and receives the simulator's forwarded logs with the integration's logs snippet.

vSphere does not have permissive licensing for use in CI or testing, so the sample app runs govmomi's vCenter simulator, [`vcsim`](https://github.com/vmware/govmomi/tree/main/vcsim), in its place, set up as [Simulated data](#simulated-data) describes. The simulator's responses match no single vSphere release, so the sample app doesn't test a particular vSphere version.

## Prerequisites

Before you begin, ensure you have the following installed:

- [Multipass](https://multipass.run/)
- Docker (for rendering the cloud-init configuration)
- Git (for cloning the repository)

## Quick Start for new users

To get started with the sample app, follow these steps:

1. **Clone the repository**:
   ```sh
   git clone https://github.com/grafana/integration-sample-apps.git
   cd integration-sample-apps/sample-apps/vsphere
   ```

2. **Set up default config**:
   Run `make defaultconfig`, then set your Prometheus and Loki endpoints in `jinja/variables/cloud-init.yaml`, as [Default configuration variables](#default-configuration-variables) describes.

3. **Create and set up the VM**:
   Run `make run` to render `cloud-init.yaml`, create the VM, and build and start the simulator. It takes about a minute once Multipass has downloaded its Ubuntu 24.04 image.

4. **Stop and clean up**:
   Run `make stop` to delete the VM, and `make clean` to remove the rendered and default configuration files.

## Make commands

- `make defaultconfig`: Creates `jinja/variables/cloud-init.yaml` with placeholder values, if it does not already exist.
- `make render-config`: Renders `cloud-init.yaml` from `jinja/variables/cloud-init.yaml`.
- `make run`: Renders `cloud-init.yaml`, creates the VM, then builds and starts the simulator.
- `make run-ci`: Recreates `jinja/variables/cloud-init.yaml`, then runs `make run`.
- `make vcsim`: Copies `vcsim/` to the VM, then rebuilds and restarts the simulator.
- `make stop`: Stops and deletes the VM.
- `make clean`: Removes `cloud-init.yaml` and `jinja/variables/cloud-init.yaml`.

## Make variables

Set these on the command line, e.g. `make defaultconfig PROMETHEUS_INSTANCE=mimir.example.com:9009`. They apply when `make defaultconfig` or `make run-ci` creates the configuration file.

- `PROMETHEUS_INSTANCE`: `host:port` of the Prometheus-compatible endpoint. Alloy writes to `http://<host:port>/api/v1/push`.
- `LOKI_INSTANCE`: `host:port` of the Loki endpoint. Alloy writes to `http://<host:port>/loki/api/v1/push`.

## Default configuration variables

- `prom_pass`: Your Prometheus password.
- `prom_user`: Your Prometheus username.
- `prom_url`: URL for Prometheus push endpoint (e.g., `http://your-prometheus-instance:9090/api/v1/push`).
- `loki_pass`: Your Loki password.
- `loki_user`: Your Loki username.
- `loki_url`: URL for Loki push endpoint (e.g., `http://your-loki-instance:3100/loki/api/v1/push`).

To send no credentials, set a user and password to empty values. To change the variables later, edit the file, then run `make stop` and `make run` so that the new VM runs Alloy with them.

## Simulated inventory

The simulator has one datacenter with two clusters of three hosts each and one standalone host. Each cluster has one resource pool with two VMs, and the standalone host runs two VMs. There are two local datastores. Each VM has 2 vCPUs and 1024 MB of memory. The simulator listens on port 8989 with the user `sim` and the password `sim`.

## Simulated data

The sample app sets up the simulator's data to behave like a vCenter's:

- Performance counters return generated samples that drift over 10 to 20 minutes. Each host, VM and device follows its own curve.
- A request for all instances returns a series for each device beside the entity-wide series, as vCenter does: each physical NIC and disk on a host, each virtual NIC, virtual disk and vCPU on a VM. Average disk latency and virtual disk counters have per-device series only.
- Host, VM and resource pool quick stats change every 20 seconds. A resource pool's quick stats are the sum of its VMs'. Every third VM has ballooned and swapped memory.
- A cluster's CPU and memory capacity is the sum of its hosts'.

The simulator has no vSAN performance manager. Alloy logs `failed to retrieve vSAN metrics` on every scrape, and collects the other metrics.

## Simulated logs

The simulator forwards logs to Alloy's syslog listener on port 1514 over TCP, as vCenter does when remote syslog forwarding is configured. Every 1 to 4 seconds, it sends an RFC 5424 message from the host `vcenter.sample.local`, tagged `vpxd-main`, `vpxd-svcs-main`, `applmgmt` or `analytics`, at a mix of levels. Each message body follows the format of that service's log file on the appliance. `applmgmt` lines use both the vCenter 7 and 8 format and the vCenter 9.1 format.

## Validating services

Run these on the VM. `make shell` opens a shell on it.

### vcsim
- **Check the container**: Confirm that the simulator is running.
  ```bash
  sudo docker compose -f ~/vcsim/docker-compose.vcsim.yml ps
  ```
- **Check its logs**: The simulator logs a `syslog:` error when it can't reach Alloy's syslog listener.
  ```bash
  sudo docker compose -f ~/vcsim/docker-compose.vcsim.yml logs
  ```

### Alloy
- **Check service status**: Confirm that Alloy is running.
  ```bash
  systemctl status alloy.service
  ```
- **Review configuration**: Verify that `/etc/alloy/config.alloy` has your endpoints' push URLs.
- **Check logs**: Review Alloy logs for any connectivity or configuration issues.
  ```bash
  journalctl -u alloy.service
  ```
