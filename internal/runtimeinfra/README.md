# Runtime Infrastructure

Technical runtime support for the backend, not the e-commerce marketplace or platform management domain.

- `database`: PostgreSQL/GORM bootstrap, connection and shared-pool lifecycle, and Goose migration runner.
- `logging`: backend logging bootstrap and rotating log files.
- `privatefile`: protected local file writing and path checks across supported operating systems.
- `temporal`: Temporal SDK client options, connection and close lifecycle.

Configuration loading and validation remain in `internal/core/config`. Application assembly and worker registration belong to `internal/app`; module registration contracts live in `internal/modulecontract`. The current Redis consumers use native clients.

Authorization belongs to its existing owners under `internal/authz` and `internal/authruntime`; external protocols and persistence adapters, including S3/MinIO, belong to `internal/integration`. Business semantics remain with their domain owners. See [current boundaries](../../docs/architecture/project-boundaries.md).
