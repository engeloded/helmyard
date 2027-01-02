"""Calling the MCP tools without a server."""

from __future__ import annotations

import json

import pytest

from sessionbay_tasks.mcp_server import TaskTools
from tests.support import files_backend

_tools: list[TaskTools] = []


def use_tools(backend) -> TaskTools:
    _tools[:] = [TaskTools(backend.project, lambda: backend)]
    return _tools[0]


@pytest.fixture()
def mcp_backend(tasks_dir, checkout):
    backend = files_backend(tasks_dir, checkout=checkout, today="2026-06-27")
    use_tools(backend)
    yield backend
    _tools.clear()


def list_tools():
    return _tools[0].tools


def call_tool(name: str, arguments: dict):
    return _tools[0].call(name, arguments)


def result_data(result):
    assert len(result) == 1
    parsed = json.loads(result[0].text)
    assert parsed["ok"] is True, f"unexpected error: {parsed}"
    return parsed["data"]


def result_error(result) -> str:
    assert len(result) == 1
    parsed = json.loads(result[0].text)
    assert parsed["ok"] is False, f"expected error, got: {parsed}"
    return parsed["error"]
