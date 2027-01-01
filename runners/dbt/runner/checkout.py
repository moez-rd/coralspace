import os
import subprocess
import sys

from contract import Failure


def check_out(connection: dict, folder: str) -> str:
    """Puts the code of the ref in the folder and returns its commit."""
    url, ref = connection["fields"]["url"], connection["ref"]
    # Without the submodules: the token is for this repository only.
    cloned = _git(connection, "clone", "--quiet", "--depth=1", f"--branch={ref}", "--", url, folder)
    if cloned.returncode:
        raise Failure(f"cannot clone {url} at {ref}: {_reason(cloned.stderr)}")
    return _git(connection, "-C", folder, "rev-parse", "HEAD").stdout.strip()


def _git(connection: dict, *args: str) -> subprocess.CompletedProcess:
    url = connection["fields"]["url"]
    settings = {"advice.detachedHead": "false"}
    environment = {"PATH": os.environ["PATH"], "HOME": os.environ["HOME"], "GIT_TERMINAL_PROMPT": "0"}
    if token := connection.get("secret"):
        # In no argument and no file, and not in the environment of dbt, where the code of the repository could read it.
        environment |= {"USERNAME": connection["fields"]["username"], "TOKEN": token}
        # Only for this server, also if it sends on to another.
        settings[f"credential.{url}.helper"] = '!printf "username=%s\\npassword=%s\\n" "$USERNAME" "$TOKEN" #'
    environment["GIT_CONFIG_COUNT"] = str(len(settings))
    for number, (key, value) in enumerate(settings.items()):
        environment |= {f"GIT_CONFIG_KEY_{number}": key, f"GIT_CONFIG_VALUE_{number}": value}
    done = subprocess.run(["git", *args], env=environment, capture_output=True, text=True, stdin=subprocess.DEVNULL)
    sys.stderr.write(done.stderr)
    return done


def _reason(log: str) -> str:
    if "could not read Username" in log:
        return "the server asks for a token: the repository is not public, or not there"
    if "Authentication failed" in log:
        return "the server refused the username or the token"
    fatal = [line.removeprefix("fatal: ") for line in log.splitlines() if line.startswith("fatal: ")]
    return fatal[-1] if fatal else log
