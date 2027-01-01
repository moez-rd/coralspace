"""What docs/run-contract.md asks of a tool."""

import json
import os
import signal
import sys
import traceback
from collections.abc import Callable
from typing import Any, NoReturn

VERSION = 1
LONGEST_ERROR = 2000


class Failure(Exception):
    """Its text tells the user why the run failed. The result, if there is one, is what the run did all the same."""

    def __init__(self, reason: str, result: Any = None):
        super().__init__(reason)
        self.result = result


def run(work: Callable[[dict, Callable[..., None]], Any]) -> int:
    # Libraries print as they like, and only events may reach the standard output.
    events = os.fdopen(os.dup(sys.stdout.fileno()), "w", encoding="utf-8")
    os.dup2(sys.stderr.fileno(), sys.stdout.fileno())

    def say(event: str, **fields: Any) -> None:
        print(json.dumps({"event": event, **fields}), file=events, flush=True)

    signal.signal(signal.SIGTERM, _stop)
    try:
        result = work(_read_spec(), say)
    except Exception as error:
        reason = str(error) if isinstance(error, Failure) else f"{type(error).__name__}: {error}"
        if error.__cause__ or not isinstance(error, Failure):
            traceback.print_exc()
        result = error.result if isinstance(error, Failure) else None
        done = {} if result is None else {"result": result}
        say("result", status="error", error=" ".join(reason.split())[:LONGEST_ERROR], **done)
        return 1
    say("result", status="ok", result=result)
    return 0


def _read_spec() -> dict:
    try:
        spec = json.load(sys.stdin)
        version = spec["contract"]
    except (ValueError, KeyError, TypeError):
        # Without the parser's own message, which could quote a secret.
        raise Failure("the standard input holds no run spec") from None
    if version != VERSION:
        raise Failure(f"this image knows version {VERSION} of the run contract, not {version}")
    return spec


def _stop(*_: object) -> NoReturn:
    os.write(sys.stderr.fileno(), b"stopped\n")
    # At once: what is not committed yet must not be.
    os._exit(128 + signal.SIGTERM)
