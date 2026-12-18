"""Exercise two offline copies. Only switch writers when the last one has exited."""
from contextlib import closing
from hashlib import sha256
import json
from pathlib import Path
import shutil
import sqlite3
import subprocess
import sys
from zipfile import ZipFile

import yaml
from fastapi.testclient import TestClient

from ehv_organizer.app import create_app
from ehv_organizer.packer import pack_batch, packable_gids
from ehv_organizer.scanner import scan_directory

from launch import launch_desktop
from sample import clone, read_db, seed


def records(root, filename):
    with read_db(root / filename) as db:
        assert db.execute("PRAGMA integrity_check").fetchall() == [("ok",)]
        assert db.execute("PRAGMA foreign_key_check").fetchall() == []
        books = db.execute("""
            SELECT gid, source_path, packed_path, status, title, title_japanese, final_title,
                   sub_title, notes, target_folder, is_special, token, url, category, language
            FROM manga ORDER BY gid
        """)
        return {
            "manga": [(gid, Path(path).relative_to(root), *fields) for gid, path, *fields in books],
            "series": db.execute("SELECT id,name,description,target_folder FROM series ORDER BY id").fetchall(),
            "members": db.execute("SELECT * FROM manga_series ORDER BY manga_gid,series_id").fetchall(),
            "tags": db.execute("""
                SELECT manga_gid,namespace,name,display_name,source,origin
                FROM tags t JOIN tag_definitions d ON t.tag_def_id=d.id ORDER BY manga_gid,t.id
            """).fetchall(),
        }


def test_switch_and_restore(tmp_path, monkeypatch):
    root = tmp_path.resolve()
    driver = root / ("workflow.exe" if sys.platform == "win32" else "workflow")
    subprocess.run(["go", "test", "-c", "-tags", "acceptance", "-o", driver, "./acceptance"],
                   cwd=Path(__file__).resolve().parents[1], check=True)
    for key in ("HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA"):
        monkeypatch.setenv(key, str(root))
    monkeypatch.chdir(root)
    source, old, new = root / "sample", root / "legacy", root / "desktop"
    seed(source)
    clone(source, old)
    clone(source, new)
    sources = {tree: protected(tree) for tree in (old, new)}
    original = records(old, "organizer.db")
    original_cbz = archives(new / "library", original)
    legacy = (new / "config.yaml", new / "organizer.db", new / "library")
    before = snapshot(*legacy, root / "before")
    proof = snapshot(*before, root / "proof")
    assert archives(proof[2], original) == original_cbz
    pristine = hashes(new)

    shutil.copytree(new / "library", new / "work-library")
    subprocess.run([driver, "-test.run=^TestImport$"], cwd=new, check=True)
    assert records(new, "work.db") == original
    assert (new / "work.db.backup").read_bytes() == (new / "organizer.db").read_bytes()
    launch_desktop(root)
    exercise_legacy(old)
    subprocess.run([driver, "-test.run=^TestOrganize$"], cwd=new, check=True)
    expected = records(old, "organizer.db")
    assert len(expected["manga"]) == 8 and all(row[3] == "packed" for row in expected["manga"])
    assert ("ehv:108", 42, "5-6", 9) in expected["members"]
    launch_desktop(root)
    assert expected == records(new, "work.db")
    actual = archives(new / "work-library", expected)
    assert actual == archives(old / "library", expected)
    assert actual["ehv:105"][1:] == original_cbz["ehv:105"][1:]
    assert actual["ehv:105"][0] != original_cbz["ehv:105"][0]
    for n in (101, 102, 103, 104, 107):
        assert actual[f"ehv:{n}"] == original_cbz[f"ehv:{n}"]

    # Keep post-switch data separately, including preferences and the whole shelf.
    settings = root / "Library/Application Support" if sys.platform == "darwin" else root
    work = (settings / "EHV Organizer/desktop.yaml", new / "work.db", new / "work-library")
    # Only the native app enables logging. Check the real WebView-to-Go call
    # after relaunch, without reading any user profile or sample payload.
    log = work[0].parent / "logs/activity.jsonl"
    events = [json.loads(line) for line in log.read_bytes().splitlines()]
    starts = {e["session"] for e in events if e["event"] == "app_start"}
    resumes = {e["session"] for e in events if e["event"] == "action"
               and e["data"]["name"] == "Resume" and e["data"]["outcome"] == "ok"}
    assert len(starts) == 2 and starts == resumes
    paths = yaml.safe_load(work[0].read_bytes())["paths"]
    assert (Path(paths["database"]), Path(paths["kavita_library"])) == work[1:]
    after = snapshot(*work, root / "after")
    assert archives(after[2], expected) == actual
    retire(*work, root / "retired-desktop")
    assert {name: digest for name, digest in hashes(new).items() if name != "work.db.backup"} == pristine

    # Simulate losing the complete original and restore it to the original paths.
    retire(*legacy, root / "retired-legacy")
    snapshot(*before, new)
    assert records(new, "organizer.db") == original
    assert archives(new / "library", original) == original_cbz
    restored = create_app(new / "config.yaml")
    try:
        with TestClient(restored) as client:
            assert client.get("/api/stats").json()["packed"] == 6
    finally:
        restored.state.engine.dispose()
    assert {tree: protected(tree) for tree in (old, new)} == sources


def hashes(root):
    return {p.relative_to(root).as_posix(): sha256(p.read_bytes()).digest()
            for p in root.rglob("*") if p.is_file()}


def protected(root):
    return hashes(root / "downloads"), (root / "export.db").read_bytes()


def archives(folder, rows):
    result = {}
    for gid, _, rel, *_ in rows["manga"]:
        if rel:
            with ZipFile(folder / rel) as cbz:
                assert cbz.namelist() == ["ComicInfo.xml", "2.jpg", "10.jpg"]
                result[gid] = [cbz.read(name) for name in cbz.namelist()]
                assert f"<Gid>{gid}</Gid>".encode() in result[gid][0]
    assert len(result) == len(list(folder.rglob("*.cbz")))
    return result


def exercise_legacy(root):
    app = create_app(root / "config.yaml")
    cfg = app.state.config

    def pack(success, skipped):
        with app.state.SessionLocal() as session:
            result = pack_batch(session, packable_gids(session), cfg.kavita_library_path,
                                download_root=cfg.ehviewer_download_path)
            assert (result.packed, result.skipped_unchanged, result.failed) == (success, skipped, 0), result

    try:
        with TestClient(app) as client:
            assert client.get("/api/manga", params={"search": "%_", "status": "packed"}).json()["total"] == 6
            assert len(client.get("/api/manga/ehv:101").json()["tags"]) == 8
            with app.state.SessionLocal() as session:
                scan = scan_directory(cfg, session)
                assert (scan.total, scan.removed, scan.stale_packed, scan.restored_packed) == (7, 0, 0, 0)
            pack(1, 6)
            client.put("/api/manga/ehv:108", json={
                "final_title": "新整理", "notes": "手记 & <补遗>",
                "tags": [{"namespace": "artist", "name": "alpha"}],
            }).raise_for_status()
            client.post("/api/manga/ehv:108/move", json={"target_folder": "作者"}).raise_for_status()
            client.post("/api/series/42/manga", json={"manga": [
                {"gid": "ehv:108", "chapter": "5-6"},
            ]}).raise_for_status()
            pack(1, 7)
            response = client.put("/api/manga/ehv:105", json={"final_title": "缺源重建"})
            assert response.json()["status"] == "organized"
            assert client.post("/api/manga/ehv:105/pack").json()["rebuild"]
            pack(0, 8)
    finally:
        app.state.engine.dispose()


def snapshot(config, database, library, dest):
    dest.mkdir(exist_ok=True)
    cfg, db, shelf = (dest / item.name for item in (config, database, library))
    assert not any(p.exists() or p.is_symlink() for p in (cfg, db, shelf))
    shutil.copyfile(config, cfg)
    shutil.copytree(library, shelf)
    with read_db(database) as src, closing(sqlite3.connect(db)) as out:
        src.backup(out)
        assert list(src.iterdump()) == list(out.iterdump())
        assert out.execute("PRAGMA integrity_check").fetchall() == [("ok",)]
        assert out.execute("PRAGMA foreign_key_check").fetchall() == []
    assert cfg.read_bytes() == config.read_bytes()
    assert hashes(shelf) == hashes(library)
    return cfg, db, shelf


def retire(config, database, library, dest):
    dest.mkdir()
    for item in (config, library, database):
        item.rename(dest / item.name)
    for suffix in ("-wal", "-shm", "-journal"):
        sidecar = database.with_name(database.name + suffix)
        if sidecar.exists():
            sidecar.rename(dest / sidecar.name)
