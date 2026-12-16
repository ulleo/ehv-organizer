"""Legacy global series names upgrade without changing IDs or memberships."""

import sqlite3

import pytest
from fastapi.testclient import TestClient

from ehv_organizer.app import create_app
from ehv_organizer.database import init_db, make_engine, make_session_factory
from ehv_organizer.models import Manga, Series


def seed_legacy(config, named_index=False):
    with sqlite3.connect(config.database_path) as connection:
        connection.execute('CREATE TABLE series (id INTEGER PRIMARY KEY, '
                           f'name VARCHAR(256) NOT NULL {"" if named_index else "UNIQUE"}, '
                           'description TEXT, target_folder VARCHAR(256), created_at DATETIME)')
        if named_index:
            connection.execute('CREATE UNIQUE INDEX series_name_unique ON series(name)')
    engine = make_engine(config.database_path)
    init_db(engine)
    with make_session_factory(engine)() as session:
        series = Series(id=42, name='Shared Story', description='保留说明')
        series.mangas.append(Manga(gid='ehv:1', title='Shared Story Ch.1',
                                   source_path='', target_folder='Artist A', is_special=True))
        session.add(series)
        session.add(Manga(gid='ehv:2', title='Shared Story Ch.1', source_path='', target_folder='Artist B'))
        session.commit()
    engine.dispose()


@pytest.mark.parametrize('named_index', [False, True])
def test_startup_preserves_legacy_series_and_allows_independent_same_names(config, named_index):
    seed_legacy(config, named_index)
    for attempt in range(2):
        app = create_app(config._path)
        try:
            with TestClient(app) as client:
                detail = client.get('/api/series/42').json()
                assert detail['description'] == '保留说明'
                assert [m['gid'] for m in detail['mangas']] == ['ehv:1']
                assert detail['mangas'][0]['is_special'] is True
                if attempt == 0:
                    response = client.post('/api/series/apply', json={'series':[
                        {'name':'Shared Story', 'mangas':[{'gid':'ehv:2', 'chapter':'1'}]}]})
                    assert response.status_code == 200, response.text
                    assert response.json()['created'] == 1
                assert len(client.get('/api/series').json()) == 2
        finally:
            app.state.engine.dispose()
    with sqlite3.connect(config.database_path) as connection:
        assert connection.execute('PRAGMA foreign_key_check').fetchall() == []


def test_failed_series_upgrade_rolls_back_schema_and_memberships(config, monkeypatch):
    seed_legacy(config)
    connect = sqlite3.connect

    def deny_rename(*args, **kwargs):
        connection = connect(*args, **kwargs)
        connection.set_authorizer(lambda action, *_: (
            sqlite3.SQLITE_DENY if action == sqlite3.SQLITE_ALTER_TABLE else sqlite3.SQLITE_OK
        ))
        return connection

    monkeypatch.setattr(sqlite3, 'connect', deny_rename)
    with pytest.raises(sqlite3.DatabaseError, match='not authorized'):
        create_app(config._path)
    with connect(config.database_path) as connection:
        assert connection.execute('SELECT id, name FROM series').fetchall() == [(42, 'Shared Story')]
        assert connection.execute('SELECT manga_gid, series_id FROM manga_series').fetchall() == [('ehv:1', 42)]
        assert connection.execute('PRAGMA foreign_key_check').fetchall() == []
        assert connection.execute("SELECT name FROM sqlite_master WHERE name='series_scoped'").fetchall() == []
