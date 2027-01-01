import json
import signal
import subprocess
import sys

import pytest


def run(text: str, *program: str) -> tuple[int, list[dict], str]:
    made = subprocess.run([sys.executable, *(program or ("-m", "runner"))], input=text, capture_output=True, text=True)
    return made.returncode, [json.loads(line) for line in made.stdout.splitlines()], made.stderr


@pytest.mark.parametrize(
    ("text", "reason"),
    [
        ('{"contract": 2}', "this image knows version 1 of the run contract, not 2"),
        ('{"token": "hidden"}', "the standard input holds no run spec"),
        ('{"token": "hidden", ', "the standard input holds no run spec"),
        ('["hidden"]', "the standard input holds no run spec"),
        ("", "the standard input holds no run spec"),
    ],
)
def test_a_run_spec_of_another_contract_is_refused(text, reason):
    assert run(text) == (1, [{"event": "result", "status": "error", "error": reason}], "")


def program(body: str) -> tuple[int, list[dict], str]:
    return run('{"contract": 1}', "-c", f"import os, sys\nfrom contract import Failure, run\n{body}\nsys.exit(run(work))")


def test_events_end_in_the_result():
    code, events, log = program("""
def work(spec, say):
    say("loaded", table="raw.orders", rows=2)
    return {"tables": {"raw.orders": {"rows": 2}}}
""")
    assert (code, log) == (0, "")
    assert events == [
        {"event": "loaded", "table": "raw.orders", "rows": 2},
        {"event": "result", "status": "ok", "result": {"tables": {"raw.orders": {"rows": 2}}}},
    ]


def test_what_a_library_prints_goes_to_the_log():
    code, events, log = program("""
def work(spec, say):
    print("printed")
    sys.stdout.flush()
    os.system("echo echoed")
""")
    assert (code, events) == (0, [{"event": "result", "status": "ok", "result": None}])
    assert log == "printed\nechoed\n"


def test_an_error_nobody_expected_ends_the_run_in_one_line():
    code, events, log = program("""
def work(spec, say):
    raise ValueError("first\\n  second " + "x" * 5000)
""")
    assert code == 1
    assert len(events) == 1 and events[0]["status"] == "error"
    assert events[0]["error"].startswith("ValueError: first second xxx") and len(events[0]["error"]) == 2000
    assert "Traceback" in log


def test_a_run_that_failed_can_tell_what_it_did():
    code, events, _ = program("""
def work(spec, say):
    raise Failure("one of two failed", {"tables": 1})
""")
    assert (code, events) == (1, [{"event": "result", "status": "error", "error": "one of two failed", "result": {"tables": 1}}])


def test_sigterm_stops_it_at_once():
    waiting = """
import time
from contract import run
def work(spec, say):
    say("waiting")
    time.sleep(60)
run(work)
"""
    with subprocess.Popen(
        [sys.executable, "-c", waiting], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE
    ) as process:
        process.stdin.write(b'{"contract": 1}')
        process.stdin.close()
        assert json.loads(process.stdout.readline()) == {"event": "waiting"}
        process.send_signal(signal.SIGTERM)
        assert process.wait(timeout=5) == 128 + signal.SIGTERM
        assert (process.stdout.read(), process.stderr.read()) == (b"", b"stopped\n")
