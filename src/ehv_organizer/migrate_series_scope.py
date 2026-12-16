"""Remove the legacy global series-name uniqueness before serving requests.

Directory scope follows current members, so the API checks name collisions in
that scope. Existing IDs, metadata and memberships are retained unchanged.
"""
from __future__ import annotations

import sqlite3
from pathlib import Path


def migrate_series_scope(db_path: str | Path) -> None:
    connection = sqlite3.connect(str(db_path))
    try:
        # This dedicated connection must not cascade-delete manga_series while
        # replacing its parent table. Verify its references before committing.
        connection.execute('PRAGMA foreign_keys = OFF')
        connection.execute('BEGIN IMMEDIATE')
        global_indexes = set()
        for index in connection.execute('PRAGMA index_list(series)').fetchall():
            quoted = '"' + index[1].replace('"', '""') + '"'
            columns = [row[2] for row in connection.execute(f'PRAGMA index_info({quoted})')]
            if index[2] and columns == ['name']:
                global_indexes.add(index[1])
        if not global_indexes:
            connection.rollback()
            return

        schema = connection.execute(
            "SELECT name, sql FROM sqlite_master WHERE tbl_name='series' "
            "AND type IN ('index', 'trigger') AND sql IS NOT NULL"
        ).fetchall()
        prior_violations = connection.execute('PRAGMA foreign_key_check').fetchall()
        connection.execute('''CREATE TABLE series_scoped (
            id INTEGER NOT NULL PRIMARY KEY, name VARCHAR(256) NOT NULL,
            description TEXT, target_folder VARCHAR(256), created_at DATETIME NOT NULL
        )''')
        connection.execute('''INSERT INTO series_scoped
            (id, name, description, target_folder, created_at)
            SELECT id, name, description, target_folder, created_at FROM series''')
        connection.execute('DROP TABLE series')
        connection.execute('ALTER TABLE series_scoped RENAME TO series')
        for name, sql in schema:
            if name not in global_indexes:
                connection.execute(sql)
        if connection.execute('PRAGMA foreign_key_check').fetchall() != prior_violations:
            raise RuntimeError('系列作用域迁移破坏了现有外键关系')
        connection.commit()
    except Exception:
        connection.rollback()
        raise
    finally:
        connection.close()
