"""Photo cache shared by the offline tools."""
import os
import threading
import time

from .config import asset_root
from .errors import JobError
from .fetch import download, new_client

_local = threading.local()


def fetch(uri: str) -> bytes:
    cache = asset_root() / "photo-cache"
    cache.mkdir(parents=True, exist_ok=True)
    f = cache / uri.rsplit("/", 1)[1][-150:]
    if f.exists():
        return f.read_bytes()
    if not hasattr(_local, "client"):
        _local.client = new_client()  # one kept-alive connection per thread
    for wait in (0.5, 10, 30, 60):  # Wikimedia answers bursts with 429
        time.sleep(wait)
        try:
            data = download(uri, client=_local.client)
            break
        except JobError as e:
            if not e.retryable or e.retry_after > 60:  # told to stay away: do not ask again now
                raise
            last = e
            print(f"retrying {uri.rsplit('/', 1)[1][:60]}: {e.args}", flush=True)
    else:
        raise last
    tmp = f.with_name(f"{f.name[-140:]}.{os.getpid()}.tmp")
    tmp.write_bytes(data)
    tmp.replace(f)
    return data
