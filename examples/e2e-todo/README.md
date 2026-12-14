# Disposable SQLite todo app

A small Go web app for Deploy's [two-server container tests](../../docs/development/container-e2e.md).
It supports adding, completing and deleting tasks, stores them in SQLite with
WAL enabled, and exposes `/healthz` plus `/api/todos`. It has no authentication
and is intended only for the isolated local fixture.

Run `make worker-e2e-demo` from the repository root to deploy it through the real
CLI and print its loopback URL. The harness builds the binary, creates a temporary
Git project and server inventory, and uses this directory's `deploy.yaml` and
`Dockerfile.vps`. The app's database is explicitly opted into worker backup.

`--verify-restore` reads `DEPLOY_RESTORE_DATABASE`, checks SQLite integrity and
initializes the real application handler against that database. It requires the
task API to return at least one row and emits Deploy's restore-check contract.
Missing databases and incompatible schemas fail. The E2E scenario separately
boots a restored container and compares its task rows with the original data.
