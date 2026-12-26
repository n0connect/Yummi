"""The brain's log module: one sink, set up once by the entry points.

Log lines go to stderr. stdout belongs to the program's result (yummi-brain) or
to the MCP protocol (yummi-mcp-server), and is only written through ``emit``.
"""

from __future__ import annotations

import logging
import os
import re
import sys

from .errors import BrainError, Code, code_of

_ROOT = "yummi_brain"
_MAX_VALUE = 2000
_SECRET_VARS = ("YUMMI_BRAIN_MODEL_API_KEY", "YUMMI_EINO_MODEL_API_KEY", "YUMMI_WEB_SEARCH_API_KEY")
# What a credential looks like: the same patterns as in shared/secrets/secrets.go, held
# to the same samples by tests/test_errors_and_log.py.
_SHAPES = re.compile(
    r"\bsk-[a-z0-9_-]{16,}|\bgh[pousr]_[a-z0-9]{20,}|\bAKIA[0-9A-Z]{16}\b|\bbearer\s+[a-z0-9._~+/-]{16,}=*"
    r"|\beyJ[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]*"
    r"|\$(?:1|5|6|y|apr1)\$(?:[^\s'\":$]*\$)+[^\s'\":$]{16,}"
    r"|\$2[abxy]\$\d\d\$[a-z0-9./]{53}"
    r"|\$krb5(?:tgs|asrep|pa)\$[^\s'\"]+",
    re.IGNORECASE | re.ASCII,
)
_TAGS = {
    logging.DEBUG: ("DEBUG", "2"),
    logging.INFO: ("INFO", "36"),
    logging.WARNING: ("WARN", "33"),
    logging.ERROR: ("ERROR", "31"),
}


class _Formatter(logging.Formatter):
    def __init__(self, colour: bool) -> None:
        super().__init__("%(asctime)s %(message)s", "%Y-%m-%dT%H:%M:%S%z")
        self._colour = colour

    def format(self, record: logging.LogRecord) -> str:
        text = _clean(super().format(record))
        tag, colour = _TAGS.get(record.levelno, _TAGS[logging.ERROR])
        label = f"[ {tag} ]"
        return f"\033[{colour}m{label}\033[0m {text}" if self._colour else f"{label} {text}"


def _clean(text: str) -> str:
    """Hide secrets, cut long values, and escape what could forge a line."""
    for name in _SECRET_VARS:
        secret = os.getenv(name)
        if secret:
            text = text.replace(secret, "[redacted]")
    text = _SHAPES.sub("[redacted]", text)
    if len(text) > _MAX_VALUE:
        text = f"{text[:_MAX_VALUE]} …({len(text) - _MAX_VALUE} characters cut)"
    return "".join(c if c.isprintable() else c.encode("unicode_escape").decode() for c in text)


def setup(level: int = logging.INFO) -> None:
    logger = logging.getLogger(_ROOT)
    if logger.handlers:
        return
    handler = logging.StreamHandler(sys.stderr)
    handler.setFormatter(_Formatter(sys.stderr.isatty() and not os.getenv("NO_COLOR")))
    logger.addHandler(handler)
    logger.setLevel(level)
    logger.propagate = False


def get(name: str) -> logging.Logger:
    return logging.getLogger(name)


def failure(logger: logging.Logger, code: Code, err: BaseException | str, *, level: int = logging.WARNING) -> None:
    """Log a failure under its code. A coded error keeps the code of its origin."""
    if isinstance(err, BrainError):
        code = code_of(err)
    logger.log(level, "code=%s %s cause=%s", code.id, code.message, err)


def emit(text: str = "") -> None:
    """Write a part of the program's result to stdout."""
    sys.stdout.write(text + "\n")
    sys.stdout.flush()
