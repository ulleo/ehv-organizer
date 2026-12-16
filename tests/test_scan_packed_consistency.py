"""Scan reconciliation through temporary EhViewer/organizer databases and real CBZs."""

import sqlite3
import zipfile

import pytest

from ehv_organizer.models import Manga
from ehv_organizer.packer import pack_manga
from ehv_organizer.scanner import scan_directory
from ehviewer_db_factory import create_ehviewer_db, create_manga_folder


@pytest.fixture
def packed_scan_manga(tmp_path, config, db_session):
    create_manga_folder(config.ehviewer_download_path, 123, "Book", 1)
    export = tmp_path / "ehviewer.db"
    create_ehviewer_db(export, [{"gid": 123, "title": "Book", "simple_language": "JA"}],
                       [{"gid": 123, "female": "tag one, tag two"}])
    config.set("paths.ehviewer_database", str(export))
    config.set("paths.database", str(db_session.bind.url.database))
    config.save()
    scan_directory(config, db_session)
    manga = db_session.get(Manga, "ehv:123")
    manga.target_folder = "ArtistA"
    manga.status = "organized"
    db_session.commit()
    assert pack_manga(db_session, manga.gid, config.kavita_library_path).success
    return manga, export


def test_scan_language_change_marks_packed_stale(config, db_session, packed_scan_manga):
    manga, export = packed_scan_manga
    old_path = manga.packed_path
    with sqlite3.connect(export) as conn:
        conn.execute("UPDATE DOWNLOADS SET SIMPLE_LANGUAGE = 'EN'")

    result = scan_directory(config, db_session)

    assert result.stale_packed == 1
    assert manga.status == "organized"
    assert manga.packed_path == old_path
    with zipfile.ZipFile(config.kavita_library_path / old_path) as archive:
        assert b"<LanguageISO>ja</LanguageISO>" in archive.read("ComicInfo.xml")


def test_scan_new_tag_marks_packed_stale_on_first_scan(config, db_session, packed_scan_manga):
    manga, export = packed_scan_manga
    # Scan already loaded this relationship; importing by foreign key must still
    # be visible to the reconciliation performed in this same transaction.
    assert len(manga.tags) == 2
    with sqlite3.connect(export) as conn:
        conn.execute("UPDATE Gallery_Tags SET FEMALE = 'tag one, tag two, new tag'")

    result = scan_directory(config, db_session)

    assert result.stale_packed == 1
    assert manga.status == "organized"
    assert len(manga.tags) == 3


@pytest.mark.parametrize("initial_status", ["organized", "packed"])
def test_scan_requires_current_destination_even_when_xml_matches(
    config, db_session, packed_scan_manga, initial_status,
):
    manga, _ = packed_scan_manga
    old_path = manga.packed_path
    manga.target_folder = "ArtistB"
    manga.status = initial_status
    db_session.commit()

    result = scan_directory(config, db_session)

    assert manga.status == "organized"
    assert result.restored_packed == 0
    assert result.stale_packed == (initial_status == "packed")
    assert manga.packed_path == old_path
    assert (config.kavita_library_path / old_path).is_file()
    assert any("路径" in error for error in result.errors)


@pytest.mark.parametrize("initial_status", ["organized", "packed"])
@pytest.mark.parametrize("broken", ["unreadable", "missing-xml", "duplicate-xml", "case-variant"])
def test_scan_rejects_unreadable_or_ambiguous_metadata(
    config, db_session, packed_scan_manga, initial_status, broken,
):
    manga, _ = packed_scan_manga
    cbz = config.kavita_library_path / manga.packed_path
    with zipfile.ZipFile(cbz) as archive:
        xml = archive.read("ComicInfo.xml")
    if broken == "unreadable":
        cbz.write_bytes(b"not a zip")
    else:
        with zipfile.ZipFile(cbz, "w") as archive:
            archive.writestr("1.jpg", b"image")
            if broken != "missing-xml":
                archive.writestr("ComicInfo.xml", xml)
                if broken == "duplicate-xml":
                    with pytest.warns(UserWarning, match="Duplicate name"):
                        archive.writestr("ComicInfo.xml", xml)
                else:
                    archive.writestr("comicinfo.XML", xml)
    manga.status = initial_status
    db_session.commit()

    result = scan_directory(config, db_session)

    assert manga.status == "organized"
    assert result.restored_packed == 0
    assert result.stale_packed == (initial_status == "packed")
    assert any("元数据" in error for error in result.errors)


@pytest.mark.parametrize("statement", [
    "UPDATE DOWNLOADS SET CATEGORY = 4",
    "UPDATE DOWNLOADS SET TOKEN = 'new-token'",
    "UPDATE DOWNLOADS SET TITLE = 'Updated Book'",
])
def test_scan_output_metadata_changes_mark_packed_stale(
    config, db_session, packed_scan_manga, statement,
):
    manga, export = packed_scan_manga
    old_path = manga.packed_path
    with sqlite3.connect(export) as conn:
        conn.execute(statement)

    result = scan_directory(config, db_session)

    assert result.stale_packed == 1
    assert manga.status == "organized"
    assert manga.packed_path == old_path


def test_scan_unchanged_effective_metadata_remains_green(config, db_session, packed_scan_manga):
    manga, export = packed_scan_manga
    manga.final_title = "Chosen title"
    manga.url = "https://example.test/book"
    assert pack_manga(db_session, manga.gid, config.kavita_library_path).success
    original_cbz = (config.kavita_library_path / manga.packed_path).read_bytes()
    with sqlite3.connect(export) as conn:
        conn.execute("UPDATE Gallery_Tags SET FEMALE = 'tag two, tag one'")
        conn.execute("UPDATE DOWNLOADS SET TITLE = 'Source title', TOKEN = 'new-token'")

    for _ in range(2):
        result = scan_directory(config, db_session)
        assert result.stale_packed == 0
        assert result.restored_packed == 0
        assert manga.status == "packed"
    assert (config.kavita_library_path / manga.packed_path).read_bytes() == original_cbz


@pytest.mark.parametrize("suffix", [False, True])
def test_scan_restores_only_valid_current_archive(config, db_session, packed_scan_manga, suffix):
    manga, _ = packed_scan_manga
    if suffix:
        old_path = config.kavita_library_path / manga.packed_path
        manga.packed_path = "ArtistA/Book [ehv_123].cbz"
        old_path.rename(config.kavita_library_path / manga.packed_path)
    manga.status = "organized"
    db_session.commit()

    result = scan_directory(config, db_session)

    assert result.restored_packed == 1
    assert manga.status == "packed"
    assert scan_directory(config, db_session).stale_packed == 0


def test_scan_detects_historical_stale_metadata_without_source(
    config, db_session, packed_scan_manga,
):
    import shutil

    manga, _ = packed_scan_manga
    shutil.rmtree(manga.source_path)
    manga.notes = "Historical edit that did not mark stale"
    db_session.commit()

    result = scan_directory(config, db_session)

    assert result.stale_packed == 1
    assert result.removed == 0
    assert manga.status == "organized"
    assert db_session.get(Manga, manga.gid) is not None
    assert (config.kavita_library_path / manga.packed_path).is_file()


def test_scan_treats_damaged_compressed_metadata_as_stale(
    config, db_session, packed_scan_manga,
):
    import struct

    manga, _ = packed_scan_manga
    cbz = config.kavita_library_path / manga.packed_path
    with zipfile.ZipFile(cbz) as archive:
        header_offset = archive.getinfo("ComicInfo.xml").header_offset
    contents = bytearray(cbz.read_bytes())
    name_len, extra_len = struct.unpack_from("<HH", contents, header_offset + 26)
    # Set an invalid DEFLATE block type in the metadata payload.
    contents[header_offset + 30 + name_len + extra_len] = 0x07
    cbz.write_bytes(contents)

    result = scan_directory(config, db_session)

    assert result.stale_packed == 1
    assert manga.status == "organized"
    assert any("元数据无法读取" in error for error in result.errors)


@pytest.fixture
def anyio_backend():
    return "asyncio"


@pytest.mark.anyio
async def test_scan_and_batch_pack_complete_state_transition(
    packed_scan_manga, config, db_session, client,
):
    import asyncio

    manga, export = packed_scan_manga
    old_path = manga.packed_path
    with sqlite3.connect(export) as conn:
        conn.execute("UPDATE DOWNLOADS SET SIMPLE_LANGUAGE = 'EN'")

    async def wait_for_task():
        for _ in range(100):
            progress = (await client.get("/api/scan/progress")).json()
            if progress["status"] in {"completed", "failed"}:
                assert progress["status"] == "completed", progress
                return progress
            await asyncio.sleep(0.05)
        pytest.fail("background operation did not finish within five seconds")

    response = await client.post("/api/scan")
    assert response.json()["status"] == "started"
    progress = await wait_for_task()
    assert any("ComicInfo" in error for error in progress["errors"])
    detail = (await client.get(f"/api/manga/{manga.gid}")).json()
    assert detail["status"] == "organized"
    assert detail["packed_path"] == old_path
    tree = (await client.get("/api/tree")).json()
    assert tree["stats"]["packed"] == 0

    response = await client.post("/api/manga/batch-pack", json=[manga.gid])
    assert response.json()["status"] == "started"
    await wait_for_task()
    detail = (await client.get(f"/api/manga/{manga.gid}")).json()
    assert detail["status"] == "packed"
    with zipfile.ZipFile(config.kavita_library_path / detail["packed_path"]) as archive:
        assert b"<LanguageISO>en</LanguageISO>" in archive.read("ComicInfo.xml")

    response = await client.post("/api/scan")
    assert response.json()["status"] == "started"
    await wait_for_task()
    assert (await client.get(f"/api/manga/{manga.gid}")).json()["status"] == "packed"
    assert (await client.get("/api/tree")).json()["stats"]["packed"] == 1


@pytest.mark.parametrize('change', ['missing', 'different-xml'])
def test_batch_verifies_green_archives_even_without_a_rescan(
    config, db_session, packed_scan_manga, change,
):
    from ehv_organizer.packer import pack_batch

    manga, _ = packed_scan_manga
    library = config.kavita_library_path
    path = library / manga.packed_path
    with zipfile.ZipFile(path) as archive:
        previous = archive.read('ComicInfo.xml')
    if change == 'missing':
        path.unlink()
    else:
        with zipfile.ZipFile(path, 'w') as archive:
            archive.writestr('ComicInfo.xml', previous.replace(b'>ja<', b'>en<'))

    result = pack_batch(db_session, [manga.gid], library)
    assert (result.packed, result.skipped_unchanged, result.failed) == (1, 0, 0)
    with zipfile.ZipFile(path) as archive:
        assert archive.read('ComicInfo.xml') == previous
    assert pack_batch(db_session, [manga.gid], library).skipped_unchanged == 1
