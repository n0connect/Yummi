import logging
import re

from yummi_brain import log
from yummi_brain.errors import BrainError, Code, code_of


def test_every_code_is_unique_and_has_a_message():
    ids = [code.id for code in Code]
    assert len(ids) == len(set(ids))
    for code in Code:
        assert re.fullmatch(r"BR-[A-Z]{3}-\d{3}", code.id), code
        assert code.message.endswith("."), code


def test_code_of_an_uncoded_exception_is_unexpected():
    assert code_of(BrainError(Code.API_UNREACHABLE)) is Code.API_UNREACHABLE
    assert code_of(ValueError("x")) is Code.UNEXPECTED


def test_a_log_line_hides_secrets_and_cannot_be_forged(monkeypatch):
    monkeypatch.setenv("YUMMI_BRAIN_MODEL_API_KEY", "key-that-must-not-leak")
    record = logging.LogRecord(
        "yummi_brain", logging.WARNING, __file__, 1,
        "provider said key-that-must-not-leak\n[ ERROR ] forged %s", ("x" * 5000,), None,
    )
    line = log._Formatter(colour=False).format(record)
    assert "must-not-leak" not in line
    assert "\n" not in line
    assert line.startswith("[ WARN ] ")
    assert len(line) < 2100
