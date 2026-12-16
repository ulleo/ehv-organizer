"""Status changes through the editor, tag translation sync and tag refresh."""

import json
import zipfile
from concurrent.futures import ThreadPoolExecutor
from threading import Event

import pytest
from sqlalchemy import event

from ehviewer_db_factory import create_ehviewer_db, create_manga_folder
from ehv_organizer.exhentai import ExhentaiResult
from ehv_organizer.models import Manga, Series, Tag, TagDefinition, manga_series
from ehv_organizer.packer import build_comicinfo, pack_batch, pack_manga
from ehv_organizer.scanner import fetch_tags_from_exhentai
from ehv_organizer.tag_sync import sync_tags_from_file, update_tag_definition


@pytest.fixture
def book(db_session, config):
    source = create_manga_folder(config.ehviewer_download_path, 42, "Book")
    manga = Manga(gid="ehv:42", title="Book", target_folder="Artist",
                  source_path=str(source), status="organized")
    db_session.add(manga)
    db_session.commit()
    return manga


@pytest.mark.anyio
async def test_editor_cannot_grant_packed(client, book):
    url = f"/api/manga/{book.gid}"
    response = await client.put(url, json={"status": "packed"})
    assert response.status_code == 200
    assert response.json()["status"] == "organized"
    assert response.json()["packed_path"] is None

    assert (await client.put(url, json={"status": "invalid"})).status_code == 422
    assert (await client.get(url)).json()["status"] == "organized"


@pytest.mark.anyio
@pytest.mark.parametrize("action", ["notes", "organize"])
async def test_edit_during_pack_commit_invalidates_archive(
    client, app, config, db_engine, book, action,
):
    gid = book.gid
    url = f"/api/manga/{gid}"
    publishing, writing = Event(), Event()

    def pack():
        with app.state.SessionLocal() as session:
            @event.listens_for(session, "after_flush")
            def hold_commit(*_):
                # SQLite still exposes the previous organized row to readers.
                publishing.set()
                assert writing.wait(timeout=5)

            return pack_manga(session, gid, config.kavita_library_path)

    with ThreadPoolExecutor(max_workers=1) as pool:
        future = pool.submit(pack)
        assert publishing.wait(timeout=5)

        @event.listens_for(db_engine, "before_cursor_execute")
        def allow_commit(conn, cursor, statement, parameters, context, executemany):
            if context.isupdate or statement == "BEGIN IMMEDIATE":
                writing.set()

        if action == "notes":
            response = await client.put(url, json={"notes": "new"})
        else:
            response = await client.post(f"{url}/organize")
        result = future.result(timeout=5)

    assert result.success, result.error
    assert response.status_code == 200
    saved = (await client.get(url)).json()
    if action == "notes":
        assert saved["notes"] == "new"
        with zipfile.ZipFile(config.kavita_library_path / result.path) as archive:
            assert b"<Notes>" not in archive.read("ComicInfo.xml")
    else:
        assert saved["target_folder"] == "_unknown"
    assert saved["packed_path"] == result.path
    assert saved["status"] == "organized"


@pytest.mark.anyio
async def test_old_editor_after_chapter_change_cannot_restore_packed(client, book, db_session):
    series = Series(name="Series")
    db_session.add(series)
    db_session.flush()
    db_session.execute(manga_series.insert().values(
        series_id=series.id, manga_gid=book.gid, chapter="1",
    ))
    db_session.commit()
    url = f"/api/manga/{book.gid}"
    old_path = (await client.post(f"{url}/pack")).json()["path"]
    old_form = {"title": book.title, "status": "packed"}
    assert (await client.put(url, json=old_form)).json()["status"] == "packed"
    response = await client.put(f"/api/series/{series.id}/reorder", json={
        "manga_order": [{"gid": book.gid, "chapter": "2"}],
    })
    assert response.status_code == 200
    assert (await client.put(url, json=old_form)).json()["status"] == "organized"
    saved = (await client.put(url, json={**old_form, "notes": "new"})).json()
    assert saved["notes"] == "new"
    assert saved["status"] == "organized"
    assert saved["packed_path"] == old_path
    assert saved["series"][0]["chapter"] == "2"


@pytest.mark.anyio
async def test_error_stays_visible_in_tree_until_editor_recovers_it(client, book):
    url = f"/api/manga/{book.gid}"
    for status in ("error", "organized"):
        saved = (await client.put(url, json={"status": status})).json()
        assert saved["status"] == status
        tree = (await client.get("/api/tree")).json()
        assert tree["stats"][status] == 1
        group = next(n for n in tree["root"]["children"] if n["name"] == book.target_folder)
        assert group["status"] == status
        assert [(m["gid"], m["status"]) for m in group["children"]] == [(book.gid, status)]


def test_translation_sync_marks_only_effective_changes_and_keeps_rebuild_path(db_session, config, book):
    artist = TagDefinition(namespace="artist", name="creator", display_name="旧译名")
    group = TagDefinition(namespace="group", name="group", display_name="![](a)团体")
    book.tags.append(Tag(tag_definition=artist))
    other = Manga(gid="ehv:43", title="Other", source_path=book.source_path, target_folder="Artist",
                  tags=[Tag(tag_definition=group)])
    pending = Manga(gid="ehv:44", title="Pending", source_path="", tags=[Tag(tag_definition=artist)])
    db_session.add_all([other, pending])
    db_session.commit()
    root = config.kavita_library_path
    for manga in (book, other):
        assert pack_manga(db_session, manga.gid, root).success
    old_path = book.packed_path
    original = (root / old_path).read_bytes()
    config.translations_path.write_text(json.dumps({
        "artist:creator": "新译名", "group:group": "![](b)团体",
    }), encoding="utf-8")

    result = sync_tags_from_file(config, db_session)
    assert result.updated == 2
    db_session.expire_all()
    assert (book.status, other.status, pending.status) == ("organized", "packed", "pending")
    assert book.packed_path == old_path
    assert (root / old_path).read_bytes() == original
    batch = pack_batch(db_session, [book.gid, other.gid], root)
    assert (batch.packed, batch.skipped_unchanged) == (1, 1)
    with zipfile.ZipFile(root / old_path) as archive:
        assert archive.read("ComicInfo.xml") == build_comicinfo(db_session, book)

    update_tag_definition(db_session, artist.id, "![](new)新译名")
    assert book.status == "packed"
    update_tag_definition(db_session, artist.id, "另一译名")
    assert book.status == "organized"


@pytest.mark.parametrize("numbered, expected", [(False, "organized"), (True, "packed")])
def test_fetch_changed_title_with_same_tags_checks_actual_output(
    db_session, config, tmp_path, monkeypatch, book, numbered, expected,
):
    if numbered:
        series = Series(name="Series")
        db_session.add(series)
        db_session.flush()
        db_session.execute(manga_series.insert().values(
            series_id=series.id, manga_gid=book.gid, chapter="1",
        ))
    export = tmp_path / "export.db"
    create_ehviewer_db(export, [{"gid": 42}], [])
    config.set("paths.ehviewer_database", str(export))
    assert pack_manga(db_session, book.gid, config.kavita_library_path).success
    monkeypatch.setattr("ehv_organizer.scanner.fetch_gallery_with_retry",
                        lambda *args: ExhentaiResult(title="Updated"))
    result = fetch_tags_from_exhentai(config, db_session, [book.gid])
    assert result.fetched == 1
    assert book.title == "Updated"
    assert book.status == expected
