# telemetry-service

The telemetry-service is a scalable service that queries [OpenTelemetry](https://opentelemetry.io/docs/concepts/signals/) telemetry gathered from monitored software applications. It provides a REST API for communication with the [frontend](https://github.com/ExplorViz/frontend) and is responsible for the following data:

- **Traces:** communication between entities, including timestamps and detailed trace information
- **Metrics:** a catalog of the available runtime metrics and the values of individual metrics over time
- **Entity metrics:** per-entity counts of spans, traces, logs and metrics within a time range, for mapping telemetry onto the visualized landscape
- **Logs:** a filterable, paginated search over log records and the log levels that occur in a landscape

Telemetry is queried from a [ClickHouse](https://github.com/clickhouse/clickhouse) database instance, which receives its data from our [custom OTel Collector](https://github.com/ExplorViz/otel-collector) via the ClickHouse exporter. We also employ a [custom schema](https://github.com/ExplorViz/deployment/tree/main/docker/compose/configurations/clickhouse) based on the ClickHouse exporter's default schemas with some materialized columns for efficient attribute access.

For development instructions, continue reading below. If you just want to run ExplorViz locally, refer to our [Deployment repository](https://github.com/ExplorViz/deployment) instead.

## Development Instructions

### Prerequisites

- Go 1.25.10 or higher
- A code editor, such as [Visual Studio Code](https://code.visualstudio.com/)
- Make sure to run the [ExplorViz software stack](https://github.com/ExplorViz/deployment)
  before starting the service, as it provides the required database(s) and the Collector instance
    - As an alternative, a small Docker compose stack is available in the [.dev](./.dev) directory of this repository

### Running the service

You can run the service using:

```shell
go run . [OPTIONS]
```

To see a list of command-line options, use the `--help` flag. These options can also be configured via environment variables, where the name of the environment variable corresponds to the long flag name, prefixed by `EXPLORVIZ_` and with all separators replaced by underscores; for example, the `--log-level` flag corresponds to the `EXPLORVIZ_LOG_LEVEL` environment variable. Note that directly passing flags takes precedence over environment variables. If neither the flag nor the environment variable is set, then the default value indicated by `--help` is used.

### Debugging Queries

To debug queries against the ClickHouse database, you can use the Web SQL UI, reachable at http://localhost:8123 by default. If you prefer working with a CLI, you can install [clickhousectl](https://clickhouse.com/docs/concepts/features/interfaces/cli) and connect to the database like this:

```shell
chctl local client --host localhost --port 19000
```

### Testing

Be sure to write tests for new code and ensure that existing tests pass. You can run the tests using:

```shell
go test ./...
```

The tests of the database queries need a ClickHouse instance and are skipped by the command above. To run them as well, start the Docker compose stack in the [.dev](./.dev) directory (or the ExplorViz software stack) and pass the address of its ClickHouse instance:

```shell
EXPLORVIZ_TEST_DB_ADDR=localhost:19000 go test ./...
```

Each test creates its own temporary database from the table definitions in the [.dev](./.dev) directory, so your existing data is not touched. These definitions are copies of the [schema in the Deployment repository](https://github.com/ExplorViz/deployment/tree/main/docker/compose/configurations/clickhouse) and must be kept in sync with it.

### Installing Git hooks

This repository provides Git hooks to verify your code prior to pushing. These can be installed via the included script by running:

```shell
go generate ./...
```

### Code Style

As part of our CI/CD pipeline, your code is linted and checked for formatting using [golangci-lint](https://github.com/golangci/golangci-lint), which you can also install locally to lint your code yourself prior to pushing. We recommend using the [official Visual Studio Code extension for Go](https://marketplace.visualstudio.com/items?itemName=golang.go) as well as [configuring the extension for golangci-lint](https://golangci-lint.run/docs/welcome/integrations/) to detect and fix linting / formatting issues as you're working.
