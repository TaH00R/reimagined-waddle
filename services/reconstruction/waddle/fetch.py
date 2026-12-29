"""Download vetted inputs from allowlisted hosts only."""
import hashlib
import ipaddress
import os
import socket
import time
from urllib.parse import urljoin, urlsplit

import httpx

from .config import ALLOWED_IMAGE_HOSTS, Limits
from .errors import JobError

# Generic by default; operators can identify themselves with HTTP_USER_AGENT.
USER_AGENT = os.environ.get("HTTP_USER_AGENT") or "species-atlas-client/0.1"


def check_url(url: str, allowed=ALLOWED_IMAGE_HOSTS, resolve=socket.getaddrinfo) -> None:
    parts = urlsplit(url)
    if parts.scheme != "https" or parts.hostname not in allowed:
        raise JobError("source_not_allowed", parts.hostname or "")
    if parts.username or parts.password or parts.port not in (None, 443):
        raise JobError("source_not_allowed", "unexpected authority")
    try:
        infos = resolve(parts.hostname, 443, type=socket.SOCK_STREAM)
    except OSError as e:
        raise JobError("source_unavailable", "dns", retryable=True) from e
    if not all(ipaddress.ip_address(i[4][0]).is_global for i in infos):
        raise JobError("source_not_allowed", "non-public address")


def new_client() -> httpx.Client:
    return httpx.Client(timeout=15.0, headers={"User-Agent": USER_AGENT}, follow_redirects=False, trust_env=False)


def download(url: str, sha256: str | None = None, limits: Limits = Limits(), client=None, resolve=socket.getaddrinfo) -> bytes:
    """Fetch url. A known sha256 must match, so an input cannot change silently."""
    own = client is None
    client = client or new_client()
    deadline = time.monotonic() + limits.download_timeout_s
    try:
        for _ in range(4):
            check_url(url, resolve=resolve)
            with client.stream("GET", url) as r:
                if r.is_redirect:
                    url = urljoin(url, r.headers["location"])
                    continue
                if r.status_code != 200:
                    after = r.headers.get("retry-after", "")
                    raise JobError(
                        "source_unavailable",
                        f"http {r.status_code}",
                        retryable=r.status_code == 429 or r.status_code >= 500,
                        retry_after=int(after) if after.isdigit() else 0,
                    )
                buf = bytearray()
                for chunk in r.iter_bytes():
                    buf += chunk
                    if len(buf) > limits.max_download_bytes:
                        raise JobError("image_too_large", "bytes")
                    if time.monotonic() > deadline:
                        raise JobError("source_unavailable", "timeout", retryable=True)
            if sha256 and hashlib.sha256(buf).hexdigest() != sha256:
                raise JobError("source_changed", "content hash mismatch")
            return bytes(buf)
        raise JobError("source_unavailable", "too many redirects")
    except httpx.HTTPError as e:
        raise JobError("source_unavailable", type(e).__name__, retryable=True) from e
    finally:
        if own:
            client.close()
