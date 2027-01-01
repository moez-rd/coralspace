import json
import os
from collections import Counter
from collections.abc import Callable
from pathlib import Path
from tempfile import TemporaryDirectory

from dbt.cli.main import dbtRunner, dbtRunnerResult

from contract import Failure
from runner.checkout import check_out

PROFILE = "coralspace"
# dbt hides the values of variables with this prefix in all that it writes.
TOKEN = "DBT_ENV_SECRET_CATALOG_TOKEN"
FAILED = ("error", "fail", "runtime error", "partial success")
# Where the image has DuckDB's extensions.
EXTENSIONS = "/app/extensions"
# For Python and dbt, and for what DuckDB takes beyond its limit while it writes to the storage.
SPARED_MIB = 500


def build(spec: dict, say: Callable[..., None]) -> dict:
    with TemporaryDirectory() as folder:
        connection = spec["connection"]
        commit = check_out(connection, f"{folder}/code")
        say("checked_out", ref=connection["ref"], commit=commit)
        project = Path(folder, "code", connection["path"])
        if not (project / "dbt_project.yml").is_file():
            raise Failure(f"{connection['path'] or 'the root of the repository'} has no dbt_project.yml", {"commit": commit})
        Path(folder, "profiles.yml").write_text(json.dumps(profiles(spec)))
        os.environ.update(settings(spec, folder))
        os.chdir(project)
        return {"commit": commit, "nodes": _run(spec["parameters"], commit, say)}


def settings(spec: dict, folder: str) -> dict[str, str]:
    """dbt's own, as environment variables."""
    return {
        TOKEN: spec["catalog"]["token"],
        "DBT_PROFILES_DIR": folder,
        # Whatever profile the project names: on other computers it has another.
        "DBT_PROFILE": PROFILE,
        "DBT_SEND_ANONYMOUS_USAGE_STATS": "false",
        "DBT_USE_COLORS": "false",
        "DBT_LOG_LEVEL_FILE": "none",
    }


def profiles(spec: dict) -> dict:
    """What profiles.yml holds. JSON is YAML too."""
    catalog, memory = spec["catalog"], spec["limits"]["memory_mib"]
    output = {
        "type": "duckdb",
        "path": ":memory:",
        "database": catalog["name"],
        "schema": spec["namespace"],
        "threads": 1,
        "config_options": {
            "extension_directory": EXTENSIONS,
            # DuckDB would take more, and the container would be killed without a word about the model.
            "memory_limit": f"{max(memory - SPARED_MIB, memory // 2)}MiB",
        },
        "extensions": ["httpfs", "avro", "iceberg"],
        "settings": {"http_keep_alive": True},
        "secrets": [{"type": "iceberg", "name": "catalog", "token": f"{{{{ env_var('{TOKEN}') }}}}"}],
        "attach": [
            {
                "path": catalog["warehouse"],
                "type": "iceberg",
                "alias": catalog["name"],
                "secret": "catalog",
                "options": {"uri": catalog["uri"]},
                # dbt-duckdb 1.12.0 takes an Iceberg catalog for one that has them.
                "capabilities": {"supports_rename": False, "supports_drop_cascade": False, "supports_transactions": False},
            }
        ],
    }
    return {PROFILE: {"target": PROFILE, "outputs": {PROFILE: output}}}


def _run(parameters: dict, commit: str, say: Callable[..., None]) -> dict[str, int]:
    def finished(event) -> None:
        # An ephemeral model makes no table: it is a part of those that use it.
        if event.info.name == "NodeFinished" and (node := event.data.node_info).materialized != "ephemeral":
            say("finished", node=node.node_name, type=node.resource_type, status=node.node_status)

    dbt = dbtRunner(callbacks=[finished])
    if any(Path(name).is_file() for name in ("packages.yml", "dependencies.yml")):
        _check(dbt.invoke(["deps"]), commit)
    # Given as it is, so that nothing in it is taken for another option. An empty one would select nothing.
    chosen = {"select": tuple(select.split())} if (select := parameters.get("select", "").strip()) else {}
    done = dbt.invoke([parameters["command"]], **chosen)
    _check(done, commit)
    return _count(done)


def _check(done: dbtRunnerResult, commit: str) -> None:
    if done.success:
        return
    if not done.result:
        raise Failure(str(done.exception or "dbt failed and did not say why"), {"commit": commit})
    failed = [one for one in done.result.results if one.status in FAILED]
    reason = f"{len(failed)} of {len(done.result.results)} nodes failed"
    if failed:
        reason += f", {failed[0].node.name} first: {failed[0].message}"
    raise Failure(reason, {"commit": commit, "nodes": _count(done)})


def _count(done: dbtRunnerResult) -> dict[str, int]:
    return dict(Counter(str(one.status) for one in done.result.results))
