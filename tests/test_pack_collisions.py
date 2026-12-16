"""入库名称冲突通过真实 CBZ、公开服务和 API 验证。"""

import asyncio
import struct
from pathlib import Path
import zipfile

import pytest

from ehv_organizer.models import Manga
from ehv_organizer.packer import pack_manga, pack_batch
from ehv_organizer.scanner import scan_directory


@pytest.fixture
def library(config):
    root = config.kavita_library_path
    root.mkdir(parents=True)
    return root


@pytest.fixture
def manga(db_session, tmp_path):
    source = tmp_path / 'source'
    source.mkdir()
    (source / '1.jpg').write_bytes(b'page one')
    record = Manga(gid='ehv:42', title='Book', final_title='Book',
                   target_folder='Artist', source_path=str(source), status='organized')
    db_session.add(record)
    db_session.commit()
    return record


def write_cbz(path, gid=None):
    path.parent.mkdir(parents=True, exist_ok=True)
    with zipfile.ZipFile(path, 'w') as archive:
        identity = f'<Gid>{gid}</Gid>' if gid else ''
        archive.writestr('ComicInfo.xml', f'<ComicInfo>{identity}</ComicInfo>')
        archive.writestr('1.jpg', b'irreplaceable old page')
    return path.read_bytes()


def test_double_occupied_names_preserve_files_and_record(db_session, manga, library):
    originals = {
        rel: write_cbz(library / rel)
        for rel in ['Artist/Book.cbz', 'Artist/Book [ehv_42].cbz']
    }
    result = pack_manga(db_session, manga.gid, library)
    assert not result.success
    assert '冲突' in result.error
    assert manga.status == 'organized'
    assert manga.packed_path is None
    assert {rel: (library / rel).read_bytes() for rel in originals} == originals
    assert sorted(str(p.relative_to(library)) for p in library.rglob('*.cbz')) == sorted(originals)


def test_wrong_gid_at_previous_path_is_never_overwritten_or_deleted(db_session, manga, library):
    old_rel = 'Old Artist/Old Book.cbz'
    original = write_cbz(library / old_rel, 'ehv:99')
    manga.packed_path = old_rel
    db_session.commit()

    result = pack_manga(db_session, manga.gid, library)

    assert not result.success
    assert '冲突' in result.error
    assert manga.packed_path == old_rel
    assert manga.status == 'organized'
    assert (library / old_rel).read_bytes() == original
    assert not (library / 'Artist/Book.cbz').exists()


def test_other_database_owner_prevents_replacing_shared_previous_path(db_session, manga, library):
    rel = 'Artist/Book.cbz'
    original = write_cbz(library / rel, manga.gid)
    manga.packed_path = rel
    db_session.add(Manga(gid='ehv:99', title='Other', source_path='', packed_path=rel))
    db_session.commit()

    result = pack_manga(db_session, manga.gid, library)

    assert not result.success
    assert '冲突' in result.error
    assert (library / rel).read_bytes() == original
    assert manga.status == 'organized'


def test_matching_gid_can_recover_owned_suffix_without_database_pointer(db_session, manga, library):
    ordinary = write_cbz(library / 'Artist/Book.cbz', 'ehv:99')
    suffix = 'Artist/Book [ehv_42].cbz'
    write_cbz(library / suffix, manga.gid)

    result = pack_manga(db_session, manga.gid, library)

    assert result.success
    assert result.path == suffix
    assert (library / 'Artist/Book.cbz').read_bytes() == ordinary
    with zipfile.ZipFile(library / suffix) as archive:
        assert archive.read('1.jpg') == b'page one'


@pytest.mark.anyio
async def test_single_and_batch_api_report_conflict_and_continue(client, db_session, manga, library):
    originals = {rel: write_cbz(library / rel, 'ehv:99') for rel in
                 ['Artist/Book.cbz', 'Artist/Book [ehv_42].cbz']}
    other = Manga(gid='ehv:50', title='Other', final_title='Other', target_folder='Artist',
                  source_path=manga.source_path, status='organized')
    db_session.add(other)
    db_session.commit()

    response = await client.post(f'/api/manga/{manga.gid}/pack')
    assert response.status_code == 400
    assert '冲突' in response.json()['detail']

    from ehv_organizer.scan_task import scan_task_manager, TaskStatus
    response = await client.post('/api/manga/batch-pack', json=[manga.gid, other.gid])
    assert response.json()['status'] == 'started'
    for _ in range(100):
        if not scan_task_manager.is_running():
            break
        await asyncio.sleep(0.05)
    assert scan_task_manager.progress.status == TaskStatus.COMPLETED
    result = scan_task_manager.progress.result
    assert (result['total'], result['packed'], result['failed']) == (2, 1, 1)
    assert 'ehv:42' in result['errors'][0] and '冲突' in result['errors'][0]
    detail = (await client.get(f'/api/manga/{manga.gid}')).json()
    assert detail['status'] == 'organized'
    assert detail['packed_path'] is None
    assert (library / 'Artist/Other.cbz').exists()
    assert {rel: (library / rel).read_bytes() for rel in originals} == originals


@pytest.mark.parametrize("other_gid, expected_success", [("ehv:42", True), ("ehv:99", False)])
def test_all_duplicate_metadata_identities_must_agree(
    db_session, manga, library, other_gid, expected_success
):
    rel = 'Artist/Book.cbz'
    write_cbz(library / rel, manga.gid)
    with zipfile.ZipFile(library / rel, 'a') as archive:
        archive.writestr('COMICINFO.XML', f'<ComicInfo><Gid>{other_gid}</Gid></ComicInfo>')
    original = (library / rel).read_bytes()
    manga.packed_path = rel
    db_session.commit()

    result = pack_manga(db_session, manga.gid, library)

    assert result.success == expected_success
    if expected_success:
        assert manga.status == 'packed'
        with zipfile.ZipFile(library / rel) as archive:
            assert archive.read('1.jpg') == b'page one'
    else:
        assert '冲突' in result.error
        assert manga.status == 'organized'
        assert (library / rel).read_bytes() == original


def test_conflicting_destinations_preserve_owned_previous_file(db_session, manga, library):
    old_rel = 'Old Artist/Old Book.cbz'
    originals = {
        old_rel: write_cbz(library / old_rel, manga.gid),
        'Artist/Book.cbz': write_cbz(library / 'Artist/Book.cbz', 'ehv:99'),
        'Artist/Book [ehv_42].cbz': write_cbz(library / 'Artist/Book [ehv_42].cbz'),
    }
    manga.packed_path = old_rel
    db_session.commit()

    result = pack_manga(db_session, manga.gid, library)

    assert not result.success
    assert '冲突' in result.error
    assert manga.packed_path == old_rel
    assert manga.status == 'organized'
    assert {rel: (library / rel).read_bytes() for rel in originals} == originals


@pytest.mark.anyio
async def test_corrupt_compressed_metadata_fails_safely_and_batch_continues(
    client, db_session, manga, library
):
    old_rel = 'Old Artist/Old Book.cbz'
    old_path = library / old_rel
    old_path.parent.mkdir(parents=True)
    with zipfile.ZipFile(old_path, 'w', compression=zipfile.ZIP_DEFLATED) as archive:
        archive.writestr('ComicInfo.xml', '<ComicInfo><Gid>ehv:42</Gid></ComicInfo>')
        archive.writestr('1.jpg', b'irreplaceable old page')
        info = archive.getinfo('ComicInfo.xml')
    damaged = bytearray(old_path.read_bytes())
    name_size, extra_size = struct.unpack_from('<HH', damaged, info.header_offset + 26)
    payload_start = info.header_offset + 30 + name_size + extra_size
    damaged[payload_start] = 0x07  # Invalid DEFLATE block; ZIP directory stays readable.
    old_path.write_bytes(damaged)
    manga.packed_path = old_rel
    other = Manga(gid='ehv:50', title='Other', final_title='Other', target_folder='Artist',
                  source_path=manga.source_path, status='organized')
    db_session.add(other)
    db_session.commit()

    response = await client.post(f'/api/manga/{manga.gid}/pack')
    assert response.status_code == 400
    assert '冲突' in response.json()['detail']
    detail = (await client.get(f'/api/manga/{manga.gid}')).json()
    assert (detail['status'], detail['packed_path']) == ('organized', old_rel)
    assert old_path.read_bytes() == damaged
    assert not (library / 'Artist/Book.cbz').exists()

    from ehv_organizer.scan_task import scan_task_manager, TaskStatus
    response = await client.post('/api/manga/batch-pack', json=[manga.gid, other.gid])
    assert response.json()['status'] == 'started'
    for _ in range(100):
        if not scan_task_manager.is_running():
            break
        await asyncio.sleep(0.05)
    assert scan_task_manager.progress.status == TaskStatus.COMPLETED
    result = scan_task_manager.progress.result
    assert (result['total'], result['packed'], result['failed']) == (2, 1, 1)
    assert 'ehv:42' in result['errors'][0] and '冲突' in result['errors'][0]
    detail = (await client.get(f'/api/manga/{manga.gid}')).json()
    assert (detail['status'], detail['packed_path']) == ('organized', old_rel)
    assert old_path.read_bytes() == damaged
    assert not (library / 'Artist/Book.cbz').exists()
    detail = (await client.get(f'/api/manga/{other.gid}')).json()
    assert detail['status'] == 'packed'
    with zipfile.ZipFile(library / detail['packed_path']) as archive:
        assert archive.read('1.jpg') == b'page one'


def test_missing_cbz_still_reserves_its_path_across_scan_and_repack(
    db_session, manga, library, config, tmp_path,
):
    config.ehviewer_download_path.mkdir()
    source = config.ehviewer_download_path / '42-Book'
    Path(manga.source_path).rename(source)
    manga.source_path = str(source)
    db_session.commit()
    assert pack_manga(db_session, manga.gid, library).success
    old_rel = manga.packed_path
    (library / old_rel).rename(tmp_path / 'offline.cbz')
    assert scan_directory(config, db_session).stale_packed == 1
    assert manga.packed_path == old_rel

    other = Manga(gid='ehv:50', title='Book', final_title='Book', target_folder='Artist',
                  source_path=str(source), status='organized')
    db_session.add(other)
    db_session.commit()
    result = pack_manga(db_session, other.gid, library)
    assert result.path == 'Artist/Book [ehv_50].cbz'
    assert pack_manga(db_session, manga.gid, library).path == old_rel
    assert pack_manga(db_session, other.gid, library).path == result.path
    for book in [manga, other]:
        with zipfile.ZipFile(library / book.packed_path) as archive:
            assert book.gid.encode() in archive.read('ComicInfo.xml')


def test_both_names_reserved_even_when_no_file_exists(db_session, manga, library):
    for index, rel in enumerate(['Artist/Book.cbz', 'Artist/Book [ehv_42].cbz']):
        db_session.add(Manga(gid=f'ehv:{index}', title='Other', source_path='', packed_path=rel))
    db_session.commit()
    result = pack_manga(db_session, manga.gid, library)
    assert not result.success and '冲突' in result.error
    assert not list(library.rglob('*.cbz'))
    assert manga.packed_path is None


def test_shared_missing_previous_path_is_not_reused(db_session, manga, library):
    manga.packed_path = 'Artist/Book.cbz'
    db_session.add(Manga(gid='ehv:77', title='Other', source_path='', packed_path=manga.packed_path))
    db_session.commit()
    result = pack_manga(db_session, manga.gid, library)
    assert result.path == 'Artist/Book [ehv_42].cbz'
    assert not (library / 'Artist/Book.cbz').exists()


@pytest.mark.parametrize('conflict', ['shared', 'foreign', 'symlink'])
def test_failed_repair_cannot_leave_invalid_archive_green(db_session, manga, library, conflict):
    assert pack_manga(db_session, manga.gid, library).success
    rel = manga.packed_path
    path = library / rel
    if conflict == 'shared':
        db_session.add(Manga(gid='ehv:99', title='Other', source_path='', packed_path=rel))
        db_session.commit()
    elif conflict == 'foreign':
        write_cbz(path, 'ehv:99')
    else:
        copy = library / 'other.cbz'
        path.rename(copy)
        path.symlink_to(copy)
    original = path.read_bytes()

    result = pack_batch(db_session, [manga.gid], library)
    assert result.failed == 1 and not result.skipped_unchanged
    db_session.refresh(manga)
    assert manga.status == 'organized'
    assert manga.packed_path == rel
    assert path.read_bytes() == original


@pytest.mark.parametrize('old', [False, True])
def test_library_link_to_source_never_writes_or_removes_downloads(db_session, manga, library, old):
    source = Path(manga.source_path)
    (library / 'Artist').symlink_to(source, target_is_directory=True)
    if old:
        manga.packed_path = 'Artist/Book.cbz'
        write_cbz(source / 'Book.cbz', manga.gid)
        manga.final_title = 'Renamed'
        db_session.commit()
    original = {p.name: p.read_bytes() for p in source.iterdir()}

    result = pack_manga(db_session, manga.gid, library)
    assert not result.success
    assert {p.name: p.read_bytes() for p in source.iterdir()} == original


@pytest.mark.anyio
async def test_single_pack_rejected_during_background_operation(client, manga, library, monkeypatch):
    from ehv_organizer.scan_task import scan_task_manager

    monkeypatch.setattr(scan_task_manager, 'is_running', lambda: True)
    response = await client.post(f'/api/manga/{manga.gid}/pack')
    assert response.status_code == 409
    assert not list(library.rglob('*.cbz'))
