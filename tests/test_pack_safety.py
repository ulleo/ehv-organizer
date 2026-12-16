"""Regression tests for publishing and repairing archives in a live library."""

import os
import zipfile
from pathlib import Path

import pytest
from sqlalchemy.orm import Session

from ehv_organizer.models import Manga
from ehv_organizer.packer import pack_batch, pack_manga, packed_problem


@pytest.fixture
def book(db_session, config):
    source = config.ehviewer_download_path / "1-Book"
    source.mkdir(parents=True)
    (source / "1.jpg").write_bytes(b"only page")
    manga = Manga(gid="ehv:1", title="Book", target_folder="Artist",
                  source_path=str(source), status="organized")
    db_session.add(manga)
    db_session.commit()
    return manga


@pytest.fixture
def library(config):
    return config.kavita_library_path


def add_neighbor(db, book, folder="Artist", title="Other"):
    neighbor = Manga(gid="ehv:2", title=title, target_folder=folder,
                     source_path=book.source_path, status="organized")
    db.add(neighbor)
    db.commit()
    return neighbor


@pytest.mark.parametrize("ignored", [None, ".hidden", "COMICINFO.XML", "subfolder"])
def test_empty_source_rebuild_keeps_old_pages(db_session, book, library, ignored):
    assert pack_manga(db_session, book.gid, library).success
    source = Path(book.source_path)
    (source / "1.jpg").unlink()
    if ignored == "subfolder":
        (source / ignored).mkdir()
        (source / ignored / "2.jpg").write_bytes(b"nested")
    elif ignored:
        (source / ignored).write_bytes(b"excluded")
    book.notes = "updated"
    db_session.commit()

    result = pack_batch(db_session, [book.gid], library)

    assert result.packed == 1 and result.failed == 0
    with zipfile.ZipFile(library / book.packed_path) as archive:
        assert archive.read("1.jpg") == b"only page"
        assert b"updated" in archive.read("ComicInfo.xml")
    assert packed_problem(db_session, book, library) is None


def test_no_payload_cannot_be_packed_or_verified(db_session, book, library):
    from ehv_organizer.packer import build_comicinfo

    (Path(book.source_path) / "1.jpg").unlink()
    assert not pack_manga(db_session, book.gid, library).success
    assert not list(library.rglob("*.cbz"))
    book.packed_path = "Artist/Book.cbz"
    book.status = "packed"
    db_session.commit()
    target = library / book.packed_path
    target.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(target, "w") as archive:
        archive.writestr("ComicInfo.xml", build_comicinfo(db_session, book))
    original = target.read_bytes()
    assert packed_problem(db_session, book, library)
    assert pack_batch(db_session, [book.gid], library).failed == 1
    assert book.status == "organized"
    assert target.read_bytes() == original


def test_unknown_xml_encoding_is_one_unsafe_archive_not_a_batch_error(db_session, book, library):
    assert pack_manga(db_session, book.gid, library).success
    other = add_neighbor(db_session, book)
    target = library / book.packed_path
    with zipfile.ZipFile(target, "w") as archive:
        archive.writestr("ComicInfo.xml", b'<?xml version="1.0" encoding="broken"?><ComicInfo/>')
        archive.writestr("1.jpg", b"old page")
    original = target.read_bytes()

    result = pack_batch(db_session, [book.gid, other.gid], library)

    assert (result.failed, result.packed) == (1, 1)
    assert book.gid in result.errors[0]
    assert target.read_bytes() == original
    assert book.status == "organized" and other.status == "packed"


@pytest.mark.parametrize("alias", ["softlink", "case"])
def test_missing_archive_reserves_its_filesystem_name(db_session, book, library, alias):
    assert pack_manga(db_session, book.gid, library).success
    original = library / book.packed_path
    original.unlink()
    folder = "Alias" if alias == "softlink" else "artist"
    if alias == "softlink":
        (library / folder).symlink_to(original.parent, target_is_directory=True)
    other = add_neighbor(db_session, book, folder, "Book")
    aliases = (library / folder).exists()

    assert pack_manga(db_session, other.gid, library).success
    suffix = " [ehv_2]" if aliases else ""
    assert other.packed_path == f"{folder}/Book{suffix}.cbz"
    assert not original.exists()
    assert pack_manga(db_session, book.gid, library).success


@pytest.mark.anyio
@pytest.mark.parametrize("location", ["inside-another-download", "parent", "link"])
async def test_api_cannot_publish_to_any_download_folder(app, client, config, book, location):
    downloads = config.ehviewer_download_path
    second = downloads / "2-Other"
    second.mkdir()
    if location == "inside-another-download":
        root = second
    elif location == "parent":
        root = downloads.parent
        # Redirect a generated folder to the download tree.
        (root / "Artist").symlink_to(downloads, target_is_directory=True)
    else:
        root = config.kavita_library_path
        root.mkdir()
        (root / "Artist").symlink_to(second, target_is_directory=True)
    app.state.config.set("paths.kavita_library", str(root))
    before = set(downloads.rglob("*"))

    response = await client.post(f"/api/manga/{book.gid}/pack")

    assert response.status_code == 400
    assert set(downloads.rglob("*")) == before
    assert (Path(book.source_path) / "1.jpg").read_bytes() == b"only page"


def during_write(monkeypatch, action):
    write = zipfile.ZipFile.write

    def intercept(archive, *args, **kwargs):
        result = write(archive, *args, **kwargs)
        action()
        return result

    monkeypatch.setattr(zipfile.ZipFile, "write", intercept)


@pytest.mark.parametrize("existing", [False, True])
def test_intervening_owner_is_never_replaced(db_session, book, library, monkeypatch, existing):
    target = library / "Artist/Book.cbz"
    if existing:
        assert pack_manga(db_session, book.gid, library).success
        book.status = "organized"
        db_session.commit()
    foreign = library.parent / "other.cbz"
    with zipfile.ZipFile(foreign, "w") as archive:
        archive.writestr("ComicInfo.xml", "<ComicInfo><Gid>ehv:99</Gid></ComicInfo>")
        archive.writestr("other.jpg", b"another work")
    original = foreign.read_bytes()
    during_write(monkeypatch, lambda: os.replace(foreign, target))

    result = pack_manga(db_session, book.gid, library)

    assert not result.success
    assert target.read_bytes() == original
    assert book.status == "organized"
    assert not list(library.rglob("*.tmp"))


@pytest.mark.parametrize("field", ["notes", "target_folder"])
def test_intervening_edit_preserves_last_archive_and_can_retry(
    db_session, db_engine, book, library, monkeypatch, field,
):
    assert pack_manga(db_session, book.gid, library).success
    old = library / book.packed_path
    original = old.read_bytes()
    book.status = "organized"
    book.notes = "first edit"
    db_session.commit()

    def edit():
        with Session(db_engine) as other:
            setattr(other.get(Manga, book.gid), field, "second edit")
            other.commit()

    with monkeypatch.context() as patch:
        during_write(patch, edit)
        result = pack_batch(db_session, [book.gid], library)

    assert result.failed == 1 and result.packed == 0
    db_session.refresh(book)
    assert getattr(book, field) == "second edit"
    assert book.status == "organized" and library / book.packed_path == old
    assert old.read_bytes() == original
    assert pack_manga(db_session, book.gid, library).success
    assert packed_problem(db_session, book, library) is None


@pytest.mark.anyio
@pytest.mark.parametrize("endpoint", ["/api/pack", "/api/manga/batch-pack"])
async def test_background_pack_cannot_write_to_download_root(
    app, client, book, config, endpoint,
):
    root = config.ehviewer_download_path
    app.state.config.set("paths.kavita_library", str(root))
    started = (await client.post(endpoint, json=[book.gid])).json()
    stream = await client.get("/api/progress/stream", params={"task_id": started["task_id"]})
    assert stream.status_code == 200
    snapshot = (await client.get("/api/scan/progress", params={"task_id": started["task_id"]})).json()
    assert snapshot["result"]["failed"] == 1
    assert not list(root.rglob("*.cbz"))
    assert not (root / "Artist").exists()


def test_intervening_file_after_publish_survives_rollback(db_session, book, library, monkeypatch):
    link = os.link
    target = library / "Artist/Book.cbz"

    def replace_after_publish(source, dest):
        link(source, dest)
        if dest == target:
            foreign = library / "other.tmp"
            foreign.write_bytes(b"external file")
            foreign.replace(dest)

    def reject_commit():
        raise RuntimeError("database rejected update")

    monkeypatch.setattr(os, "link", replace_after_publish)
    monkeypatch.setattr(db_session, "commit", reject_commit)
    result = pack_manga(db_session, book.gid, library)
    assert not result.success
    assert target.read_bytes() == b"external file"


def test_cleanup_issue_does_not_abort_batch_after_commit(db_session, book, library, monkeypatch):
    other = add_neighbor(db_session, book)
    unlink = Path.unlink

    def busy(path, *args, **kwargs):
        if path.suffix == ".tmp" and path.exists():
            raise PermissionError("busy")
        return unlink(path, *args, **kwargs)

    monkeypatch.setattr(Path, "unlink", busy)
    result = pack_batch(db_session, [book.gid, other.gid], library)
    assert result.packed == 2 and result.failed == 0
    assert len(result.warnings) == 2
    assert all("busy" in warning for warning in result.warnings)
