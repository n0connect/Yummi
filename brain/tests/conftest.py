"""Shared pytest fixtures and helpers for yummi-brain tests."""

from __future__ import annotations

from langchain_core.language_models.fake_chat_models import GenericFakeChatModel


class FakeToolCallingModel(GenericFakeChatModel):
    """Minimal chat model stub that accepts LangChain bind_tools calls."""

    def bind_tools(self, tools, **kwargs):  # noqa: ANN001, ANN003
        return self
