"""No-source repacking must preserve content from legacy compressed archives."""

import os
import shutil
import zipfile
from pathlib import Path
from xml.etree import ElementTree as ET

import pytest

from ehv_organizer.models import Manga
from ehv_organizer.packer import pack_manga


CONTENT = {"1.jpg": b"first image" * 100, "第二页.png": b"second image" * 100,
           "readme.txt": b"original notes\n"}


@pytest.fixture()
def legacy_manga(db_session, config):
    source = Path(config.get("paths.ehviewer_download")) / "legacy"
    source.mkdir(parents=True)
    for name, content in CONTENT.items():
        (source / name).write_bytes(content)
    manga = Manga(gid="ehv:303", title="Legacy", final_title="Legacy",
                  target_folder="Artist A", source_path=str(source),
                  status="packed", packed_path="Artist A/Legacy.cbz")
    db_session.add(manga)
    db_session.commit()
    return manga


def make_legacy_archive(manga, config, compression):
    root = Path(config.get("paths.kavita_library"))
    old = root / manga.packed_path
    old.parent.mkdir(parents=True)
    with zipfile.ZipFile(old, "w") as archive:
        archive.writestr("ComicInfo.xml", b"<ComicInfo><Title>Legacy</Title>"
                         b"<Gid>ehv:303</Gid></ComicInfo>",
                         compress_type=zipfile.ZIP_DEFLATED)
        for (name, content), method in zip(CONTENT.items(), compression):
            archive.writestr(name, content, compress_type=method)
    shutil.rmtree(manga.source_path)
    return root, old


def assert_rebuilt(path, expected_title="Legacy"):
    with zipfile.ZipFile(path) as archive:
        assert archive.testzip() is None
        assert archive.namelist() == ["ComicInfo.xml", *CONTENT]
        assert {name: archive.read(name) for name in CONTENT} == CONTENT
        assert all(archive.getinfo(name).compress_type == zipfile.ZIP_STORED
                   for name in CONTENT)
        assert archive.getinfo("ComicInfo.xml").compress_type == zipfile.ZIP_DEFLATED
        xml = ET.fromstring(archive.read("ComicInfo.xml"))
        assert xml.findtext("Title") == expected_title
        assert xml.findtext("Notes") == "Updated notes"


@pytest.mark.anyio
async def test_api_rebuilds_deflated_archive_after_source_deleted(
    client, db_session, config, legacy_manga,
):
    _, old = make_legacy_archive(legacy_manga, config, [zipfile.ZIP_DEFLATED] * 3)
    edit = await client.put(f"/api/manga/{legacy_manga.gid}",
                            json={"notes": "Updated notes"})
    assert edit.status_code == 200
    response = await client.post(f"/api/manga/{legacy_manga.gid}/pack")
    assert response.status_code == 200, response.text
    assert response.json()["rebuild"] is True
    assert response.json()["pages"] == 3
    assert response.json()["path"] == "Artist A/Legacy.cbz"
    detail = (await client.get(f"/api/manga/{legacy_manga.gid}")).json()
    assert detail["status"] == "packed"
    assert detail["packed_path"] == "Artist A/Legacy.cbz"
    assert detail["source_exists"] is False
    assert_rebuilt(old)


@pytest.mark.parametrize("compression", [
    pytest.param([zipfile.ZIP_DEFLATED] * 3, id="deflated"),
    pytest.param([zipfile.ZIP_STORED] * 3, id="stored"),
    pytest.param([zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED, zipfile.ZIP_STORED],
                 id="mixed"),
])
@pytest.mark.parametrize("move", [False, True], ids=["in-place", "move-and-rename"])
def test_rebuild_preserves_legacy_content_and_applies_current_metadata(
    db_session, config, legacy_manga, compression, move,
):
    root, old = make_legacy_archive(legacy_manga, config, compression)
    legacy_manga.notes = "Updated notes"
    legacy_manga.status = "organized"
    if move:
        legacy_manga.target_folder = "Artist B"
        legacy_manga.final_title = "Renamed"
    db_session.commit()

    result = pack_manga(db_session, legacy_manga.gid, root)

    assert result.success, result.error
    assert result.rebuild
    assert result.pages == 3
    expected_path = "Artist B/Renamed.cbz" if move else "Artist A/Legacy.cbz"
    assert result.path == expected_path
    assert_rebuilt(root / result.path, "Renamed" if move else "Legacy")
    db_session.refresh(legacy_manga)
    assert legacy_manga.status == "packed"
    assert legacy_manga.packed_path == expected_path
    assert not list(root.rglob("*.tmp"))
    if move:
        assert not old.exists()
        assert not old.parent.exists()


@pytest.mark.anyio
@pytest.mark.parametrize("failure", [
    "corrupt-content", "entry-write-failure", "publish-failure",
])
@pytest.mark.parametrize("move", [False, True], ids=["in-place", "new-path"])
async def test_failed_rebuild_keeps_old_archive_and_database_pointer(
    client, config, legacy_manga, monkeypatch, failure, move,
):
    root, old = make_legacy_archive(legacy_manga, config, [zipfile.ZIP_STORED] * 3)
    edit = {"notes": "Updated notes"}
    if move:
        edit["final_title"] = "Renamed"
    response = await client.put(f"/api/manga/{legacy_manga.gid}", json=edit)
    assert response.status_code == 200
    if failure == "corrupt-content":
        # Keep the ZIP directory valid but corrupt one stored payload: the
        # reader must detect its CRC mismatch before publishing a new CBZ.
        original = old.read_bytes()
        corrupted = original.replace(b"first image", b"worst image", 1)
        assert corrupted != original
        old.write_bytes(corrupted)
    elif failure == "entry-write-failure":
        original_writestr = zipfile.ZipFile.writestr

        def fail_entry_write(archive, name, data, *args, **kwargs):
            filename = name.filename if isinstance(name, zipfile.ZipInfo) else name
            if filename == "第二页.png":
                raise OSError("Simulated library disk full")
            return original_writestr(archive, name, data, *args, **kwargs)

        monkeypatch.setattr(zipfile.ZipFile, "writestr", fail_entry_write)
    else:
        publish = "link" if move else "replace"
        original_publish = getattr(os, publish)

        def fail_cbz_publish(src, dest, *args, **kwargs):
            if Path(dest).suffix == ".cbz":
                raise OSError("Simulated library write failure")
            return original_publish(src, dest, *args, **kwargs)

        monkeypatch.setattr(os, publish, fail_cbz_publish)
    before = old.read_bytes()

    response = await client.post(f"/api/manga/{legacy_manga.gid}/pack")

    assert response.status_code == 400
    assert old.read_bytes() == before
    assert not list(root.rglob("*.tmp"))
    assert list(root.rglob("*.cbz")) == [old]
    detail = (await client.get(f"/api/manga/{legacy_manga.gid}")).json()
    assert detail["status"] == "organized"
    assert detail["packed_path"] == "Artist A/Legacy.cbz"
    if failure != "corrupt-content":
        with zipfile.ZipFile(old) as archive:
            assert {name: archive.read(name) for name in CONTENT} == CONTENT


@pytest.mark.parametrize("move", [True, False], ids=["rename", "in-place"])
@pytest.mark.parametrize("with_source", [True, False], ids=["source", "no-source"])
def test_database_rejection_keeps_archive_through_scan_and_retry(
    db_session, config, legacy_manga, move, with_source,
):
    from sqlalchemy import text
    from ehv_organizer.scanner import scan_directory

    root, old = make_legacy_archive(legacy_manga, config, [zipfile.ZIP_DEFLATED] * 3)
    original = old.read_bytes()
    source = config.ehviewer_download_path / "303-Legacy"
    if with_source:
        source.mkdir()
        for name, data in CONTENT.items():
            (source / name).write_bytes(data)
        legacy_manga.source_path = str(source)
    legacy_manga.status = "organized"
    legacy_manga.notes = "Updated notes"
    if move:
        legacy_manga.final_title = "Renamed"
    db_session.commit()
    db_session.execute(text("""
        CREATE TRIGGER block_pack BEFORE UPDATE ON manga
        WHEN NEW.status = 'packed' BEGIN SELECT RAISE(ABORT, 'synthetic failure'); END
    """))
    db_session.commit()

    failed = pack_manga(db_session, legacy_manga.gid, root)
    assert not failed.success and "synthetic failure" in failed.error
    assert list(root.rglob("*.cbz")) == [old]
    assert old.read_bytes() == original
    assert legacy_manga.packed_path == "Artist A/Legacy.cbz"
    assert legacy_manga.status == "organized"
    db_session.execute(text("DROP TRIGGER block_pack"))
    db_session.commit()
    assert scan_directory(config, db_session).removed == 0

    result = pack_manga(db_session, legacy_manga.gid, root)
    assert result.success and result.rebuild == (not with_source)
    if with_source:
        assert {f.name: f.read_bytes() for f in source.iterdir()} == CONTENT
    with zipfile.ZipFile(root / result.path) as archive:
        assert {name: archive.read(name) for name in CONTENT} == CONTENT
        xml = ET.fromstring(archive.read("ComicInfo.xml"))
        assert xml.findtext("Title") == ("Renamed" if move else "Legacy")
        assert xml.findtext("Notes") == "Updated notes"
    assert list(root.rglob("*.cbz")) == [root / result.path]


def test_failure_to_remove_old_archive_reports_warning_after_commit(
    db_session, config, legacy_manga, monkeypatch,
):
    root, old = make_legacy_archive(legacy_manga, config, [zipfile.ZIP_STORED] * 3)
    original = old.read_bytes()
    legacy_manga.final_title = "Renamed"
    legacy_manga.notes = "Updated notes"
    legacy_manga.status = "organized"
    db_session.commit()
    original_unlink = Path.unlink

    def reject_old(path, **kwargs):
        if path == old:
            raise PermissionError("old file busy")
        return original_unlink(path, **kwargs)

    monkeypatch.setattr(Path, "unlink", reject_old)
    result = pack_manga(db_session, legacy_manga.gid, root)
    assert result.success and any("Legacy.cbz" in s for s in result.skipped)
    db_session.refresh(legacy_manga)
    assert legacy_manga.packed_path == "Artist A/Renamed.cbz"
    assert_rebuilt(root / legacy_manga.packed_path, "Renamed")
    assert old.read_bytes() == original


@pytest.mark.parametrize("move", [True, False])
def test_rollback_does_not_replace_another_writers_file(
    db_session, config, legacy_manga, monkeypatch, move,
):
    root, old = make_legacy_archive(legacy_manga, config, [zipfile.ZIP_STORED] * 3)
    original = old.read_bytes()
    dest = old.with_name("Renamed.cbz") if move else old
    legacy_manga.status = "organized"
    legacy_manga.final_title = dest.stem
    db_session.commit()

    def replace_before_rejection():
        other = root / "other.tmp"
        other.write_bytes(b"another writer")
        other.replace(dest)
        raise RuntimeError("commit failed")

    monkeypatch.setattr(db_session, "commit", replace_before_rejection)
    result = pack_manga(db_session, legacy_manga.gid, root)
    assert not result.success
    assert dest.read_bytes() == b"another writer"
    if move:
        assert old.read_bytes() == original
    else:
        backup, = root.rglob("*.bak")
        assert backup.read_bytes() == original
        assert backup.name in result.error
