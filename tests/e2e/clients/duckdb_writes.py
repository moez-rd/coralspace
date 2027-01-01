"""Writes into NAMESPACE.rows through PROXY, and prints the statements that DuckDB says have worked."""

import json
import os

import duckdb

env = os.environ
table = f"lake.{env['NAMESPACE']}.rows"


def attach(address: str) -> duckdb.DuckDBPyConnection:
    db = duckdb.connect(config={"extension_directory": "/app/extensions"})
    for extension in ("httpfs", "avro", "iceberg"):
        db.load_extension(extension)
    db.sql(
        f"CREATE SECRET account (TYPE iceberg, CLIENT_ID '{env['CLIENT_ID']}', CLIENT_SECRET '{env['CLIENT_SECRET']}', "
        f"OAUTH2_SERVER_URI '{env['SERVE']}/oauth/token')"
    )
    db.sql(f"ATTACH '{env['WAREHOUSE']}' AS lake (TYPE iceberg, ENDPOINT '{address}/iceberg', SECRET account)")
    return db


with attach(env["SERVE"]) as db:
    db.sql(f"CREATE SCHEMA lake.{env['NAMESPACE']}")
    db.sql(f"CREATE TABLE {table} (id BIGINT, v BIGINT, n INTEGER)")
    if env["KIND"] == "merge":
        db.sql(f"INSERT INTO {table} SELECT range, 0, -1 FROM range(100)")

worked = []
with attach(env["PROXY"]) as db:
    for n in range(int(env["STATEMENTS"])):
        try:
            if env["KIND"] == "insert":
                db.sql(f"INSERT INTO {table} SELECT {n} * 10 + range, 1, {n} FROM range(10)")
            else:
                db.sql(f"""
                    MERGE INTO {table} AS old
                    USING (SELECT ({n} * 10 + range) % 100 AS id FROM range(10) UNION ALL SELECT 1000 + {n}) AS new
                    ON old.id = new.id
                    WHEN MATCHED THEN UPDATE SET v = old.v + 1, n = {n}
                    WHEN NOT MATCHED THEN INSERT VALUES (new.id, 1, {n})
                """)
            worked.append(n)
        except duckdb.Error as error:
            print(f"statement {n}: {error}")
print(json.dumps(worked))
