"""Packing exposes one current root ComicInfo and preserves ordinary content."""

from pathlib import Path
from xml.etree import ElementTree as ET
import zipfile

import pytest

from ehv_organizer.models import Manga


@pytest.fixture()
def comicinfo_manga(db_session, config):
    source = Path(config.get("paths.ehviewer_download")) / "metadata-gallery"
    source.mkdir(parents=True)
    manga = Manga(gid="ehv:404", title="Current title", notes="Current notes",
                  target_folder="Artist", source_path=str(source), status="organized")
    db_session.add(manga)
    db_session.commit()
    return manga


@pytest.mark.anyio
@pytest.mark.parametrize("metadata_name", ["ComicInfo.xml", "comicinfo.xml", "COMICINFO.XML"])
async def test_source_metadata_is_skipped_without_changing_source(
    client, config, comicinfo_manga, metadata_name,
):
    source = Path(comicinfo_manga.source_path)
    content = {"10.jpg": b"ten", "2.jpg": b"two", "notes.txt": b"notes",
               metadata_name: b"<ComicInfo><Title>Old</Title></ComicInfo>",
               ".hidden": b"hidden"}
    for name, payload in content.items():
        (source / name).write_bytes(payload)
    (source / "extra").mkdir()
    (source / "extra" / "page.jpg").write_bytes(b"nested")
    before = {str(p.relative_to(source)): p.read_bytes() for p in source.rglob("*") if p.is_file()}

    response = await client.post(f"/api/manga/{comicinfo_manga.gid}/pack")
    assert response.status_code == 200, response.text
    result = response.json()
    with zipfile.ZipFile(Path(config.get("paths.kavita_library")) / result["path"]) as archive:
        assert archive.namelist() == ["ComicInfo.xml", "2.jpg", "10.jpg", "notes.txt"]
        xml = ET.fromstring(archive.read("ComicInfo.xml"))
        assert xml.findtext("Title") == "Current title"
        assert xml.findtext("Notes") == "Current notes"
        for name in ["2.jpg", "10.jpg", "notes.txt"]:
            assert archive.read(name) == content[name]
    assert result["pages"] == 3
    assert any(metadata_name in warning for warning in result["skipped"])
    assert any("extra/" in warning for warning in result["skipped"])
    assert {str(p.relative_to(source)): p.read_bytes() for p in source.rglob("*") if p.is_file()} == before


@pytest.mark.anyio
async def test_rebuild_replaces_all_root_metadata_and_keeps_nested_content(
    client, config, db_session, comicinfo_manga,
):
    Path(comicinfo_manga.source_path).rmdir()
    comicinfo_manga.packed_path = "Artist/Current title.cbz"
    comicinfo_manga.status = "organized"
    db_session.commit()
    old = Path(config.get("paths.kavita_library")) / comicinfo_manga.packed_path
    old.parent.mkdir(parents=True)
    metadata = b"<ComicInfo><Gid>ehv:404</Gid><Title>Old</Title></ComicInfo>"
    content = {"1.jpg": b"image", "notes.txt": b"text", "extra/ComicInfo.xml": b"nested content"}
    with zipfile.ZipFile(old, "w", zipfile.ZIP_STORED) as archive:
        archive.writestr("ComicInfo.xml", metadata)
        with pytest.warns(UserWarning, match="Duplicate name"):
            archive.writestr("ComicInfo.xml", metadata)
        archive.writestr("comicinfo.xml", metadata)
        archive.writestr("COMICINFO.XML", metadata)
        for name, payload in content.items():
            archive.writestr(name, payload)

    response = await client.post(f"/api/manga/{comicinfo_manga.gid}/pack")
    assert response.status_code == 200, response.text
    assert response.json()["rebuild"] is True
    assert response.json()["pages"] == len(content)
    with zipfile.ZipFile(old) as archive:
        assert archive.testzip() is None
        assert archive.namelist() == ["ComicInfo.xml", *content]
        assert {name: archive.read(name) for name in content} == content
        xml = ET.fromstring(archive.read("ComicInfo.xml"))
        assert xml.findtext("Title") == "Current title"
        assert xml.findtext("Notes") == "Current notes"
    detail = await client.get(f"/api/manga/{comicinfo_manga.gid}")
    assert detail.json()["status"] == "packed"
