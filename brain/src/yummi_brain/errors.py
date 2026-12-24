"""The brain's error module: every failure path carries a registered code.

A code is a stable identifier (it stands in logs and support conversations and
is never renamed) and the message a person sees. The technical text of the
underlying exception is only for the log.
"""

from __future__ import annotations

from enum import Enum


class Code(Enum):
    CONFIG_MISSING = ("BR-CFG-001", "A required setting is missing. Set it in .yummi.conf.")
    PERSONA_SKIPPED = ("BR-CFG-002", "A persona file could not be used and was skipped.")
    API_UNREACHABLE = ("BR-API-001", "The orchestrator cannot be reached. Check that Yummi is running.")
    API_REJECTED = ("BR-API-002", "The orchestrator refused the request.")
    API_REPLY_INVALID = ("BR-API-003", "The orchestrator sent an answer that cannot be read.")
    MODEL_CALL_FAILED = ("BR-LLM-001", "The model could not be reached or did not answer.")
    PLAN_UNREADABLE = ("BR-LLM-002", "The model's plan could not be read. The goal is worked on as one step.")
    TOOL_FAILED = ("BR-TLS-001", "A Yummi tool did not answer. The run goes on without its result.")
    STEP_BUDGET = ("BR-RUN-001", "The step budget ran out before the goal was reached.")
    UNEXPECTED = ("BR-GEN-001", "An unexpected error ended the run. The log has the details.")

    def __init__(self, identifier: str, message: str) -> None:
        self.id = identifier
        self.message = message


class BrainError(RuntimeError):
    """A coded failure. str() is the technical text, for the log and the model."""

    def __init__(self, code: Code, detail: str = "") -> None:
        super().__init__(detail or code.message)
        self.code = code


def code_of(err: BaseException) -> Code:
    return err.code if isinstance(err, BrainError) else Code.UNEXPECTED
