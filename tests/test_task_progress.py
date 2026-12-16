"""Exercise the same progress snapshots and SSE messages the browser receives."""

import asyncio
import json
import sqlite3
import threading

import pytest

from ehv_organizer.models import Manga
from ehv_organizer.scan_task import ScanTaskManager, TaskStatus, scan_task_manager

TASK_PATHS = [
    "/api/scan", "/api/tags/fetch", "/api/manga/batch-organize", "/api/manga/batch-pack", "/api/pack",
]


@pytest.fixture
def anyio_backend():
    return "asyncio"


async def read_terminal_event(client, task_id=None):
    params = {"task_id": task_id} if task_id is not None else {}
    response = await asyncio.wait_for(client.get("/api/progress/stream", params=params), timeout=5)
    assert response.headers["content-type"].startswith("text/event-stream")
    events = [json.loads(line[6:]) for line in response.text.splitlines() if line.startswith("data: ")]
    if task_id is not None:
        assert all(event["task_id"] == task_id for event in events)
    snapshot = (await client.get("/api/scan/progress", params=params)).json()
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
    first = progress

    started = await client.post("/api/pack")
    assert started.json()["status"] == "started"
    progress = await read_terminal_event(client)
    assert progress["result"]["skipped_unchanged"] == 1
    assert progress["result"]["failed"] == 0
    assert progress["result"]["errors"] == []
    assert first["task_id"] != progress["task_id"]
    assert await read_terminal_event(client, first["task_id"]) == first


@pytest.mark.anyio
async def test_failure_before_first_progress_keeps_task_phase_and_reason(client, monkeypatch):
    def fail(*args, **kwargs):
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
@pytest.mark.parametrize("path", TASK_PATHS)
async def test_start_rejected_by_manager_is_not_reported_as_started(client, monkeypatch, path):
    monkeypatch.setattr(scan_task_manager, "start", lambda *args, **kwargs: False)
    response = await client.post(path, json=["ehv:42"])
    assert response.json()["status"] == "error"


@pytest.mark.anyio
@pytest.mark.parametrize("path", TASK_PATHS)
async def test_start_returns_same_task_id_as_snapshot_and_sse(client, config, path):
    config.ehviewer_download_path.mkdir()
    started = (await client.post(path, json=["ehv:42"])).json()
    assert started["status"] == "started"
    task_id = started.get("task_id")
    progress = await read_terminal_event(client, task_id)
    assert isinstance(task_id, str) and task_id
    assert progress["task_id"] == task_id
    assert progress["status"] == "completed"


@pytest.mark.anyio
async def test_unknown_task_does_not_fall_back_to_latest(client):
    for endpoint in ("/api/scan/progress", "/api/progress/stream"):
        response = await client.get(endpoint, params={"task_id": "expired"})
        assert response.status_code == 404


def test_active_reader_keeps_its_task_even_after_history_eviction(monkeypatch):
    # Drive completion explicitly to place all later tasks between two SSE reads.
    monkeypatch.setattr(threading.Thread, "start", lambda thread: None)
    manager = ScanTaskManager()
    first_id = manager.start(manager.complete)
    read = manager.watch(first_id)
    assert read().status == TaskStatus.RUNNING
    manager.complete({"failed": 1})
    for _ in range(17):
        manager.start(manager.complete)
        manager.complete({"failed": 0})
    with pytest.raises(KeyError):
        manager.watch(first_id)
    terminal = read()
    assert terminal.task_id == first_id
    assert terminal.status == TaskStatus.COMPLETED
    assert terminal.result == {"failed": 1}


@pytest.mark.anyio
async def test_scan_missing_directory_reports_failure(client, config):
    await client.post("/api/scan")
    progress = await read_terminal_event(client)
    assert progress["status"] == "failed"
    assert str(config.ehviewer_download_path) in progress["message"]


@pytest.mark.anyio
async def test_scan_commit_failure_overrides_diagnostics_and_discards_counts(client, config, monkeypatch):
    for folder in ("1-Book", "invalid", "bad", "other"):
        (config.ehviewer_download_path / folder).mkdir(parents=True)

    def fail_commit(session):
        raise RuntimeError("无法提交扫描事务")

    with monkeypatch.context() as patch:
        patch.setattr("sqlalchemy.orm.Session.commit", fail_commit)
        await client.post("/api/scan")
        progress = await read_terminal_event(client)
    assert progress["status"] == "failed"
    assert "无法提交扫描事务" in progress["message"]
    for key in ("new", "updated", "removed", "stale_packed", "restored_packed"):
        assert progress["result"].get(key, 0) == 0
    with sqlite3.connect(config.database_path) as db:
        assert db.execute("SELECT count(*) FROM manga").fetchone() == (0,)

    # The same degraded import with invalid folders can still commit successfully.
    await client.post("/api/scan")
    progress = await read_terminal_event(client)
    assert progress["status"] == "completed"
    assert progress["result"]["new"] == 1
    assert len(progress["result"]["errors"]) >= 4


@pytest.mark.anyio
async def test_thread_start_failure_records_reason_and_releases_slot(client, config, monkeypatch):
    config.ehviewer_download_path.mkdir()

    def fail_start(thread):
        raise RuntimeError("无法创建线程")

    with monkeypatch.context() as patch:
        patch.setattr(threading.Thread, "start", fail_start)
        response = (await client.post("/api/scan")).json()
    assert response["status"] == "error"
    assert "无法创建线程" in response["message"]
    progress = await read_terminal_event(client)
    assert progress["status"] == "failed"
    assert "无法创建线程" in progress["message"]
    assert response["task_id"] == progress["task_id"]

    retry = (await client.post("/api/scan")).json()
    assert retry["status"] == "started"
    assert (await read_terminal_event(client, retry["task_id"]))["status"] == "completed"
    assert await read_terminal_event(client, progress["task_id"]) == progress
