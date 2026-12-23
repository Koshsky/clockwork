#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "$0")/.."
mkdir -p build
work_dir=$(mktemp -d "$PWD/build/postgres-integration.XXXXXX")
postgres_name="erp-pg-${work_dir##*/}"
service_pid=''
cleanup() {
  if [[ -n "$service_pid" ]]; then kill "$service_pid" 2>/dev/null || true; wait "$service_pid" 2>/dev/null || true; fi
  docker rm -fv "$postgres_name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

# The database, credentials, and API are synthetic and local to this run.
docker run -d --name "$postgres_name" -p 127.0.0.1::5432 \
  -e POSTGRES_USER=erp -e POSTGRES_PASSWORD=integration-test-only \
  -e POSTGRES_DB=erp_operations_ci postgres:16-alpine >/dev/null
for _ in {1..60}; do
  if docker exec "$postgres_name" pg_isready -h 127.0.0.1 -U erp -d erp_operations_ci >/dev/null 2>&1; then break; fi
  sleep 1
done
docker exec "$postgres_name" pg_isready -h 127.0.0.1 -U erp -d erp_operations_ci
port=$(docker port "$postgres_name" 5432/tcp)
base="postgres://erp:integration-test-only@127.0.0.1:${port##*:}"
dsn() { printf '%s/%s?sslmode=disable' "$base" "$1"; }
new_db() { docker exec "$postgres_name" createdb -U erp "$1"; }

# Each repository fixture owns its database, including explicit fixture IDs.
for database in erp_migrator_rotation erp_migrator_profile erp_migrator_snapshot erp_migrator_schedule clockwork_metrics_ci erp_readiness_ci; do
  new_db "$database"
done
MIGRATION_TEST_DATABASE_URL=$(dsn erp_migrator_rotation) go test -count=1 -parallel=1 ./internal/auth/repository
MIGRATION_TEST_DATABASE_URL=$(dsn erp_migrator_profile) go test -count=1 -parallel=1 ./internal/user/repository
MIGRATION_TEST_DATABASE_URL=$(dsn erp_migrator_snapshot) go test -count=1 -parallel=1 ./internal/authz/repository
docker exec "$postgres_name" psql -v ON_ERROR_STOP=1 -U erp -d erp_migrator_schedule -c 'CREATE EXTENSION IF NOT EXISTS btree_gist WITH SCHEMA public;' >/dev/null
MIGRATION_TEST_DATABASE_URL=$(dsn erp_migrator_schedule) go test -count=1 -parallel=1 ./internal/migration -run 'TestSchedulingInvariants|TestLastAdminAndExpiredSessions|TestCalendarClipsAbsencesToEmployment|TestProcessShorteningPreservesLinkedDurations|TestSessionFamilySurvivesPredecessorCleanup'
MIGRATION_TEST_DATABASE_URL=$(dsn erp_migrator_schedule) go test -count=1 -parallel=1 ./internal/project_mgmt/task_dependency/repository -run TestAtomicScheduleCascade
METRICS_TEST_DATABASE_URL=$(dsn clockwork_metrics_ci) go test -count=1 ./internal/database
ERP_READINESS_TEST_DSN=$(dsn erp_readiness_ci) go test -count=1 ./internal/server

# Disable optional external services and rate limits for the synthetic HTTP fixture.
# Retain the application's own migration and authorization setup.
http_port=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()')
sed -e 's/enabled: true/enabled: false/g' -e "s/port: 8080/port: $http_port/" config.yaml > "$work_dir/config.yaml"
export CONFIG_PATH="$work_dir/config.yaml"
export DATABASE_URL=$(dsn erp_operations_ci)
export OPERATION_TEST_DATABASE_URL="$DATABASE_URL"
export JWT_SECRET_KEY=$(openssl rand -hex 32)
export ADMIN_PASSWORD='Clockwork-Fixture-Password-21!'
export OPERATION_TEST_ADMIN_PASSWORD="$ADMIN_PASSWORD"
export RBAC_TEST_ADMIN_PASSWORD="$ADMIN_PASSWORD"
export OPERATION_TEST_ISOLATED=1
export OPERATION_TEST_API_URL="http://127.0.0.1:$http_port/api/v1"
export RBAC_TEST_API_URL="$OPERATION_TEST_API_URL"
go build -o "$work_dir/service" ./cmd/service
start_service() {
  "$work_dir/service" > "$work_dir/service.log" 2>&1 &
  service_pid=$!
  for _ in {1..60}; do
    if curl --silent --fail "$OPERATION_TEST_API_URL/health" >/dev/null; then return; fi
    kill -0 "$service_pid"
    sleep 1
  done
  printf 'Isolated HTTP fixture did not become ready. Logs: %s\n' "$work_dir" >&2
  exit 1
}
start_service
# The legacy repository integration fixtures expect one seeded actor; application
# startup creates the administrator, while this additional row is for explicit ID 42.
docker exec "$postgres_name" psql -v ON_ERROR_STOP=1 -U erp -d erp_operations_ci \
  -c "INSERT INTO users(id,last_name,first_name,username,password_hash) VALUES (42,'Fixture','Actor','integration-fixture','test-only'); SELECT setval(pg_get_serial_sequence('users','id'), (SELECT MAX(id) FROM users));" >/dev/null
go test -tags integration -count=1 -p=1 -parallel=1 ./internal/auth/repository ./internal/idempotency/repository ./internal/idempotency ./internal/middleware/rbac
OPERATION_TEST_RESTART_PHASE=write go test -tags integration -count=1 -run '^TestOperationHTTPReceiptAcrossProcessRestart$' ./internal/idempotency
kill "$service_pid"
wait "$service_pid" || true
service_pid=''
start_service
OPERATION_TEST_RESTART_PHASE=read go test -tags integration -count=1 -run '^TestOperationHTTPReceiptAcrossProcessRestart$' ./internal/idempotency
printf 'Isolated PostgreSQL and HTTP integration checks passed. Logs: %s\n' "$work_dir"
