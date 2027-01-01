import json
import subprocess
import sys

import dlt
import pytest
from dlt.common.configuration.resolve import resolve_configuration
from dlt.common.libs.pyiceberg import IcebergConfig

from runner.load import settings

SPEC = {
    "contract": 1,
    "run": {"number": 1},
    "project": {"id": "0b0c8c5e-4f0e-4a53-9d2b-2f8f3d1c7a10", "name": "sales"},
    "target": {"kind": "ingestion", "name": "orders"},
    "tool": {"name": "dlt", "version": "1.34.0"},
    "parameters": {"tables": ["public.orders"], "write_mode": "append"},
    "catalog": {"name": "lake", "uri": "http://serve:8080/iceberg", "warehouse": "sales/lake", "token": "the run token"},
    "namespace": "raw",
    "namespace_key": {
        "endpoint": "http://rustfs:9000",
        "region": "us-east-1",
        "path_style": True,
        "bucket": "cs-lake",
        "prefix": "raw/",
        "access_key_id": "key",
        "secret_access_key": "the secret key",
        "session_token": "the session token",
        "expires_at": "2027-01-01T01:00:00Z",
    },
    "connection": {
        "kind": "postgres",
        "fields": {"host": "db.invalid", "port": 5432, "database": "shop", "user": "reader", "sslmode": "require"},
        "secret": "the password",
    },
    "limits": {"memory_mib": 2048, "time_limit_seconds": 3600},
}


@pytest.fixture
def configured(monkeypatch):
    for name, value in settings(SPEC).items():
        monkeypatch.setenv(name, value)


def test_dlt_takes_the_bucket_and_the_catalog_of_the_run_spec(configured):
    assert dlt.config["destination.filesystem.bucket_url"] == "s3://cs-lake"
    catalog = resolve_configuration(IcebergConfig(), sections=("iceberg_catalog",))
    assert catalog.iceberg_catalog_type == "rest"
    assert catalog.iceberg_catalog_config == {
        "type": "rest",
        "uri": "http://serve:8080/iceberg",
        "warehouse": "sales/lake",
        "token": "the run token",
    }


def run(spec: dict) -> tuple[int, list[dict], str]:
    made = subprocess.run([sys.executable, "-m", "runner"], input=json.dumps(spec), capture_output=True, text=True)
    for secret in ("the run token", "the secret key", "the session token", "the password"):
        assert secret not in made.stdout + made.stderr
    return made.returncode, [json.loads(line) for line in made.stdout.splitlines()], made.stderr


def test_a_run_without_write_says_so():
    spec = {name: value for name, value in SPEC.items() if name != "namespace_key"}
    reason = "the service account of this run has no write on lake.raw, so it cannot load tables there"
    assert run(spec) == (1, [{"event": "result", "status": "error", "error": reason}], "")


def test_a_database_that_is_not_there_ends_the_run():
    code, events, log = run(SPEC)
    assert code == 1
    assert len(events) == 1 and "failed to resolve host 'db.invalid'" in events[0]["error"]
    assert "Traceback" in log
