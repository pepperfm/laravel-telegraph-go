#!/bin/sh
set -eu

# Never use an inherited PostgreSQL connection or an application .env.
for tool in initdb pg_ctl psql python3 go; do
    command -v "$tool" >/dev/null || { echo "BLOCKED: $tool required"; exit 1; }
done
unset PGHOST PGHOSTADDR PGPORT PGDATABASE PGUSER PGPASSWORD PGPASSFILE PGSERVICE PGSERVICEFILE PGOPTIONS PGSSLMODE PGTARGETSESSIONATTRS
root=$(mktemp -d /tmp/telegraph-pg.XXXXXX)
chmod 700 "$root"
cleanup() {
    status=$?
    trap - EXIT HUP INT TERM
    if [ -f "$root/data/postmaster.pid" ]; then
        if ! pg_ctl -D "$root/data" -m fast -w stop >/dev/null 2>&1; then
            echo "BLOCKED: isolated PostgreSQL cleanup failed; temporary cluster retained"
            exit 1
        fi
    fi
    if ! rm -rf -- "$root"; then
        echo "BLOCKED: temporary directory cleanup failed"
        exit 1
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM
mkdir "$root/socket"
initdb -D "$root/data" -U telegraph_admin --auth=trust --no-locale --encoding=UTF8 >"$root/init.log" 2>&1 || {
    echo "BLOCKED: private PostgreSQL initialization failed"; exit 1;
}
cat >> "$root/data/postgresql.conf" <<CONFIG
listen_addresses = ''
unix_socket_directories = '$root/socket'
unix_socket_permissions = 0700
port = 5432
cluster_name = '${root##*/}'
CONFIG
pg_ctl -D "$root/data" -l "$root/server.log" -w start >/dev/null 2>&1 || {
    echo "BLOCKED: private PostgreSQL startup failed"; exit 1;
}
psql -X -h "$root/socket" -p 5432 -U telegraph_admin -d postgres -v ON_ERROR_STOP=1 -q <<'SQL'
CREATE ROLE telegraph_test LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION;
CREATE DATABASE telegraph_test OWNER telegraph_test;
REVOKE CONNECT ON DATABASE postgres FROM PUBLIC;
REVOKE CONNECT ON DATABASE template1 FROM PUBLIC;
SQL

export TELEGRAPH_TEST_CLUSTER="$root"
export GOWORK=off
export CGO_ENABLED=1
case "${1:-}" in
    release)
        python3 scripts/check-telegraph-parity.py --release --integration
        exit 0 ;;
    parity)
        python3 scripts/check-telegraph-parity.py --verify all --integration
        exit 0 ;;
    parity-m8)
        python3 scripts/check-telegraph-parity.py --verify M8 --integration
        exit 0 ;;
    parity-report-m8)
        python3 scripts/check-telegraph-parity.py --report M8 --integration
        exit 0 ;;
    "") ;;
    *)
        echo "unknown integration runner mode" >&2
        exit 2 ;;
esac
if ! go test -tags=integration -race -count=1 -json -run '^TestPostgres' ./... >"$root/results.json"; then
    python3 - "$root/results.json" <<'PY'
import json,sys
for line in open(sys.argv[1]):
    event=json.loads(line)
    if event.get("Action")=="fail" or ("Output" in event and ("--- FAIL" in event["Output"] or ".go:" in event["Output"])):
        print(event.get("Test",""),event.get("Output","FAIL").strip())
PY
    exit 1
fi
python3 - "$root/results.json" <<'PY'
import json,sys
required={"TestPostgresFresh","TestPostgresAdoption","TestPostgresInvalidSchema","TestPostgresTransactionRollback","TestPostgresConcurrentCreate","TestPostgresFailure","TestPostgresSchemaDrift","TestPostgresSequenceAdoption","TestPostgresWriterReads","TestPostgresUnsupportedConstraints","TestPostgresExactIdentifiers","TestPostgresWebhook","TestPostgresPersistenceParity","TestPostgresScopedStorage","TestPostgresNotificationParity","TestPostgresQueueParity","TestPostgresNotificationCancellation","TestPostgresConsoleParity","TestPostgresLaravelRegistration"}
passed=set()
for line in open(sys.argv[1]):
    event=json.loads(line)
    name=event.get("Test","")
    if event.get("Action")=="skip" and name.startswith("TestPostgres"):
        raise SystemExit("BLOCKED: required integration scenario skipped")
    if event.get("Action")=="pass" and name in required:
        passed.add(name)
if passed!=required:
    raise SystemExit("BLOCKED: incomplete integration suite")
print(f"PostgreSQL integration: {len(passed)}/{len(required)} required scenarios PASS (race enabled)")
PY

# Exercise the public API from a distinct module, with a temporary local replace.
repo=$(pwd -P)
go_version=$(go list -m -f '{{.GoVersion}}')
go_root=$(go env GOROOT)
mkdir "$root/consumer"
cp tests/consumer/consumer_integration_test.go "$root/consumer/"
cp go.sum "$root/consumer/"
(
    cd "$root/consumer"
    export PATH="$go_root/bin:$PATH" GOPROXY=off GOTOOLCHAIN=local
    go mod init example.com/telegraph-consumer
    go mod edit -go="$go_version" -require=github.com/pepperfm/laravel-telegraph-go@v0.0.0
    go mod edit "-replace=github.com/pepperfm/laravel-telegraph-go=$repo"
    go mod tidy
    go test -mod=readonly -tags=integration -race -count=1 -json -run '^TestConsumerIntegration$' ./... >"$root/consumer-results.json"
) || {
    echo "BLOCKED: independent consumer fixture failed"
    if [ -f "$root/consumer-results.json" ]; then
        python3 - "$root/consumer-results.json" <<'PY2'
import json,sys
for line in open(sys.argv[1]):
    event=json.loads(line)
    if event.get("Action")=="fail" or (event.get("Output") and ("--- FAIL" in event["Output"] or ".go:" in event["Output"])):
        print(event.get("Test",""),event.get("Output","FAIL").strip())
PY2
    fi
    exit 1
}
python3 - "$root/consumer-results.json" <<'PY2'
import json,sys
events=[json.loads(line) for line in open(sys.argv[1])]
if not any(e.get("Action")=="pass" and e.get("Test")=="TestConsumerIntegration" for e in events) or any(e.get("Action")=="skip" for e in events):
    raise SystemExit("BLOCKED: consumer fixture not executed")
print("Independent consumer module: PASS (race enabled)")
PY2
