from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory

from dlt.sources.sql_database.arrow_helpers import row_tuples_to_arrow
from dlt.sources.sql_database.helpers import TableLoader
from sqlalchemy import URL, Engine, MetaData, Table, Text, cast, create_engine, func, types
from sqlalchemy.dialects.postgresql import ARRAY, DOMAIN
from sqlalchemy.exc import NoSuchTableError

from runner.contract import Failure

# libpq looks for none by itself.
SYSTEM_CAS = "/etc/ssl/certs/ca-certificates.crt"
# Of a decimal in Iceberg.
MOST_DIGITS = 38


@contextmanager
def open_database(connection: dict) -> Iterator[Engine]:
    fields = connection["fields"]
    address = URL.create(
        "postgresql+psycopg",
        username=fields["user"],
        password=connection.get("secret"),
        host=fields["host"],
        port=fields["port"],
        database=fields["database"],
    )
    with TemporaryDirectory() as folder:
        tls = {"sslmode": fields["sslmode"]}
        if ca := fields.get("ca"):
            tls["sslrootcert"] = f"{folder}/ca.pem"
            Path(tls["sslrootcert"]).write_text(ca)
        elif fields["sslmode"] == "verify-full":
            tls["sslrootcert"] = SYSTEM_CAS
        engine = create_engine(address, connect_args={**tls, "connect_timeout": 15, "application_name": "coralspace"})
        try:
            yield engine
        finally:
            engine.dispose()


def reflect(engine: Engine, name: str) -> Table:
    schema, _, table = name.rpartition(".")
    try:
        return Table(table, MetaData(), schema=schema or "public", autoload_with=engine)
    except NoSuchTableError:
        raise Failure(f"the database has no table {schema or 'public'}.{table} that its user may read") from None


class _Written(types.TypeDecorator):
    """Has PostgreSQL write the values as text, for types that Iceberg does not have."""

    impl = Text
    cache_ok = True

    def column_expression(self, column):
        return cast(column, Text)


class _WrittenAsJSON(types.TypeDecorator):
    impl = Text
    cache_ok = True

    def column_expression(self, column):
        return cast(func.to_json(column), Text)


class EvenIfEmpty(TableLoader):
    """Yields no rows, but the columns, for a table without rows, so that the catalog gets the table."""

    def _load_rows(self, query, backend_kwargs):
        empty = True
        for rows in super()._load_rows(query, backend_kwargs):
            empty = False
            yield rows
        if empty:
            yield row_tuples_to_arrow([], columns=self.columns, tz="UTC")


def adapt(table: Table) -> None:
    for column in table.columns:
        # A table of Iceberg takes no new column that is required, and keeps one that the source dropped.
        column.nullable = not column.primary_key
        kind = column.type
        while isinstance(kind, DOMAIN):
            kind = kind.data_type
        column.type = _loaded_as(kind)


def _loaded_as(kind: types.TypeEngine) -> types.TypeEngine:
    match kind:
        case ARRAY():
            return _WrittenAsJSON()
        case types.Numeric(precision=int(digits)) if digits > MOST_DIGITS:
            return _Written()
        case types.Time(timezone=True):
            return _Written()
        case types.Integer() | types.Numeric() | types.Float() | types.Boolean() | types.LargeBinary():
            return kind
        case types.Date() | types.Time() | types.DateTime():
            return kind
    return _Written()
