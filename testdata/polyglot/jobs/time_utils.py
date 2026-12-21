"""Module docstring."""
import functools
from typing import TypeVar, overload


def to_iso_ms(ts: "datetime", *, sep: str = ":") -> str:
    """Formats a datetime as ISO 8601 UTC with milliseconds.

    Args:
        ts: the time.
    """


# Splits a list into chunks of a fixed size.
def _chunk(
    items: list[int],  # the items: all of them
    size: int = 10,
) -> "list[list[int]]":
    return []


# Caches the fetched page.
@functools.lru_cache(maxsize=None)
async def fetch_page(url: str, opts: dict = {"a": 1}): ...


@overload
def pick(x: int) -> int: ...
def pick(x):
    """Picks a value"""


class Retry(Exception, metaclass=type):
    """Raised when a job should run again."""

    def method(self):
        """Says how long to wait before the next run."""

    def _private(self):
        """Private methods stay out."""


def undocumented(a, b=lambda x: x): return a


#: Jobs that run every night.
NIGHTLY_JOBS = ("backup", "report")
T = TypeVar("T")


def main():
    """Entry points stay out."""


@deprecated("Use parse_iso instead.")
def parse_date(text):
    """Parses a date in the old day-first format."""
    return text


def to_epoch(value):
    """Converts a datetime to seconds since 1970.

    .. deprecated:: 2.1
       Use value.timestamp() directly.
    """
    return value
