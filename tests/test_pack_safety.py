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

    def replace_after_publish(source, dest, **kwargs):
        link(source, dest, **kwargs)
        if dest.name == target.name:
            foreign = library / "other.tmp"
            foreign.write_bytes(b"external file")
            foreign.replace(target)

    def reject_commit():
        raise RuntimeError("database rejected update")

    monkeypatch.setattr(os, "link", replace_after_publish)
    monkeypatch.setattr(db_session, "commit", reject_commit)
    result = pack_manga(db_session, book.gid, library)
    assert not result.success
    assert target.read_bytes() == b"external file"


def test_cleanup_issue_does_not_abort_batch_after_commit(db_session, book, library, monkeypatch):
    other = add_neighbor(db_session, book)
    unlink = os.unlink

    def busy(path, *args, **kwargs):
        if Path(path).suffix == ".tmp":
            raise PermissionError("busy")
        return unlink(path, *args, **kwargs)

    monkeypatch.setattr(os, "unlink", busy)
    result = pack_batch(db_session, [book.gid, other.gid], library)
    assert result.packed == 2 and result.failed == 0
    assert len(result.warnings) == 2
    assert all("busy" in warning for warning in result.warnings)


@pytest.mark.parametrize("move", [True, False])
@pytest.mark.parametrize("replacement", [True, False])
def test_publish_lost_during_successful_commit_preserves_retry(
    db_session, book, library, config, monkeypatch, move, replacement,
):
    from ehv_organizer.scanner import scan_directory

    assert pack_manga(db_session, book.gid, library).success
    old = library / book.packed_path
    original = old.read_bytes()
    (Path(book.source_path) / "1.jpg").unlink()
    Path(book.source_path).rmdir()
    book.status = "organized"
    book.notes = "updated"
    if move:
        book.final_title = "New"
    db_session.commit()
    target = old.with_name("New.cbz") if move else old
    commit = db_session.commit

    def interfere():
        patch.setattr(db_session, "commit", commit)
        commit()
        if replacement:
            foreign = library / "foreign.tmp"
            foreign.write_bytes(b"other work")
            foreign.replace(target)
        else:
            target.unlink()

    with monkeypatch.context() as patch:
        patch.setattr(db_session, "commit", interfere)
        result = pack_manga(db_session, book.gid, library)

    assert not result.success
    assert scan_directory(config, db_session).removed == 0
    db_session.refresh(book)
    assert book.status == "organized"
    assert (library / book.packed_path).read_bytes() == original
    if replacement:
        assert target.read_bytes() == b"other work"
    assert pack_manga(db_session, book.gid, library).success
    assert packed_problem(db_session, book, library) is None
    if replacement:
        assert target.read_bytes() == b"other work"
    with zipfile.ZipFile(library / book.packed_path) as archive:
        assert archive.read("1.jpg") == b"only page"
        assert b"updated" in archive.read("ComicInfo.xml")
    assert not list(library.rglob("*.bak"))


@pytest.mark.parametrize("pointer", ["Artist/Book.cbz", None, "Artist/Previous.cbz"])
def test_source_only_text_cannot_replace_pages(db_session, book, library, pointer):
    assert pack_manga(db_session, book.gid, library).success
    source = Path(book.source_path)
    (source / "1.jpg").unlink()
    (source / "readme.txt").write_bytes(b"notes")
    book.notes = "changed"
    book.packed_path = pointer
    db_session.commit()

    result = pack_batch(db_session, [book.gid], library)

    assert result.packed == 1
    with zipfile.ZipFile(library / book.packed_path) as archive:
        assert archive.read("1.jpg") == b"only page"
        assert b"changed" in archive.read("ComicInfo.xml")
    assert (source / "readme.txt").read_bytes() == b"notes"


def test_missing_old_path_cannot_supply_foreign_content(db_session, book, library, monkeypatch):
    from ehv_organizer import packer

    old = library / "Artist/Old.cbz"
    book.packed_path = "Artist/Old.cbz"
    db_session.commit()
    (Path(book.source_path) / "1.jpg").unlink()
    write = packer._write_archive

    def arrive(*args, **kwargs):
        with zipfile.ZipFile(old, "w") as archive:
            archive.writestr("ComicInfo.xml", "<ComicInfo><Gid>ehv:99</Gid></ComicInfo>")
            archive.writestr("99.jpg", b"other work")
        return write(*args, **kwargs)

    monkeypatch.setattr(packer, "_write_archive", arrive)
    result = pack_manga(db_session, book.gid, library)
    assert not result.success
    assert list(library.rglob("*.cbz")) == [old]
    with zipfile.ZipFile(old) as archive:
        assert archive.read("99.jpg") == b"other work"


def test_new_reservation_while_writing_blocks_publication(
    db_session, db_engine, book, library, monkeypatch,
):
    def reserve():
        with Session(db_engine) as other:
            other.add(Manga(gid="ehv:2", title="Other", source_path="missing", packed_path="Artist/Book.cbz"))
            other.commit()

    during_write(monkeypatch, reserve)
    result = pack_manga(db_session, book.gid, library)
    assert not result.success
    assert not list(library.rglob("*.cbz"))
    assert not book.packed_path
    assert db_session.get(Manga, "ehv:2").packed_path == "Artist/Book.cbz"


def test_cyclic_library_entry_is_isolated(db_session, book, library):
    library.mkdir(exist_ok=True)
    (library / "Loop").symlink_to("Loop", target_is_directory=True)
    other = add_neighbor(db_session, book, "Loop")
    other.packed_path = "Loop/Other.cbz"
    other.status = "packed"
    db_session.commit()

    assert pack_manga(db_session, book.gid, library).success
    result = pack_batch(db_session, [other.gid, book.gid], library)
    assert (result.failed, result.skipped_unchanged) == (1, 1)
    assert other.status == "organized"


def test_lzma_error_is_isolated(db_session, book, library, monkeypatch):
    from lzma import LZMAError

    assert pack_manga(db_session, book.gid, library).success
    other = add_neighbor(db_session, book)
    target = library / book.packed_path
    original = target.read_bytes()
    read = zipfile.ZipFile.read

    def corrupted(archive, entry, *args, **kwargs):
        if Path(archive.filename) == target:
            raise LZMAError("Corrupt input data")
        return read(archive, entry, *args, **kwargs)

    monkeypatch.setattr(zipfile.ZipFile, "read", corrupted)
    result = pack_batch(db_session, [book.gid, other.gid], library)
    assert (result.failed, result.packed) == (1, 1)
    assert book.status == "organized" and other.status == "packed"
    assert target.read_bytes() == original


def test_last_moment_replacement_survives_publication(db_session, book, library, monkeypatch):
    assert pack_manga(db_session, book.gid, library).success
    dest = library / book.packed_path
    replace = os.replace
    book.notes = "updated"
    db_session.commit()

    def swap(source, target, **kwargs):
        if dest.name in (source.name, target.name):
            foreign = library / "other.tmp"
            foreign.write_bytes(b"new owner")
            replace(foreign, dest)
        replace(source, target, **kwargs)

    monkeypatch.setattr(os, "replace", swap)
    result = pack_manga(db_session, book.gid, library)
    assert not result.success
    assert dest.read_bytes() == b"new owner"
    assert book.status == "organized"


def test_changed_directory_alias_does_not_redirect_publication(
    db_session, book, library, monkeypatch,
):
    first, second = library / "First", library / "Second"
    first.mkdir(parents=True)
    second.mkdir()
    alias = library / "Artist"
    alias.symlink_to(first, target_is_directory=True)

    def switch():
        alias.unlink()
        alias.symlink_to(second, target_is_directory=True)

    during_write(monkeypatch, switch)
    assert not pack_manga(db_session, book.gid, library).success
    assert not list(library.rglob("*.cbz"))
    assert not list(library.rglob("*.tmp"))


def test_no_hardlinks_does_not_displace_old_archive(db_session, book, library, monkeypatch):
    assert pack_manga(db_session, book.gid, library).success
    old = library / book.packed_path
    original = old.read_bytes()

    def unsupported(*args, **kwargs):
        raise OSError("hard links unsupported")

    monkeypatch.setattr(os, "link", unsupported)
    for title in ("Book", "Renamed"):
        book.final_title = title
        book.status = "organized"
        db_session.commit()
        result = pack_manga(db_session, book.gid, library)
        assert not result.success and "硬链接" in result.error
        assert old.read_bytes() == original
        assert library / book.packed_path == old
        assert not list(library.rglob("*.tmp"))


@pytest.mark.parametrize("with_gid", [False, True])
@pytest.mark.parametrize("collision", ["during-publish", "during-rollback"])
def test_displaced_backup_can_be_retried_after_a_name_is_taken(
    db_session, book, library, config, monkeypatch, collision, with_gid,
):
    from ehv_organizer.scanner import scan_directory

    assert pack_manga(db_session, book.gid, library).success
    dest = library / book.packed_path
    original = dest.read_bytes()
    (Path(book.source_path) / "1.jpg").unlink()
    Path(book.source_path).rmdir()
    book.status = "organized"
    book.notes = "new note"
    db_session.commit()
    link, commit = os.link, db_session.commit

    def take_name():
        foreign = library / "foreign.tmp"
        with zipfile.ZipFile(foreign, "w") as archive:
            if with_gid:
                archive.writestr("ComicInfo.xml", "<ComicInfo><Gid>ehv:99</Gid></ComicInfo>")
            archive.writestr("99.jpg", b"new owner")
        foreign.replace(dest)

    def intercept_link(source, target, *args, **kwargs):
        if target.name == dest.name and source.suffix == ".tmp":
            take_name()
        return link(source, target, *args, **kwargs)

    def reject_once():
        patch.setattr(db_session, "commit", commit)
        take_name()
        raise RuntimeError("synthetic database failure")

    with monkeypatch.context() as patch:
        if collision == "during-publish":
            patch.setattr(os, "link", intercept_link)
        else:
            patch.setattr(db_session, "commit", reject_once)
        failed = pack_manga(db_session, book.gid, library)

    assert not failed.success
    with zipfile.ZipFile(dest) as external:
        assert external.read("99.jpg") == b"new owner"
        assert ("ComicInfo.xml" in external.namelist()) == with_gid
    assert scan_directory(config, db_session).removed == 0
    db_session.refresh(book)
    assert book.status == "organized"
    backup = library / book.packed_path
    assert backup.read_bytes() == original
    assert backup.name in failed.error
    result = pack_manga(db_session, book.gid, library)
    assert result.success and result.rebuild
    with zipfile.ZipFile(dest) as external:
        assert external.read("99.jpg") == b"new owner"
        assert ("ComicInfo.xml" in external.namelist()) == with_gid
    assert not backup.exists()
    with zipfile.ZipFile(library / result.path) as archive:
        assert archive.read("1.jpg") == b"only page"
        assert b"new note" in archive.read("ComicInfo.xml")


def test_restore_reads_the_verified_archive_during_transient_alias_change(
    db_session, book, library, monkeypatch,
):
    from ehv_organizer import packer

    real, foreign = library / "Real", library / "Other"
    real.mkdir(parents=True)
    foreign.mkdir()
    alias = library / "Artist"
    alias.symlink_to(real, target_is_directory=True)
    with zipfile.ZipFile(foreign / "Book.cbz", "w") as archive:
        archive.writestr("ComicInfo.xml", "<ComicInfo><Gid>ehv:99</Gid></ComicInfo>")
        archive.writestr("99.jpg", b"other work")
    assert pack_manga(db_session, book.gid, library).success
    (Path(book.source_path) / "1.jpg").unlink()
    write = packer._write_archive

    def redirect(*args, **kwargs):
        alias.unlink()
        alias.symlink_to(foreign, target_is_directory=True)
        try:
            return write(*args, **kwargs)
        finally:
            alias.unlink()
            alias.symlink_to(real, target_is_directory=True)

    monkeypatch.setattr(packer, "_write_archive", redirect)
    result = pack_manga(db_session, book.gid, library)
    with zipfile.ZipFile(real / "Book.cbz") as archive:
        assert archive.read("1.jpg") == b"only page"
        assert "99.jpg" not in archive.namelist()
    assert result.success and not result.skipped


def test_alias_redirected_after_selection_never_touches_downloads(
    db_session, book, config, monkeypatch,
):
    from ehv_organizer import packer

    downloads = config.ehviewer_download_path
    root = downloads.parent
    other = downloads / "Other"
    other.mkdir()
    real = root / "Real"
    real.mkdir()
    alias = root / "Artist"
    alias.symlink_to(real, target_is_directory=True)
    choose = packer._resolve_rel_path
    before = set(downloads.rglob("*"))

    def redirect(*args, **kwargs):
        selected = choose(*args, **kwargs)
        alias.unlink()
        alias.symlink_to(other, target_is_directory=True)
        return selected

    monkeypatch.setattr(packer, "_resolve_rel_path", redirect)
    result = pack_manga(db_session, book.gid, root, download_root=downloads)
    assert not result.success
    assert set(downloads.rglob("*")) == before
    assert real.is_dir()
    assert not list(real.iterdir())


@pytest.mark.parametrize("previous_file", ["readme.txt", "1.jpg"])
def test_different_archives_with_same_gid_do_not_replace_each_other(
    db_session, book, library, previous_file,
):
    previous = library / "Artist/Previous.cbz"
    target = library / "Artist/Book.cbz"
    target.parent.mkdir(parents=True)
    for path, name in [(previous, previous_file), (target, "2.jpg")]:
        with zipfile.ZipFile(path, "w") as archive:
            archive.writestr("ComicInfo.xml", "<ComicInfo><Gid>ehv:1</Gid></ComicInfo>")
            archive.writestr(name, name.encode())
    originals = {path: path.read_bytes() for path in (previous, target)}
    book.packed_path = "Artist/Previous.cbz"
    db_session.commit()
    (Path(book.source_path) / "1.jpg").unlink()

    result = pack_manga(db_session, book.gid, library)

    assert not result.success and "冲突" in result.error
    assert book.status == "organized" and library / book.packed_path == previous
    assert all(path.read_bytes() == original for path, original in originals.items())


@pytest.mark.parametrize("restore", [True, False])
def test_swapped_real_directory_cannot_redirect_temporary_writes(
    db_session, book, config, library, monkeypatch, restore,
):
    from ehv_organizer import packer

    other = config.ehviewer_download_path / "other"
    other.mkdir()
    dest = library / "Artist"
    moved = library / "Original"
    dest.mkdir(parents=True)
    write = packer._write_archive

    def swap(*args, **kwargs):
        dest.rename(moved)
        dest.symlink_to(other, target_is_directory=True)
        try:
            return write(*args, **kwargs)
        finally:
            if restore:
                dest.unlink()
                moved.rename(dest)

    monkeypatch.setattr(packer, "_write_archive", swap)
    result = pack_manga(db_session, book.gid, library, download_root=config.ehviewer_download_path)
    assert not list(other.iterdir())
    assert not list(library.rglob("*.tmp"))
    assert result.success == restore


def test_rollback_checks_ownership_inside_the_open_directory(db_session, book, library, monkeypatch):
    dest = library / "Artist/Book.cbz"
    moved = library / "Moved"

    def reject():
        foreign = library / "foreign.cbz"
        foreign.write_bytes(b"another owner")
        foreign.replace(dest)
        dest.parent.rename(moved)
        raise RuntimeError("synthetic database failure")

    monkeypatch.setattr(db_session, "commit", reject)
    result = pack_manga(db_session, book.gid, library)
    assert not result.success
    assert (moved / dest.name).read_bytes() == b"another owner"
    assert not list(moved.glob("*.tmp"))
