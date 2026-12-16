"""Exercise the same progress snapshots and SSE messages the browser receives."""

import asyncio
import json

import pytest

from ehv_organizer.models import Manga
from ehv_organizer.scan_task import scan_task_manager


@pytest.fixture
def anyio_backend():
    return "asyncio"


async def read_terminal_event(client):
    response = await asyncio.wait_for(client.get("/api/progress/stream"), timeout=5)
    assert response.headers["content-type"].startswith("text/event-stream")
    events = [json.loads(line[6:]) for line in response.text.splitlines() if line.startswith("data: ")]
    snapshot = (await client.get("/api/scan/progress")).json()
    assert events[-1] == snapshot
    return snapshot


@pytest.mark.anyio
async def test_batch_pack_reports_partial_failure_and_success_on_both_channels(client, db_session, tmp_path):
    source = tmp_path / "source"
    source.mkdir()
    (source / "1.jpg").write_bytes(b"page")
    db_session.add(Manga(gid="ehv:42", title="Book", final_title="Book", target_folder="Artist",
                         source_path=str(source), status="organized"))
    db_session.commit()

    started = await client.post("/api/manga/batch-pack", json=["ehv:42", "ehv:50"])
    assert started.json()["status"] == "started"
    progress = await read_terminal_event(client)
    assert progress["status"] == "completed"
    assert progress["phase"] == "packing"
    assert progress["result"]["packed"] == 1
    assert progress["result"]["failed"] == 1
    assert "ehv:50" in progress["result"]["errors"][0]

    started = await client.post("/api/pack")
    assert started.json()["status"] == "started"
    progress = await read_terminal_event(client)
    assert progress["result"]["skipped_unchanged"] == 1
    assert progress["result"]["failed"] == 0
    assert progress["result"]["errors"] == []


@pytest.mark.anyio
async def test_failure_before_first_progress_keeps_task_phase_and_reason(client, monkeypatch):
    def fail(*args):
        raise RuntimeError("入库目录不可用")

    monkeypatch.setattr("ehv_organizer.packer.pack_batch", fail)
    started = await client.post("/api/pack")
    assert started.json()["status"] == "started"
    progress = await read_terminal_event(client)
    assert progress["status"] == "failed"
    assert progress["phase"] == "packing"
    assert progress["message"] == "入库目录不可用"
    assert progress["result"] == {}


@pytest.mark.anyio
@pytest.mark.parametrize("path", [
    "/api/scan", "/api/tags/fetch", "/api/manga/batch-organize", "/api/manga/batch-pack", "/api/pack",
])
async def test_start_rejected_by_manager_is_not_reported_as_started(client, monkeypatch, path):
    monkeypatch.setattr(scan_task_manager, "start", lambda *args, **kwargs: False)
    response = await client.post(path, json=["ehv:42"])
    assert response.json()["status"] == "error"
