import base64
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest

from contract import Failure
from runner.checkout import check_out


@pytest.fixture
def server():
    """Starts servers that ask for a password or send on to another address, and keeps what they are sent."""
    started = []

    def start(sends_on_to: str = "") -> tuple[str, list]:
        heard = []

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                heard.append(self.headers["Authorization"])
                if sends_on_to:
                    self.send_response(302)
                    self.send_header("Location", sends_on_to + self.path)
                else:
                    self.send_response(401)
                    self.send_header("WWW-Authenticate", "Basic")
                self.end_headers()

            def log_message(self, *_):
                pass

        one = HTTPServer(("127.0.0.1", 0), Handler)
        threading.Thread(target=one.serve_forever, daemon=True).start()
        started.append(one)
        return f"http://127.0.0.1:{one.server_port}", heard

    yield start
    for one in started:
        one.shutdown()
        one.server_close()


def connection(url: str) -> dict:
    return {"fields": {"url": f"{url}/shop.git", "username": "ana"}, "secret": 'the "token" $HOME %s', "ref": "main", "path": ""}


def test_the_server_of_the_connection_gets_the_token(server, tmp_path):
    url, heard = server()
    with pytest.raises(Failure, match="the server refused the username or the token"):
        check_out(connection(url), str(tmp_path / "code"))
    assert heard[0] is None
    assert base64.b64decode(heard[1].removeprefix("Basic ")).decode() == 'ana:the "token" $HOME %s'


def test_a_server_that_it_sends_on_to_gets_no_token(server, tmp_path):
    other, heard = server()
    url, _ = server(sends_on_to=other)
    with pytest.raises(Failure, match="the server asks for a token"):
        check_out(connection(url), str(tmp_path / "code"))
    assert heard and not any(heard)
