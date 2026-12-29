class JobError(Exception):
    """A failure with a stable code that is safe to show to users."""

    def __init__(self, code: str, detail: str = "", *, retryable: bool = False, retry_after: int = 0):
        super().__init__(f"{code}: {detail}" if detail else code)
        self.code = code
        self.retryable = retryable
        self.retry_after = retry_after  # seconds the source asked us to wait


class JobCancelled(Exception):
    """The job was cancelled, or this worker no longer holds its lease."""
