# MongoDB sample app

This sample application creates an Ubuntu VM integrated with Alloy for metric and log collection. This sample app utilizes cloud-init and Make commands to facilitate the setup, configuration, and monitoring of MongoDB using the Percona mongodb_exporter embedded within Alloy. It installs MongoDB 8.0 unless another version is set, see [MongoDB versions](#mongodb-versions).

A built-in load generator seeds a user collection and runs a continuous insert/update/delete/query workload so the dashboards have live data for the operation, latency, oplog, document and (in the sharded topology) data-distribution panels.

In the sharded topology it also splits, merges and moves the chunk of a small `loadgen.chunks` collection about every 2 minutes, so the chunk split and move event panels have data. The workload does not queue operations. See [Testing queued operations](#testing-queued-operations).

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
   cd integration-sample-apps/sample-apps/mongodb
   ```

2. **Set up default config**: 
   Execute `make defaultconfig` to create a template file with default configuration variables. Modify `jinja/variables/cloud-init.yaml` to connect Alloy to an external Prometheus compatible TSDB and/or Loki server.

3. **Render cloud-init configuration**: 
   Run `make render-config` to generate the `cloud-init.yaml` file based on your configuration.

4. **Create and set up VMs**: 
   Use `make run` to start the MongoDB sample app.

5. **Stop and clean Up**: 
   Use `make stop` to clean up the VM and `make clean` to remove temporary files.

## Make commands

- `make defaultconfig`: Initializes the configuration file with default values for cloud-init templates.
- `make render-config`: Generates the `cloud-init.yaml` configuration file using the defined variables.
- `make run`: Creates the MongoDB sample app as a sharded cluster (config server + two 3-member shards + mongos) for testing cluster dashboards.
- `make run-single`: Creates the lighter single three-member replicaset instead.
- `make queue-writes`: Holds the write lock for 65 seconds so writes queue. See [Testing queued operations](#testing-queued-operations).
- `make clean`: Deletes all created VMs and performs cleanup.

## MongoDB versions

The sample app installs MongoDB 8.0 on Ubuntu 24.04 by default. Set `MONGODB_VERSION` to install another release series. CI runs the default. These are the oldest and newest series MongoDB supports, and the default:

| MongoDB | Command |
|---|---|
| 7.0 | `make run MONGODB_VERSION=7.0 UBUNTU_VERSION=22.04` |
| 8.0 | `make run` |
| 9.0 | `make run MONGODB_VERSION=9.0 MONGODB_KEY_VERSION=9` |

- `UBUNTU_VERSION`: MongoDB 7.0 has no packages for Ubuntu 24.04, so it runs on Ubuntu 22.04.
- `MONGODB_KEY_VERSION`: the release series in the name of the package signing key. It defaults to `MONGODB_VERSION`. MongoDB 9.0 is signed with the `server-9` key.
- MongoDB 9.0 needs mongodb_exporter v0.54.0 or later to scrape without errors. Alloy v1.22.0 includes v0.47.2, so the tested versions are 7.0 and 8.0.

## Testing queued operations

`make queue-writes` makes writes queue on demand. Run it from this directory:

```sh
make queue-writes
```

It holds the write lock a backup takes for 65 seconds, with two inserts waiting behind it. Every write to the cluster pauses for that time, the load generator's included. The hold is longer than Alloy's 60 second scrape interval, so at least one scrape reads the queue.

It fills the writer series of the "Queued operations" panel on the MongoDB instance dashboard. In the sharded topology the queue shows on the config server and on each shard's primary. Reads do not wait behind this lock, so the reader series stays at zero. While it runs, write rate panels dip and write latency panels spike.

## Default configuration variables

- `prom_pass`: Your Prometheus password.
- `prom_user`: Your Prometheus username.
- `prom_url`: URL for Prometheus push endpoint (e.g., `http://your-prometheus-instance:9090/api/v1/push`).
- `loki_url`: URL for Loki push endpoint (e.g., `http://your-loki-instance:3100/loki/api/v1/push`).
- `loki_user`: Your Loki username.
- `loki_pass`: Your Loki password.

## Validating services

### Alloy
- **Check service status**: Confirm that Alloy is running.
  ```bash
  systemctl status alloy.service
  ```
- **Review configuration**: Verify the configuration in `/etc/alloy/config.alloy` is correct.
- **Check logs**: Review Alloy logs for any connectivity or configuration issues.
  ```bash
  journalctl -u alloy.service
  ```

### Load generator
- **Check service status**: Confirm the workload generator is running.
  ```bash
  systemctl status mongodb-loadgen.service
  ```
- **Check logs**: Review the generator output for connection or write errors.
  ```bash
  journalctl -u mongodb-loadgen.service
  ```
- **Script**: The workload is defined in `/usr/local/bin/loadgen.js` and writes to the `loadgen.events` collection (sharded with a hashed key in the cluster topology). In the cluster topology it also uses the `loadgen.chunks` collection for chunk events.
