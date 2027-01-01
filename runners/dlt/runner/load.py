import json
import os
from collections.abc import Callable
from typing import Any

import dlt
import fsspec
from dlt.common.configuration.specs import AwsCredentials
from dlt.common.normalizers.naming.snake_case import NamingConvention
from dlt.extract import DltResource
from dlt.sources.sql_database import sql_table
from pyiceberg.exceptions import ResolveError, RESTError, ValidationError
from pyiceberg.schema import promote
from pyiceberg.types import DecimalType, IcebergType
from s3fs import S3FileSystem
from sqlalchemy import Engine, Table

from runner.contract import Failure
from runner.source import EvenIfEmpty, adapt, open_database, reflect

MERGES = ("upsert", "insert-only")


def load(spec: dict, say: Callable[..., None]) -> dict:
    catalog, namespace = spec["catalog"]["name"], spec["namespace"]
    if "namespace_key" not in spec:
        raise Failure(f"the service account of this run has no write on {catalog}.{namespace}, so it cannot load tables there")
    mode = spec["parameters"]["write_mode"]
    os.environ.update(settings(spec))
    fsspec.register_implementation("s3", NamespaceFiles, clobber=True)
    loaded = {}
    with open_database(spec["connection"]) as engine:
        tables = _find(engine, spec["parameters"]["tables"], mode)
        pipeline = dlt.pipeline(
            pipeline_name=spec["target"]["name"],
            dataset_name=namespace,
            destination=dlt.destinations.filesystem(credentials=_credentials(spec["namespace_key"])),
        )
        # One by one: dlt holds all rows of a table in memory while it writes them.
        for name, table in tables.items():
            say("loading", source=table.fullname, table=f"{namespace}.{name}")
            try:
                pipeline.run(_resource(engine, table, mode), table_format="iceberg", loader_file_format="parquet")
            except Exception as error:
                raise Failure(f"{table.fullname}: {_reason(error)}") from error
            rows = pipeline.last_trace.last_normalize_info.row_counts.get(name, 0)
            say("loaded", table=f"{namespace}.{name}", rows=rows)
            loaded[f"{namespace}.{name}"] = {"rows": rows}
    return {"tables": loaded}


def settings(spec: dict) -> dict[str, str]:
    """dlt's configuration, as environment variables."""
    catalog = spec["catalog"]
    return {
        # dlt adds the namespace to it.
        "DESTINATION__FILESYSTEM__BUCKET_URL": f"s3://{spec['namespace_key']['bucket']}",
        "ICEBERG_CATALOG__ICEBERG_CATALOG_NAME": catalog["name"],
        "ICEBERG_CATALOG__ICEBERG_CATALOG_TYPE": "rest",
        "ICEBERG_CATALOG__ICEBERG_CATALOG_CONFIG": json.dumps(
            {"type": "rest", "uri": catalog["uri"], "warehouse": catalog["warehouse"], "token": catalog["token"]}
        ),
        # dlt would repeat an append whose answer was lost, and so load its rows twice.
        "LOAD__RAISE_ON_MAX_RETRIES": "1",
        # A run depends on the tables as they are, not on what an earlier one left about them.
        "RESTORE_FROM_DESTINATION": "false",
        # It would put off SIGTERM until a table is loaded.
        "RUNTIME__INTERCEPT_SIGNALS": "false",
        "RUNTIME__DLTHUB_TELEMETRY": "false",
        "RUNTIME__LOG_LEVEL": "WARNING",
    }


def _credentials(key: dict) -> AwsCredentials:
    return AwsCredentials(
        aws_access_key_id=key["access_key_id"],
        aws_secret_access_key=key["secret_access_key"],
        aws_session_token=key["session_token"],
        region_name=key["region"],
        endpoint_url=key["endpoint"],
        s3_url_style="path" if key["path_style"] else "vhost",
    )


def _find(engine: Engine, names: list[str], mode: str) -> dict[str, Table]:
    """Each under its name in the catalog. If one of them cannot be loaded, none is."""
    found: dict[str, Table] = {}
    for name in names:
        table = reflect(engine, name)
        loaded_as = NamingConvention().normalize_table_identifier(table.name)
        if loaded_as in found:
            raise Failure(f"{found[loaded_as].fullname} and {table.fullname} would both be loaded into the table {loaded_as}")
        # dlt would append to it.
        if mode in MERGES and not table.primary_key.columns:
            raise Failure(f"{table.fullname} has no primary key, which {mode} tells its rows apart by")
        found[loaded_as] = table
    return found


def _resource(engine: Engine, table: Table, mode: str) -> DltResource:
    return sql_table(
        engine,
        table=table.name,
        schema=table.schema,
        backend="pyarrow",
        table_loader_class=EvenIfEmpty,
        table_adapter_callback=adapt,
        write_disposition={"disposition": "merge", "strategy": mode} if mode in MERGES else mode,
    )


def _reason(error: BaseException) -> str:
    """Without the names of the steps and jobs that dlt wraps it in."""
    while not isinstance(error, RESTError | ValidationError):
        cause = getattr(error, "client_exception", None) or error.__cause__
        if not cause:
            break
        error = cause
    return f"{type(error).__name__}: {error}"


class NamespaceFiles(S3FileSystem):
    """The storage as the namespace key opens it: the files of one namespace, and nothing of the bucket."""

    def makedirs(self, path: str, exist_ok: bool = False) -> None:
        """It would make the bucket. S3 has no folders."""

    async def _call_s3(self, method: str, *args: Any, **kwargs: Any) -> Any:
        try:
            return await super()._call_s3(method, *args, **kwargs)
        except PermissionError as error:
            # To a key that may not list the bucket, S3 answers 403 instead of 404 for a file that is not there.
            if method == "head_object":
                raise FileNotFoundError(kwargs["Key"]) from error
            raise


@promote.register(DecimalType)
def _(before: DecimalType, after: IcebergType) -> IcebergType:
    """PyIceberg's own rule lets the scale change too, after which other engines cannot read the table."""
    if isinstance(after, DecimalType) and before.scale == after.scale and before.precision <= after.precision:
        return after
    raise ResolveError(f"Cannot promote {before} to {after}")
