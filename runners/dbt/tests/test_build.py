import json
import subprocess
import sys

import duckdb
import pytest
from dbt.adapters.duckdb.credentials import DuckDBCredentials
from dbt.cli.main import dbtRunner

from runner.build import EXTENSIONS, profiles, settings

SPEC = {
    "contract": 1,
    "run": {"number": 1},
    "project": {"id": "0b0c8c5e-4f0e-4a53-9d2b-2f8f3d1c7a10", "name": "sales"},
    "target": {"kind": "transformation", "name": "marts"},
    "tool": {"name": "dbt", "version": "1.12"},
    "parameters": {"command": "build"},
    "catalog": {"name": "lake", "uri": "http://serve.invalid/iceberg", "warehouse": "sales/lake", "token": "the-run-token"},
    "namespace": "marts",
    "connection": {
        "kind": "git",
        "fields": {"url": "https://git.invalid/shop.git", "username": "x-access-token"},
        "secret": "the-git-token",
        "ref": "main",
        "path": "",
    },
    "limits": {"memory_mib": 2048, "time_limit_seconds": 3600},
}


@pytest.fixture
def credentials() -> DuckDBCredentials:
    return DuckDBCredentials.from_dict(profiles(SPEC)["coralspace"]["outputs"]["coralspace"])


def test_models_go_to_the_namespace_in_the_catalog(credentials):
    assert (credentials.database, credentials.schema) == ("lake", "marts")
    (attached,) = credentials.attach
    statement = attached.to_sql()
    assert "ATTACH IF NOT EXISTS 'sales/lake' AS lake" in statement
    assert "SECRET catalog" in statement and "http://serve.invalid/iceberg" in statement


def test_the_catalog_is_one_without_renames_cascades_and_transactions(credentials):
    capabilities = credentials.attach[0].capabilities
    assert capabilities.supports_rename is False
    assert capabilities.supports_drop_cascade is False
    assert capabilities.supports_transactions is False


def test_connections_are_kept_alive(credentials):
    assert credentials.settings["http_keep_alive"] is True


def test_the_profile_names_the_token_but_does_not_hold_it():
    assert "the-run-token" not in json.dumps(profiles(SPEC))
    assert profiles(SPEC)["coralspace"]["outputs"]["coralspace"]["secrets"] == [
        {"type": "iceberg", "name": "catalog", "token": "{{ env_var('DBT_ENV_SECRET_CATALOG_TOKEN') }}"}
    ]
    assert settings(SPEC, "/tmp")["DBT_ENV_SECRET_CATALOG_TOKEN"] == "the-run-token"


@pytest.mark.parametrize(("memory", "limit"), [(2048, "1548MiB"), (512, "256MiB")])
def test_duckdb_leaves_memory_for_the_rest(memory, limit):
    spec = {**SPEC, "limits": {"memory_mib": memory, "time_limit_seconds": 3600}}
    assert profiles(spec)["coralspace"]["outputs"]["coralspace"]["config_options"]["memory_limit"] == limit


def test_the_image_has_the_extensions(credentials):
    database = duckdb.connect(config={"extension_directory": EXTENSIONS, "autoinstall_known_extensions": "false"})
    for name in credentials.extensions:
        database.load_extension(name)


def test_dbt_knows_the_settings(tmp_path, monkeypatch):
    for name, value in settings(SPEC, str(tmp_path)).items():
        monkeypatch.setenv(name, value)
    (tmp_path / "profiles.yml").write_text(json.dumps(profiles(SPEC)))
    (tmp_path / "dbt_project.yml").write_text("name: shop\nprofile: another\n")
    monkeypatch.chdir(tmp_path)
    done = dbtRunner().invoke(["parse"])
    assert done.success, done.exception


def test_a_repository_that_is_not_there_ends_the_run():
    made = subprocess.run([sys.executable, "-m", "runner"], input=json.dumps(SPEC), capture_output=True, text=True)
    for secret in ("the-run-token", "the-git-token"):
        assert secret not in made.stdout + made.stderr
    (event,) = [json.loads(line) for line in made.stdout.splitlines()]
    assert made.returncode == 1 and event["status"] == "error"
    assert event["error"].startswith("cannot clone https://git.invalid/shop.git at main: ")
    assert "Could not resolve host: git.invalid" in event["error"]
