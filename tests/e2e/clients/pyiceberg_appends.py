"""Appends to NAMESPACE.rows through PROXY, and prints the appends that PyIceberg says have worked."""

import json
import os

import pyarrow as pa
from pyiceberg.catalog import Catalog, load_catalog

env = os.environ
name = f"{env['NAMESPACE']}.rows"


def attach(address: str) -> Catalog:
    return load_catalog(
        "lake",
        type="rest",
        uri=f"{address}/iceberg",
        warehouse=env["WAREHOUSE"],
        credential=f"{env['CLIENT_ID']}:{env['CLIENT_SECRET']}",
        **{"oauth2-server-uri": f"{env['SERVE']}/oauth/token"},
    )


schema = pa.schema([("id", pa.int64()), ("n", pa.int32())])
direct = attach(env["SERVE"])
direct.create_namespace(env["NAMESPACE"])
direct.create_table(name, schema)

worked = []
table = attach(env["PROXY"]).load_table(name)
for n in range(int(env["STATEMENTS"])):
    try:
        table.append(pa.table([[n * 10 + i for i in range(10)], [n] * 10], schema=schema))
        worked.append(n)
    except Exception as error:
        print(f"append {n}: {type(error).__name__}: {error}")
    table.refresh()
print(json.dumps(worked))
