import hashlib

import httpx
import pytest

from waddle.config import Limits
from waddle.errors import JobError
from waddle.fetch import download

URL = "https://upload.wikimedia.org/a.jpg"
SHA = hashlib.sha256(b"image").hexdigest()


def public(host, port, **kw):
    return [(2, 1, 6, "", ("208.80.154.240", port))]


def private(host, port, **kw):
    return [(2, 1, 6, "", ("10.0.0.5", port))]


def client(handler):
    return httpx.Client(transport=httpx.MockTransport(handler), follow_redirects=False)


def code(url=URL, sha=SHA, handler=lambda r: httpx.Response(200, content=b"image"), resolve=public, limits=Limits()):
    with pytest.raises(JobError) as e:
        download(url, sha, limits, client(handler), resolve)
    return e.value


def test_accepts_matching_or_first_seen_content():
    assert download(URL, None, client=client(lambda r: httpx.Response(200, content=b"image")), resolve=public) == b"image"
    assert download(URL, SHA, client=client(lambda r: httpx.Response(200, content=b"image")), resolve=public) == b"image"


@pytest.mark.parametrize("url", [
    "http://upload.wikimedia.org/a.jpg", "https://evil.example/a.jpg", "file:///etc/passwd",
    "https://upload.wikimedia.org:8443/a.jpg", "https://u:p@upload.wikimedia.org/a.jpg",
    "https://upload.wikimedia.org.evil.example/a.jpg",
])
def test_rejects_other_sources(url):
    assert code(url=url).code == "source_not_allowed"


def test_rejects_private_address():
    assert code(resolve=private).code == "source_not_allowed"


def test_redirect_target_is_checked():
    h = lambda r: httpx.Response(302, headers={"location": "http://169.254.169.254/latest"})
    assert code(handler=h).code == "source_not_allowed"


def test_redirect_loop_stops():
    assert code(handler=lambda r: httpx.Response(302, headers={"location": URL})).code == "source_unavailable"


def test_size_limit():
    assert code(limits=Limits(max_download_bytes=3)).code == "image_too_large"


def test_hash_mismatch():
    assert code(sha="0" * 64).code == "source_changed"


def test_server_errors_are_retryable_but_missing_is_not():
    assert code(handler=lambda r: httpx.Response(503)).retryable
    assert not code(handler=lambda r: httpx.Response(404)).retryable
