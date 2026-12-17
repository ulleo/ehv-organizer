"""Generate old archives with the actual legacy packer, never the Go writer."""
from contextlib import closing
from pathlib import Path
import shutil
import sqlite3
import sys

import yaml

from ehv_organizer.config import Config
from ehv_organizer.database import init_db, make_engine, make_session_factory
from ehv_organizer.models import Manga, Series, Tag, TagDefinition, manga_series
from ehv_organizer.packer import mark_stale, pack_manga
from ehv_organizer.scanner import scan_directory

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "tests"))
from ehviewer_db_factory import create_ehviewer_db

FILES = {
    "database": "organizer.db",
    "ehviewer_download": "downloads",
    "ehviewer_database": "export.db",
    "kavita_library": "library",
    "translations": "translations.json",
}
IDS = range(101, 109)


def config(root):
    root.mkdir()
    data = {"paths": {key: str(root / name) for key, name in FILES.items()}}
    path = root / "config.yaml"
    path.write_text(yaml.safe_dump(data, allow_unicode=True), encoding="utf-8")
    return Config(path)


def seed(root):
    cfg = config(root)
    src = cfg.ehviewer_download_path
    for n in IDS:
        folder = src / f"{n}-原题{n}"
        (folder / "sub").mkdir(parents=True)
        for name in ("10.jpg", "2.jpg", ".ignore", "sub/1.jpg", "COMICINFO.xml"):
            (folder / name).write_bytes(f"fixture-{n}-{name}".encode())
    create_ehviewer_db(
        cfg.ehviewer_database_path,
        [dict(gid=n, title=f"导入{n} %_", token=f"test{n}", category=2, simple_language="JA") for n in IDS],
        [dict(gid=101, artist="zeta", group="club", language="japanese", misc="one,two,one")],
    )
    engine = make_engine(cfg.database_path)
    init_db(engine)
    with make_session_factory(engine)() as session:
        assert scan_directory(cfg, session).new == len(IDS)
        session.add(Series(id=42, name="四季", description="说明", target_folder="作者"))
        session.flush()
        for n in IDS[:-1]:
            m = session.get(Manga, f"ehv:{n}")
            m.final_title = "Café|A & B:问?" if n in (101, 107) else f"整理{n}"
            m.target_folder, m.status, m.notes = "作者", "organized", f"手工 <{n}> & '备注'"
            if n in (102, 103, 104):
                m.is_special = n == 104
                m.sub_title = f"插曲{n}"
                session.execute(manga_series.insert().values(
                    manga_gid=m.gid, series_id=42, sort_order=110-n,
                    chapter={102: "1", 103: "2-3", 104: "4"}[n],
                ))
            if n == 101:
                for ns, name, label, origin in [
                    ("artist", "alpha", "![](icon) 甲 & 乙", "manual"),
                    ("cosplayer", "echo", None, "exhentai"),
                    ("character", "beta", None, None),
                ]:
                    m.tags.append(Tag(origin=origin, tag_definition=TagDefinition(
                        namespace=ns, name=name, display_name=label,
                        source="user" if origin == "manual" else "ehtagtranslation",
                    )))
        session.commit()
        for n in IDS[:-1]:
            result = pack_manga(session, f"ehv:{n}", cfg.kavita_library_path, download_root=src)
            assert result.success, result
        session.get(Manga, "ehv:106").notes = "改过备注，还没重打"
        mark_stale(session, "ehv:106")
        session.commit()
    engine.dispose()


def read_db(path):
    return closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True))


def clone(source, dest):
    cfg = config(dest)
    # Omit 105 at creation time, leaving each completed download tree untouched.
    shutil.copytree(source / "downloads", cfg.ehviewer_download_path, ignore=shutil.ignore_patterns("105-*"))
    shutil.copyfile(source / "export.db", cfg.ehviewer_database_path)
    shutil.copytree(source / "library", cfg.kavita_library_path)
    with read_db(source / "organizer.db") as original, closing(sqlite3.connect(cfg.database_path)) as db:
        original.backup(db)
        for gid, path in original.execute("SELECT gid,source_path FROM manga"):
            target = cfg.ehviewer_download_path / Path(path).relative_to(source / "downloads")
            assert target.exists() == (gid != "ehv:105")
            db.execute("UPDATE manga SET source_path=? WHERE gid=?", (str(target), gid))
        db.commit()
