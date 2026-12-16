"""Series detection and confirmation stay inside the selected artist directory."""

import pytest
from sqlalchemy import event

from ehv_organizer.models import Manga, Series, manga_series


def seed_manga(session, gid, folder, chapter):
    session.add(Manga(gid=gid, title=f'Shared Story Ch.{chapter}',
                      target_folder=folder, source_path='', status='organized'))
    session.commit()


@pytest.mark.anyio
async def test_detection_matches_existing_series_only_in_its_directory(client, db_session):
    for gid, folder, chapter in [('ehv:1', 'Artist A', 1), ('ehv:2', 'Artist A', 2),
                                 ('ehv:3', 'Artist B', 1), ('ehv:4', 'Artist B', 2)]:
        seed_manga(db_session, gid, folder, chapter)
    existing = Series(name='Shared Story')  # Legacy series has no stored folder.
    db_session.add(existing)
    db_session.flush()
    db_session.execute(manga_series.insert().values(
        manga_gid='ehv:1', series_id=existing.id, chapter='1'))
    db_session.commit()

    response = await client.post('/api/series/detect', json={'gids':['ehv:2', 'ehv:3', 'ehv:4']})
    assert response.status_code == 200
    groups = response.json()['series_groups']
    assert len(groups) == 2
    by_folder = {group['target_folder']: group for group in groups}
    assert by_folder['Artist A']['existing_series_id'] == existing.id
    assert [m['gid'] for m in by_folder['Artist A']['mangas']] == ['ehv:2']
    assert by_folder['Artist B']['existing_series_id'] is None
    assert [m['gid'] for m in by_folder['Artist B']['mangas']] == ['ehv:3', 'ehv:4']


@pytest.mark.anyio
async def test_apply_creates_independent_same_named_series_in_different_directories(client, db_session):
    seed_manga(db_session, 'ehv:1', 'Artist A', 1)
    seed_manga(db_session, 'ehv:2', 'Artist B', 1)
    for gid in ['ehv:1', 'ehv:2']:
        response = await client.post('/api/series/apply', json={'series':[
            {'name':'Shared Story', 'mangas':[{'gid':gid, 'chapter':'1'}]}]})
        assert response.status_code == 200, response.text
        assert response.json() == {'created':1, 'linked':1}
    series = (await client.get('/api/series')).json()
    assert len(series) == 2
    assert {s['target_folder'] for s in series} == {'Artist A', 'Artist B'}
    for item in series:
        detail = (await client.get(f"/api/series/{item['id']}")).json()
        expected = 'ehv:1' if item['target_folder'] == 'Artist A' else 'ehv:2'
        assert [m['gid'] for m in detail['mangas']] == [expected]


@pytest.mark.anyio
async def test_confirmation_checks_existing_series_scope_and_keeps_name(client, db_session):
    for gid, folder in [('ehv:1', 'Artist A'), ('ehv:2', 'Artist A'), ('ehv:3', 'Artist B')]:
        seed_manga(db_session, gid, folder, 1)
    created = await client.post('/api/series', json={'name':'Shared Story', 'manga_gids':['ehv:1']})
    series_id = created.json()['id']
    for gid, expected in [('ehv:3', 409), ('ehv:2', 200)]:
        response = await client.post('/api/series/apply', json={'series':[
            {'name':'Shared Story', 'existing_series_id':series_id,
             'mangas':[{'gid':gid, 'chapter':'2'}]}]})
        assert response.status_code == expected, response.text
    detail = (await client.get(f'/api/series/{series_id}')).json()
    assert detail['name'] == 'Shared Story'
    assert {m['gid'] for m in detail['mangas']} == {'ehv:1', 'ehv:2'}


@pytest.mark.anyio
async def test_new_series_uses_edited_name_and_rejects_blank_without_partial_writes(client, db_session):
    seed_manga(db_session, 'ehv:1', 'Artist A', 1)
    seed_manga(db_session, 'ehv:2', 'Artist A', 2)
    response = await client.post('/api/series/apply', json={'series':[
        {'name':'New Name', 'mangas':[{'gid':'ehv:1'}]},
        {'name':'   ', 'mangas':[{'gid':'ehv:2'}]}]})
    assert response.status_code == 422
    assert (await client.get('/api/series')).json() == []
    response = await client.post('/api/series/apply', json={'series':[
        {'name':'  Edited Story  ', 'mangas':[{'gid':'ehv:1'}, {'gid':'ehv:2'}]}]})
    assert response.status_code == 200
    series = (await client.get('/api/series')).json()
    assert len(series) == 1
    assert series[0]['name'] == 'Edited Story'


@pytest.mark.anyio
async def test_manual_create_and_rename_allow_names_in_other_directories_only(client):
    created = []
    for folder in ['Artist A', 'Artist B']:
        response = await client.post('/api/series', json={'name':'Shared Story', 'target_folder':folder})
        assert response.status_code == 200, response.text
        created.append(response.json()['id'])
    duplicate = await client.post('/api/series', json={'name':'Shared Story', 'target_folder':'Artist B'})
    assert duplicate.status_code == 400
    response = await client.put(f'/api/series/{created[1]}', json={'name':'Renamed Story'})
    assert response.status_code == 200
    response = await client.put(f'/api/series/{created[1]}', json={'name':'Shared Story'})
    assert response.status_code == 200
    second = await client.post('/api/series', json={'name':'Another Story', 'target_folder':'Artist B'})
    response = await client.put(f"/api/series/{second.json()['id']}", json={'name':'Shared Story'})
    assert response.status_code == 400


@pytest.mark.anyio
async def test_stale_preview_rolls_back_all_groups_and_keeps_existing_membership(client, db_session):
    for gid in ['ehv:1', 'ehv:2']:
        seed_manga(db_session, gid, 'Artist A', 1)
    response = await client.post('/api/manga/ehv:2/move', json={'target_folder':'Artist B'})
    assert response.status_code == 200
    response = await client.post('/api/series/apply', json={'series':[
        {'name':'First Group', 'target_folder':'Artist A', 'mangas':[{'gid':'ehv:1'}]},
        {'name':'Stale Group', 'target_folder':'Artist A', 'mangas':[{'gid':'ehv:2'}]}]})
    assert response.status_code == 409
    assert (await client.get('/api/series')).json() == []
    assert (await client.get('/api/manga/ehv:1')).json()['series'] == []

    existing = await client.post('/api/series', json={'name':'Assigned Elsewhere', 'manga_gids':['ehv:1']})
    response = await client.post('/api/series/apply', json={'series':[
        {'name':'Stale Group', 'mangas':[{'gid':'ehv:1'}]}]})
    assert response.status_code == 409
    series = (await client.get('/api/manga/ehv:1')).json()['series']
    assert [s['id'] for s in series] == [existing.json()['id']]
    assert len((await client.get('/api/series')).json()) == 1


@pytest.mark.anyio
async def test_mixed_directory_request_is_rejected_and_legacy_mixed_series_is_not_suggested(client, db_session):
    for gid, folder in [('ehv:1', 'Artist A'), ('ehv:2', 'Artist B'), ('ehv:3', 'Artist B')]:
        seed_manga(db_session, gid, folder, 1)
    response = await client.post('/api/series/apply', json={'series':[
        {'name':'Shared Story', 'mangas':[{'gid':'ehv:1'}, {'gid':'ehv:2'}]}]})
    assert response.status_code == 400
    assert (await client.get('/api/series')).json() == []
    # Explicitly managed cross-directory legacy series remain supported, but
    # detection must not use them as an automatic matching candidate.
    created = await client.post('/api/series', json={'name':'Shared Story', 'manga_gids':['ehv:1', 'ehv:2']})
    assert created.status_code == 200
    response = await client.post('/api/series/detect', json={'gids':['ehv:3']})
    assert response.json()['series_groups'] == []
    assert [m['gid'] for m in response.json()['single_works']] == ['ehv:3']


@pytest.mark.anyio
async def test_same_directory_name_collision_requires_explicit_join_and_stales_only_new_members(client, db_session):
    for gid in ['ehv:1', 'ehv:2']:
        seed_manga(db_session, gid, 'Artist A', 1)
    existing = await client.post('/api/series', json={'name':'Shared Story', 'manga_gids':['ehv:1']})
    member = db_session.get(Manga, 'ehv:2')
    member.status = 'packed'
    member.packed_path = 'Artist A/Old.cbz'
    db_session.commit()
    payload = {'name':'Shared Story', 'mangas':[{'gid':'ehv:2', 'chapter':'2'}]}
    conflict = await client.post('/api/series/apply', json={'series':[payload]})
    assert conflict.status_code == 409
    assert (await client.get('/api/manga/ehv:2')).json()['status'] == 'packed'
    payload['existing_series_id'] = existing.json()['id']
    joined = await client.post('/api/series/apply', json={'series':[payload]})
    assert joined.status_code == 200
    detail = (await client.get('/api/manga/ehv:2')).json()
    assert detail['status'] == 'organized'
    assert detail['packed_path'] == 'Artist A/Old.cbz'


@pytest.mark.anyio
async def test_series_folder_follows_members_and_falls_back_only_when_empty(client, db_session):
    seed_manga(db_session, 'ehv:1', 'Artist A', 1)
    seed_manga(db_session, 'ehv:2', 'Artist B', 2)
    created = await client.post('/api/series', json={
        'name': 'Story', 'target_folder': 'Artist A', 'manga_gids': ['ehv:1', 'ehv:2'],
    })
    series_path = f"/api/series/{created.json()['id']}"

    async def check_folder(expected):
        assert (await client.get(series_path)).json()['target_folder'] == expected
        assert (await client.get('/api/series')).json()[0]['target_folder'] == expected

    await check_folder(None)  # Manually managed cross-directory series.
    await client.post('/api/manga/ehv:1/move', json={'target_folder': 'Artist B'})
    await check_folder('Artist B')
    for gid in ['ehv:1', 'ehv:2']:
        await client.delete(f'{series_path}/manga/{gid}')
    await check_folder('Artist A')


@pytest.mark.anyio
async def test_move_creates_ambiguous_matches_requiring_fresh_choice_or_new_name(client, db_session):
    ids = []
    for gid, folder in [('ehv:1', 'Artist A'), ('ehv:2', 'Artist B')]:
        seed_manga(db_session, gid, folder, 1)
        created = await client.post('/api/series', json={
            'name': 'Shared Story', 'target_folder': folder, 'manga_gids': [gid],
        })
        ids.append(created.json()['id'])
    for chapter in (3, 4):
        seed_manga(db_session, f'ehv:{chapter}', 'Artist B', chapter)

    async def detect():
        result = await client.post('/api/series/detect', json={'gids': ['ehv:3']})
        return result.json()['series_groups'][0]

    old = await detect()
    assert old['existing_series_id'] == ids[1]
    await client.post('/api/manga/ehv:1/move', json={'target_folder': 'Artist B'})
    join = {'name': old['existing_series_name'], 'existing_series_id': old['existing_series_id'],
            'target_folder': 'Artist B', 'mangas': [{'gid': 'ehv:3'}]}
    new = {'name': 'Renamed', 'target_folder': 'Artist B', 'mangas': [{'gid': 'ehv:4'}]}
    stale = await client.post('/api/series/apply', json={'series': [new, join]})
    assert stale.status_code == 409
    assert len((await client.get('/api/series')).json()) == 2

    group = await detect()
    assert group['existing_series_id'] is None
    assert group['existing_series_name'] is None
    assert sorted(item['id'] for item in group['existing_series_candidates']) == ids
    join = confirmation(group)
    join.update(name='Shared Story', existing_series_id=ids[1])
    chosen = await client.post('/api/series/apply', json={'series': [new, join]})
    assert chosen.json() == {'created': 1, 'linked': 2}
    for series_id, expected in zip(ids, [{'ehv:1'}, {'ehv:2', 'ehv:3'}]):
        detail = (await client.get(f'/api/series/{series_id}')).json()
        assert {m['gid'] for m in detail['mangas']} == expected


@pytest.mark.anyio
async def test_prefix_candidates_are_rechecked_even_when_chosen_id_is_still_valid(client, db_session):
    for chapter in range(1, 5):
        seed_manga(db_session, f'ehv:{chapter}', 'A', chapter)
    ids = []
    for i in (1, 2):
        created = await client.post('/api/series', json={
            'name': f'Shared Story Vol.{i}', 'manga_gids': [f'ehv:{i}'],
        })
        ids.append(created.json()['id'])
    detection = await client.post('/api/series/detect', json={'gids': ['ehv:3', 'ehv:4']})
    group = detection.json()['series_groups'][0]
    assert group['existing_series_id'] is None
    assert {s['id'] for s in group['existing_series_candidates']} == set(ids)
    join = confirmation(group)
    join.update(name='Shared Story Vol.1', existing_series_id=ids[0])
    await client.post('/api/manga/ehv:2/move', json={'target_folder': 'B'})
    assert (await client.post('/api/series/apply', json={'series': [join]})).status_code == 409
    join['candidate_ids'] = [ids[0]]
    assert (await client.post('/api/series/apply', json={'series': [join]})).status_code == 409
    fresh = await client.post('/api/series/detect', json={'gids': ['ehv:3', 'ehv:4']})
    join = confirmation(fresh.json()['series_groups'][0])
    assert (await client.post('/api/series/apply', json={'series': [join]})).json() == {
        'created': 0, 'linked': 2,
    }


@pytest.mark.anyio
@pytest.mark.parametrize('change', [
    'rename', 'prefix', 'prefix_with_ids', 'wrong_detected_name', 'chapter', 'new_unchanged',
])
async def test_legacy_confirmation_rechecks_titles_and_candidates(client, db_session, change):
    seed_manga(db_session, 'ehv:1', 'A', 2)
    name = 'Shared Story' if change == 'prefix_with_ids' else 'Shared Story Vol.1'
    created = await client.post('/api/series', json={'name': name, 'target_folder': 'A'})
    series_id = created.json()['id']
    item = {'name': name, 'existing_series_id': series_id, 'target_folder': 'A',
            'mangas': [{'gid': 'ehv:1', 'chapter': '2'}]}
    if change == 'rename':
        await client.put(f'/api/series/{series_id}', json={'name': 'Shared Story Vol.2'})
    elif change == 'chapter':
        db_session.get(Manga, 'ehv:1').final_title = 'Shared Story Ch.21'
        db_session.commit()
    else:
        other = await client.post('/api/series', json={'name': 'Shared Story Vol.2', 'target_folder': 'A'})
        if change == 'prefix_with_ids':
            item['candidate_ids'] = [series_id, other.json()['id']]
        if change == 'wrong_detected_name':
            item.update(detected_name=name, candidate_ids=[series_id])
        if change == 'new_unchanged':
            item.update(name='Shared Story', existing_series_id=None)
    response = await client.post('/api/series/apply', json={'series': [item]})
    assert response.status_code == 409
    assert (await client.get('/api/manga/ehv:1')).json()['series'] == []


def confirmation(group, *, name=None):
    return {
        'name': name or group['existing_series_name'],
        'existing_series_id': None if name else group['existing_series_id'],
        'target_folder': group['target_folder'],
        'detected_name': group['series_name'],
        'candidate_ids': [candidate['id'] for candidate in group['existing_series_candidates']],
        'preview_token': group['preview_token'],
        'mangas': [{'gid': m['gid'], 'chapter': m['part']} for m in group['mangas']],
    }


@pytest.mark.anyio
@pytest.mark.parametrize('omit', [None, 'detected_name', 'candidate_ids'])
async def test_tokenless_detection_cannot_join_recreated_series(client, db_session, omit):
    seed_manga(db_session, 'ehv:1', 'A', 1)
    seed_manga(db_session, 'ehv:2', 'A', 2)
    original = {'name': 'Shared Story', 'target_folder': 'A'}
    series_id = (await client.post('/api/series', json=original)).json()['id']
    detected = await client.post('/api/series/detect', json={'gids': ['ehv:2']})
    item = confirmation(detected.json()['series_groups'][0])
    del item['preview_token']
    if omit:
        del item[omit]
    await client.delete(f'/api/series/{series_id}')
    assert (await client.post('/api/series', json=original)).json()['id'] == series_id

    first = {'name': 'First', 'mangas': [{'gid': 'ehv:1'}]}
    response = await client.post('/api/series/apply', json={'series': [first, item]})
    assert response.status_code == 409
    assert '刷新页面并重新检测' in response.json()['detail']
    assert (await client.get('/api/manga/ehv:1')).json()['series'] == []
    assert (await client.get('/api/manga/ehv:2')).json()['series'] == []


@pytest.mark.anyio
@pytest.mark.parametrize('change', [
    'title', 'same_part', 'recreate', 'missing', 'moved', 'linked', 'wrong_chapter',
    'renamed_new_candidate', 'renamed_new_title', 'omitted_member',
])
async def test_stale_series_confirmation_rolls_back_batch(client, db_session, change):
    for chapter in (1, 2, 3):
        seed_manga(db_session, f'ehv:{chapter}', 'A', chapter)
    original = {'name': 'Shared Story', 'target_folder': 'A'}
    series_id = (await client.post('/api/series', json=original)).json()['id']
    detected = await client.post('/api/series/detect', json={'gids': ['ehv:2', 'ehv:3']})
    group = detected.json()['series_groups'][0]
    item = confirmation(group, name='Custom' if change.startswith('renamed_new') else None)
    member = db_session.get(Manga, 'ehv:2')
    if change == 'recreate':
        await client.delete(f'/api/series/{series_id}')
        assert (await client.post('/api/series', json=original)).json()['id'] == series_id
    elif change == 'missing':
        db_session.delete(member)
    elif change == 'moved':
        member.target_folder = 'B'
    elif change == 'linked':
        await client.post(f'/api/series/{series_id}/manga', json={'manga': [{'gid': 'ehv:2'}]})
    elif change == 'wrong_chapter':
        item['mangas'][0]['chapter'] = '7'
    elif change == 'omitted_member':
        item['mangas'].pop()
    elif change == 'renamed_new_candidate':
        await client.post('/api/series', json={'name': 'Shared Story Vol.2', 'target_folder': 'A'})
    elif change == 'same_part':
        member.final_title = 'Shared Story Ch.2 (End)'
    else:
        member.final_title = 'Other Ch.21'
    db_session.commit()

    first = {'name': 'First', 'mangas': [{'gid': 'ehv:1'}]}
    response = await client.post('/api/series/apply', json={'series': [first, item]})
    assert response.status_code == 409, response.text
    assert (await client.get('/api/manga/ehv:1')).json()['series'] == []
    assert (await client.get('/api/manga/ehv:3')).json()['series'] == []
    assert 'First' not in [s['name'] for s in (await client.get('/api/series')).json()]


@pytest.mark.anyio
@pytest.mark.parametrize('candidate_count,new_name', [(0, 'Shared Story'), (1, None), (2, None), (2, 'Custom')])
async def test_fresh_confirmation_can_join_or_create(client, db_session, candidate_count, new_name):
    seed_manga(db_session, 'ehv:1', 'A', 1)
    seed_manga(db_session, 'ehv:2', 'A', '2-3')
    for i in range(candidate_count):
        await client.post('/api/series', json={'name': f'Shared Story Vol.{i}', 'target_folder': 'A'})
    detected = await client.post('/api/series/detect', json={'gids': ['ehv:1', 'ehv:2']})
    group = detected.json()['series_groups'][0]
    assert group['preview_token']
    item = confirmation(group, name=new_name)
    if not new_name:
        selected = group['existing_series_candidates'][-1]
        item.update(name=selected['name'], existing_series_id=selected['id'])
    response = await client.post('/api/series/apply', json={'series': [item]})
    assert response.json() == {'created': int(bool(new_name)), 'linked': 2}
    series = (await client.get('/api/manga/ehv:2')).json()['series'][0]
    assert series['name'] == item['name']
    assert series['chapter'] == '2-3'


@pytest.mark.anyio
@pytest.mark.parametrize('concurrent_pack', [False, True])
async def test_sort_only_change_stales_packed_manga_only_when_selected_series_changes(
    client, db_session, db_engine, concurrent_pack,
):
    seed_manga(db_session, 'ehv:1', 'Artist A', 1)
    manga = db_session.get(Manga, 'ehv:1')
    manga.status = 'packed'
    manga.packed_path = 'Artist A/First/1.cbz'
    first, second = Series(name='First'), Series(name='Second')
    db_session.add_all([first, second])
    db_session.flush()
    for series, order in [(first, 0), (second, 2)]:
        db_session.execute(manga_series.insert().values(
            manga_gid=manga.gid, series_id=series.id, chapter='1', sort_order=order))
    db_session.commit()

    for order, expected in [(2, 'packed'), (3, 'organized')]:
        if concurrent_pack and order == 3:
            manga.status = 'organized'
            db_session.commit()

            # Publish the old layout after the route reads the manga, before its first write.
            @event.listens_for(db_engine, 'before_cursor_execute')
            def publish(conn, cursor, statement, parameters, context, executemany):
                if context.isupdate and context.compiled.statement.table is manga_series:
                    manga.status = 'packed'
                    db_session.commit()

        response = await client.put(f'/api/series/{first.id}/reorder', json={
            'manga_order': [{'gid': manga.gid, 'chapter': '1', 'sort_order': order}],
        })
        assert response.status_code == 200
        detail = (await client.get(f'/api/manga/{manga.gid}')).json()
        assert detail['status'] == expected
        assert detail['packed_path'] == 'Artist A/First/1.cbz'


@pytest.mark.anyio
async def test_reorder_preserves_omitted_chapter_and_allows_explicit_clear(client, db_session):
    seed_manga(db_session, 'ehv:1', 'Artist A', 1)
    manga = db_session.get(Manga, 'ehv:1')
    manga.status = 'packed'
    manga.packed_path = 'Artist A/Story/1.cbz'
    series = Series(name='Story')
    db_session.add(series)
    db_session.flush()
    db_session.execute(manga_series.insert().values(
        manga_gid=manga.gid, series_id=series.id, chapter='1'))
    db_session.commit()
    for updates, chapter, status in [({'sort_order': 2}, '1', 'packed'), ({'chapter': None}, None, 'organized')]:
        response = await client.put(f'/api/series/{series.id}/reorder', json={
            'manga_order': [{'gid': manga.gid, **updates}],
        })
        assert response.status_code == 200
        detail = (await client.get(f'/api/manga/{manga.gid}')).json()
        assert detail['series'][0]['chapter'] == chapter
        assert detail['status'] == status
        members = (await client.get(f'/api/series/{series.id}')).json()['mangas']
        assert members[0]['sort_order'] == 2
