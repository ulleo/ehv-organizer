"""Packing service — writes each manga into kavita_library as CBZ + ComicInfo.xml.

Rules are defined in CONTEXT.md §四 (spec v1.1). Key invariants:

- Source directories are never modified. Repacking with a changed path
  deletes the old CBZ and prunes empty parent directories (only inside
  kavita_library).
- ``status='packed'`` means the CBZ is fully consistent with the DB.
  Anything that breaks consistency must call :func:`mark_stale` to roll
  the manga back to ``organized``（待重打）.
"""

from __future__ import annotations

import os
import re
import shutil
import zipfile
import zlib
from copy import copy
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any
from uuid import uuid4
from xml.etree import ElementTree as ET

from sqlalchemy.orm import Session

from .models import Manga, Series, TagDefinition, manga_series

# ── Result models ─────────────────────────────────────────────────


@dataclass
class PackResult:
    """Result of packing a single manga."""

    gid: str
    success: bool
    path: str | None = None  # CBZ path relative to kavita_library
    pages: int = 0  # number of top-level files written
    skipped: list[str] = field(default_factory=list)  # skipped subdirs/files (report)
    rebuild: bool = False  # True = source gone, rebuilt from existing CBZ
    error: str | None = None


@dataclass
class BatchPackResult:
    """Result of a batch pack."""

    total: int
    packed: int
    skipped_unchanged: int
    failed: int
    warnings: list[str] = field(default_factory=list)
    errors: list[str] = field(default_factory=list)


# ── Name / label helpers ──────────────────────────────────────────

# Windows-illegal characters (| is replaced by ・ per PLAN.md convention)
_ILLEGAL_CHARS = re.compile(r'[/\\:*?"<>]')
_TRAILING = re.compile(r'[.\s]+$')
_LEADING = re.compile(r'^\s+')


def sanitize_name(name: str) -> str:
    """Sanitize a file/dir name for Windows compatibility.

    Only the two agreed rules (CONTEXT.md §四): illegal chars → ``_``,
    ``|`` → ``・``, trim leading/trailing whitespace and trailing dots.
    No length handling.
    """
    name = _ILLEGAL_CHARS.sub("_", name)
    name = name.replace("|", "・")
    name = _LEADING.sub("", name)
    name = _TRAILING.sub("", name)
    return name


def normalize_chapter(chapter: str | int | float | None) -> str | None:
    """Normalize a chapter label: ``4.0`` → ``4``; ranges kept as-is.

    Single numbers drop a trailing ``.0``; both sides of a range get the
    same treatment (``2.0-3.0`` → ``2-3``). Text chapters (前編, EX…)
    pass through untouched. Accepts numeric input too — pre-migration
    rows still store floats in the VARCHAR column.
    """
    if chapter is None:
        return None
    if isinstance(chapter, float):
        chapter = str(int(chapter)) if chapter == int(chapter) else str(chapter)
    elif isinstance(chapter, int):
        chapter = str(chapter)
    chapter = str(chapter).strip()
    if not chapter:
        return None

    def _one(token: str) -> str:
        m = re.fullmatch(r"(\d+)\.0+", token)
        return m.group(1) if m else token

    m = re.fullmatch(r"(\d+(?:\.\d+)?)-(\d+(?:\.\d+)?)", chapter)
    if m:
        return f"{_one(m.group(1))}-{_one(m.group(2))}"
    return _one(chapter)


def _natural_key(name: str) -> list[Any]:
    """Sort key ordering embedded numbers numerically (2 < 10 < 0012)."""
    return [int(p) if p.isdigit() else p for p in re.split(r"(\d+)", name)]


# ── Series lookup ─────────────────────────────────────────────────


def _series_info(session: Session, manga: Manga) -> tuple[Series, str | None] | None:
    """Return (series, chapter) for a manga, or None when not in a series.

    The data model allows multiple series per manga, but the domain says
    one manga belongs to exactly one (CONTEXT.md §四) — the first
    association by sort_order wins and the anomaly is reported by the
    pack report, not silently dropped.
    """
    rows = (
        session.execute(
            manga_series.select()
            .where(manga_series.c.manga_gid == manga.gid)
            .order_by(manga_series.c.sort_order, manga_series.c.series_id)
        )
        .fetchall()
    )
    if not rows:
        return None
    series = session.query(Series).filter(Series.id == rows[0].series_id).first()
    if series is None:
        return None
    return series, rows[0].chapter


# ── SP (special) numbering ────────────────────────────────────────


def sp_label(chapter: str | int | float | None) -> str | None:
    """Format a special's label from its chapter field: '1'/'01'/'1.0' → 'SP01'.

    The number is user-authored: the series chapter box doubles as the
    SP number once the manga is marked special (no separate field).
    Non-numeric, fractional, empty input yields None — the pack then
    omits the index and Kavita's natural sort takes over. Kavita's
    ``Parser.ParseSpecialIndex`` only reads the **filename** ``SP{nn}``
    token; the XML cannot carry it.
    """
    norm = normalize_chapter(chapter)
    if norm is None:
        return None
    try:
        value = float(norm)
    except ValueError:
        return None
    if not value.is_integer() or value < 0:
        return None
    return f"SP{int(value):02d}"


# ── Path computation ──────────────────────────────────────────────


def _path_candidates(session: Session, manga: Manga) -> list[str]:
    """Possible CBZ rel paths (relative to kavita_library), in preference order.

    Non-series: ``{target_folder}/{final_title}.cbz``.
    Series member: ``{target_folder}/{系列名}/{章节号}.cbz`` (members
    without a chapter fall back to final_title). The gid-suffixed
    variant is the collision fallback for same-name neighbours.
    """
    folder = sanitize_name(manga.target_folder or "")
    info = _series_info(session, manga)
    if info:
        series, chapter = info
        sub = sanitize_name(series.name)
        if manga.is_special:
            # SP member: the filename SP{nn} token is the only sort key
            # Kavita's Specials tab reads; the stem names the work. A
            # missing/invalid number drops the token — title-only name
            label = sp_label(chapter)
            name = manga.sub_title or manga.final_title or manga.title or manga.gid
            stem = sanitize_name(f"{label} {name}" if label else name)
        else:
            label = normalize_chapter(chapter)
            stem = sanitize_name(label if label else (manga.final_title or manga.title or manga.gid))
        base = f"{folder}/{sub}/{stem}"
    else:
        stem = sanitize_name(manga.final_title or manga.title or manga.gid)
        base = f"{folder}/{stem}"
    gid = sanitize_name(manga.gid)
    return [f"{base}.cbz", f"{base} [{gid}].cbz"]


def _exclusive_library_path(session: Session, manga: Manga, root: Path, rel: str) -> bool:
    """A library file belongs to one record even when temporarily missing."""
    path = root / rel
    if Path(rel).is_absolute() or '..' in Path(rel).parts or path.is_symlink():
        return False
    try:
        resolved = path.resolve()
        if not resolved.is_relative_to(root.resolve()):
            return False
        if manga.source_path and resolved.is_relative_to(Path(manga.source_path).resolve()):
            return False
    except (OSError, RuntimeError):
        return False
    return session.query(Manga.gid).filter(
        Manga.packed_path == rel, Manga.gid != manga.gid
    ).first() is None


def _can_use_path(session: Session, manga: Manga, kavita_root: Path, rel: str) -> bool:
    if not _exclusive_library_path(session, manga, kavita_root, rel):
        return False
    path = kavita_root / rel
    if not path.exists():
        return True
    if not path.is_file():
        return False
    known = manga.packed_path == rel
    try:
        with zipfile.ZipFile(path) as archive:
            for info in archive.infolist():
                if info.filename.casefold() != "comicinfo.xml":
                    continue
                xml = ET.fromstring(archive.read(info))
                for element in xml.findall("Gid"):
                    gid = (element.text or "").strip()
                    if gid and gid != manga.gid:
                        return False
                    known = known or gid == manga.gid
    except (OSError, zipfile.BadZipFile, ET.ParseError, RuntimeError, NotImplementedError,
            EOFError, zlib.error):
        return False
    return known


def _resolve_rel_path(session: Session, manga: Manga, kavita_root: Path) -> str:
    """Pick the concrete rel path: keep our own artifact, else first free name."""
    old = manga.packed_path
    candidates = _path_candidates(session, manga)
    if old in candidates:
        # Prefer the recorded name, including its GID suffix, if still ours.
        candidates.remove(old)
        candidates.insert(0, old)
    for cand in candidates:
        if _can_use_path(session, manga, kavita_root, cand):
            return cand
    raise ValueError("名称冲突：普通名称和 GID 后缀名称均被占用，请调整标题或分组")


# ── ComicInfo.xml ─────────────────────────────────────────────────

# Icon markers embedded in EhTagTranslation display names ("![](url)名前")
_ICON_MARKER = re.compile(r"!\[[^\]]*\]\([^)]*\)")
_WHITESPACE = re.compile(r"\s+")

# Genre whitelist (CONTEXT.md §四); comparison is case-insensitive so the
# DB's "Non-H"/"Misc"/"Western" spellings match.
_GENRE_VALUES = frozenset(
    {"Manga", "Doujinshi", "Game CG", "Cosplay", "Artist CG", "Non-H", "Misc", "Western"}
)

# language field values (EhViewer SIMPLE_LANGUAGE: ZH/EN/JA/…) → ISO 639-1
_LANGUAGE_ISO_MAP = {
    "zh": "zh", "en": "en", "ja": "ja", "ko": "ko", "fr": "fr", "de": "de",
    "es": "es", "ru": "ru", "it": "it", "pt": "pt", "th": "th", "vi": "vi",
    "pl": "pl", "hu": "hu", "nl": "nl", "cs": "cs", "id": "id", "ar": "ar",
    "he": "he", "fi": "fi", "da": "da", "no": "no", "sv": "sv", "mn": "mn",
    "la": "la", "eo": "eo", "tl": "tl", "bg": "bg", "ro": "ro", "tr": "tr",
    "el": "el", "lt": "lt", "lv": "lv", "et": "et", "sk": "sk", "sl": "sl",
    "sr": "sr", "hr": "hr", "uk": "uk",
}

# language: tag names → ISO 639-1 (fallback when the language field is empty)
_LANGUAGE_TAG_MAP = {
    "chinese": "zh", "japanese": "ja", "english": "en", "korean": "ko",
    "french": "fr", "german": "de", "spanish": "es", "russian": "ru",
    "italian": "it", "portuguese": "pt", "thai": "th", "vietnamese": "vi",
    "polish": "pl", "hungarian": "hu", "dutch": "nl", "czech": "cs",
    "indonesian": "id", "arabic": "ar", "hebrew": "he", "finnish": "fi",
    "danish": "da", "norwegian": "no", "swedish": "sv", "mongolian": "mn",
    "latin": "la", "esperanto": "eo", "tagalog": "tl", "bulgarian": "bg",
    "romanian": "ro", "turkish": "tr", "greek": "el", "lithuanian": "lt",
    "latvian": "lv", "estonian": "et", "slovak": "sk", "slovenian": "sl",
    "serbian": "sr", "croatian": "hr", "ukrainian": "uk",
}


def _strip_icons(text: str) -> str:
    """Remove markdown-image icon markers from a translated tag name."""
    return _WHITESPACE.sub(" ", _ICON_MARKER.sub("", text)).strip()


def format_tag(tag_definition: TagDefinition) -> str:
    """Uniform tag format used by every tag-ish ComicInfo field.

    ``显示名(namespace:原名)`` with translation, icons stripped; plain
    ``namespace:原名`` without (or when the translation equals the name).
    """
    ns = tag_definition.namespace
    name = tag_definition.name
    display = _strip_icons(tag_definition.display_name or "")
    if display and display != name:
        return f"{display}({ns}:{name})"
    return f"{ns}:{name}"


def _tags_by_namespace(manga: Manga) -> dict[str, list[TagDefinition]]:
    grouped: dict[str, list[TagDefinition]] = {}
    for tag in manga.tags:
        if tag.tag_definition:
            grouped.setdefault(tag.tag_definition.namespace, []).append(tag.tag_definition)
    return grouped


def _genre(category: str | None) -> str:
    if category and category.lower() in {g.lower() for g in _GENRE_VALUES}:
        return next(g for g in _GENRE_VALUES if g.lower() == category.lower())
    return ""


def _language_iso(manga: Manga) -> str:
    raw = (manga.language or "").strip().lower()
    if raw:
        if raw in _LANGUAGE_ISO_MAP:
            return _LANGUAGE_ISO_MAP[raw]
        if len(raw) == 2 and raw.isalpha():
            return raw
        # Full names occasionally land in this field ("chinese")
        if raw in _LANGUAGE_TAG_MAP:
            return _LANGUAGE_TAG_MAP[raw]
    # Fallback: the first language: tag with a known mapping
    for td in _tags_by_namespace(manga).get("language", []):
        iso = _LANGUAGE_TAG_MAP.get(td.name.lower())
        if iso:
            return iso
    return ""


def _web_url(manga: Manga) -> str:
    if manga.url:
        return manga.url
    if manga.token and manga.gid.startswith("ehv:"):
        return f"https://exhentai.org/g/{manga.gid.split(':', 1)[1]}/{manga.token}"
    return ""


def build_comicinfo(session: Session, manga: Manga) -> bytes:
    """Build the ComicInfo.xml payload for a manga (CONTEXT.md §四 mapping)."""
    root = ET.Element("ComicInfo")

    def add(tag: str, value: str | None) -> None:
        if value:
            ET.SubElement(root, tag).text = value

    grouped = _tags_by_namespace(manga)
    info = _series_info(session, manga)

    if info:
        series, chapter = info
        if manga.is_special:
            # SP member: <Format>Special</Format> forces IsSpecial=true
            # (exact, case-sensitive match). Kavita's special branch
            # ignores the parsed number (DefaultChapter) and the sort
            # comes from the filename SP{nn} — but the number is still
            # recorded in XML for readers/tools.
            sp = sp_label(chapter)  # may be None — no number segment
            name = manga.sub_title or manga.final_title or manga.title or ""
            add("Title", " ".join(p for p in (series.name, sp, name) if p))
            add("Series", series.name)
            add("Format", "Special")
            add("Number", sp)
        else:
            number = normalize_chapter(chapter) or ""
            # [系列名] [章节号] [sub_title] joined with single spaces, empty
            # segments skipped
            add("Title", " ".join(p for p in (series.name, number, manga.sub_title or "") if p))
            add("Series", series.name)
            add("Number", number)
            if not number:
                # Chapter-less member: with no volume/chapter info Kavita
                # would file it as a Special — give it Volume 1 instead
                add("Volume", "1")
    else:
        title = manga.final_title or manga.title
        add("Title", title)
        # Kavita treats a parsed series with no volume/chapter info as a
        # Special grouped under the folder-name series; a standalone work
        # therefore carries its own Series + Volume 1 (CONTEXT.md §四).
        # A leftover is_special is inert here — regular standalone pack.
        add("Series", title)
        add("Volume", "1")

    # sub_title is recorded as a custom element for EVERY manga; series
    # members additionally carry it inside Title
    add("SubTitle", manga.sub_title)

    def tag_field(namespaces: list[str]) -> str:
        defs: list[TagDefinition] = []
        for ns in namespaces:
            defs.extend(grouped.get(ns, []))
        return ", ".join(format_tag(d) for d in defs)

    add("Writer", tag_field(["artist", "cosplayer"]))
    add("Characters", tag_field(["character"]))
    add("Teams", tag_field(["group"]))
    add("Coser", tag_field(["cosplayer"]))
    add("Genre", _genre(manga.category))
    add("Tags", ", ".join(format_tag(td) for defs in grouped.values() for td in defs))
    add("LanguageISO", _language_iso(manga))
    add("Web", _web_url(manga))
    add("Notes", manga.notes)
    add("Gid", manga.gid)

    ET.indent(root)
    return ET.tostring(root, encoding="utf-8", xml_declaration=True)


def packed_problem(session: Session, manga: Manga, root: Path) -> str | None:
    """Use the same evidence to restore green on scan and skip a batch item."""
    rel = manga.packed_path
    if not rel or not (root / rel).is_file():
        return "CBZ 不存在"
    if not _exclusive_library_path(session, manga, root, rel):
        return "CBZ 路径不安全或被其他记录占用"
    if (not manga.target_folder or manga.target_folder == "_unknown"
            or rel not in _path_candidates(session, manga)):
        return "CBZ 路径与当前整理结果不一致"
    try:
        with zipfile.ZipFile(root / rel) as archive:
            metadata = [entry for entry in archive.infolist()
                        if entry.filename.casefold() == "comicinfo.xml"]
            if len(metadata) != 1:
                return "ComicInfo 元数据缺失或存在多个同名条目"
            stored = archive.read(metadata[0])
        if stored != build_comicinfo(session, manga):
            return "ComicInfo 与当前数据库不一致"
    except (OSError, zipfile.BadZipFile, KeyError, ValueError, RuntimeError,
            EOFError, zlib.error) as exc:
        return f"CBZ 元数据无法读取：{exc}"
    return None


# ── CBZ writing ───────────────────────────────────────────────────


def _atomic_write_cbz(dest: Path, write_entries) -> None:
    """Write a CBZ via temp file + atomic rename.

    Entries default to STORED: the payload is JPEG/PNG, which deflate
    can't shrink (measured: 0.2% for 20× the time) — only the small
    ComicInfo.xml pays for compression and opts into DEFLATED itself.
    """
    dest.parent.mkdir(parents=True, exist_ok=True)
    tmp = dest.with_name(f".ehv-{uuid4().hex}.tmp")
    try:
        with zipfile.ZipFile(tmp, "w", zipfile.ZIP_STORED) as zf:
            write_entries(zf)
        os.replace(tmp, dest)
    finally:
        if tmp.exists():
            tmp.unlink()


def _prune_empty_parents(directory: Path, stop_at: Path) -> None:
    """Delete now-empty directories up to (excluding) the library root."""
    directory = directory.resolve()
    stop_at = stop_at.resolve()
    while directory != stop_at and stop_at in directory.parents:
        try:
            directory.rmdir()
        except OSError:
            return  # not empty (or error) — stop here
        directory = directory.parent


def _backup_target(dest: Path) -> Path | None:
    """Keep an existing target recoverable until SQLite accepts the new path."""
    if not dest.exists():
        return None
    backup = dest.with_name(f".ehv-{uuid4().hex}.bak")
    try:
        os.link(dest, backup)
    except OSError:
        # Some library volumes do not support hard links.
        try:
            shutil.copy2(dest, backup)
        except OSError:
            backup.unlink(missing_ok=True)
            raise
    return backup


def _cleanup_after_commit(
    previous: Path, identity: os.stat_result, root: Path, result: PackResult,
) -> None:
    """A failed cleanup must not undo a committed pack or stop its batch."""
    try:
        if not previous.exists():
            return
        if not os.path.samestat(identity, previous.lstat()):
            result.skipped.append(f"文件已变化，保留旧件：{previous.relative_to(root)}")
            return
        previous.unlink()
        _prune_empty_parents(previous.parent, root)
    except OSError as exc:
        result.skipped.append(f"旧件清理失败：{previous.relative_to(root)}（{exc}）")


def _pack_from_source(manga: Manga, dest: Path, xml_bytes: bytes) -> PackResult:
    """Pack from the source directory: top-level files, natural order."""
    source = Path(manga.source_path)
    files: list[Path] = []
    skipped: list[str] = []
    for entry in sorted(source.iterdir(), key=lambda p: _natural_key(p.name)):
        if entry.name.startswith("."):
            continue  # hidden files are excluded silently
        if entry.is_dir():
            skipped.append(f"子目录跳过: {entry.name}/")
            continue
        if entry.is_file():
            if entry.name.lower() == "comicinfo.xml":
                skipped.append(f"保留元数据文件跳过: {entry.name}")
                continue
            files.append(entry)

    def _write(zf: zipfile.ZipFile) -> None:
        zf.writestr("ComicInfo.xml", xml_bytes, compress_type=zipfile.ZIP_DEFLATED)
        for f in files:
            zf.write(f, arcname=f.name)

    _atomic_write_cbz(dest, _write)
    return PackResult(
        gid=manga.gid,
        success=True,
        pages=len(files),
        skipped=skipped,
    )


def _rebuild_from_cbz(manga: Manga, dest: Path, old_abs: Path, xml_bytes: bytes) -> PackResult:
    """No-source repack: move/rename + rewrite ComicInfo, images copied as-is."""
    with zipfile.ZipFile(old_abs) as zin:
        infos = [i for i in zin.infolist() if i.filename.lower() != "comicinfo.xml"]
        def _write(zf: zipfile.ZipFile) -> None:
            zf.writestr("ComicInfo.xml", xml_bytes, compress_type=zipfile.ZIP_DEFLATED)
            for info in infos:
                # ZipFile retains these ZipInfo objects for reading. Output
                # settings (and writestr's mutations) must not change them.
                output_info = copy(info)
                output_info.compress_type = zipfile.ZIP_STORED
                zf.writestr(output_info, zin.read(info))

        _atomic_write_cbz(dest, _write)
        pages = len(infos)
    return PackResult(
        gid=manga.gid,
        success=True,
        pages=pages,
        rebuild=True,
    )


# ── Public interface ──────────────────────────────────────────────


def pack_manga(session: Session, gid: str, kavita_root: Path) -> PackResult:
    """Pack one manga into kavita_library as a CBZ.

    Guards, path resolution, atomic write, old-artifact cleanup and the
    status transition to ``packed`` all live here. Commits on success.
    """
    manga = session.query(Manga).filter(Manga.gid == gid).first()
    if manga is None:
        return PackResult(gid=gid, success=False, error=f"Manga not found: {gid}")
    result = _pack_record(session, manga, kavita_root)
    # A failed repair must not leave a missing or foreign archive green.
    if not result.success and manga.status == "packed" and packed_problem(session, manga, kavita_root):
        try:
            mark_stale(session, gid)
            session.commit()
        except Exception as exc:
            session.rollback()
            result.error = f"{result.error}；更新待重打状态失败：{exc}"
    return result


def _pack_record(session: Session, manga: Manga, kavita_root: Path) -> PackResult:
    gid = manga.gid
    # Load tags before zip writing so relationship access can't fail mid-write
    _ = [t.tag_definition for t in manga.tags]

    if not manga.target_folder or manga.target_folder == "_unknown":
        return PackResult(gid=gid, success=False, error="未分组（_unknown / 待整理），先整理到位再打包")

    old_abs = (kavita_root / manga.packed_path) if manga.packed_path else None
    source_dir = Path(manga.source_path) if manga.source_path else None
    has_source = source_dir is not None and source_dir.is_dir()

    if not has_source and not (old_abs and old_abs.is_file()):
        return PackResult(
            gid=gid,
            success=False,
            error="源目录不存在，且没有已打包的 CBZ 可供重建（先扫描或恢复源目录）",
        )

    if old_abs and (old_abs.exists() or old_abs.is_symlink()) and not _can_use_path(
        session, manga, kavita_root, manga.packed_path
    ):
        return PackResult(
            gid=gid,
            success=False,
            error=f"名称冲突：旧 CBZ 归属不明或 GID 不一致，保留原文件：{manga.packed_path}",
        )

    try:
        rel = _resolve_rel_path(session, manga, kavita_root)
    except ValueError as e:
        return PackResult(gid=gid, success=False, error=str(e))
    dest = kavita_root / rel
    xml_bytes = build_comicinfo(session, manga)

    # For a move the old path remains the recovery copy. An in-place
    # replacement (or another owned destination) also needs a rollback copy.
    backup = None
    try:
        old_stat = old_abs.lstat() if old_abs and old_abs != dest and old_abs.exists() else None
        backup = _backup_target(dest)
        if has_source:
            result = _pack_from_source(manga, dest, xml_bytes)
        else:
            result = _rebuild_from_cbz(manga, dest, old_abs, xml_bytes)
    except Exception as exc:
        message = f"打包失败: {exc}"
        if backup:
            try:
                backup.unlink(missing_ok=True)
            except OSError as cleanup_error:
                message += f"；备份清理失败：{cleanup_error}"
        return PackResult(gid=gid, success=False, error=message)

    manga.packed_path = rel
    manga.status = "packed"
    published = None
    try:
        published = dest.lstat()
        session.commit()
    except Exception as exc:
        session.rollback()
        message = f"数据库更新失败: {exc}"
        try:
            if (dest.exists() or dest.is_symlink()) and (
                published is None or not os.path.samestat(published, dest.lstat())
            ):
                raise OSError(f"打包目标已被替换，未覆盖：{rel}")
            if backup:
                os.replace(backup, dest)
            else:
                dest.unlink(missing_ok=True)
                _prune_empty_parents(dest.parent, kavita_root)
        except OSError as rollback_error:
            message += f"；请检查文件 {(backup or dest).relative_to(kavita_root)}：{rollback_error}"
        return PackResult(gid=gid, success=False, error=message)

    if backup:
        try:
            backup.unlink()
        except OSError as exc:
            result.skipped.append(f"备份清理失败：{backup.relative_to(kavita_root)}（{exc}）")
    if old_stat:
        _cleanup_after_commit(old_abs, old_stat, kavita_root, result)

    # Report path relative to kavita_library
    result.path = rel
    return result


def pack_batch(
    session: Session,
    gids: list[str],
    kavita_root: Path,
    task_manager=None,
) -> BatchPackResult:
    """Pack multiple manga; packed-and-unchanged ones are skipped."""
    total = len(gids)
    packed = 0
    skipped_unchanged = 0
    failed = 0
    warnings: list[str] = []
    errors: list[str] = []

    if task_manager:
        task_manager.update(
            total=total, phase="packing", message=f"Found {total} manga to pack"
        )

    for idx, gid in enumerate(gids, 1):
        manga = session.query(Manga).filter(Manga.gid == gid).first()
        title = (manga.final_title or manga.title or gid)[:30] if manga else gid
        if task_manager:
            task_manager.update(
                current=idx,
                message=f"正在打包 ({idx}/{total}): {title}",
            )
        if manga is None:
            failed += 1
            errors.append(f"{gid}: manga not found")
            continue

        if manga.status == "packed" and packed_problem(session, manga, kavita_root) is None:
            skipped_unchanged += 1
            continue

        # One manga should belong to at most one series — report anomalies
        rows = session.execute(
            manga_series.select().where(manga_series.c.manga_gid == gid)
        ).fetchall()
        if len(rows) > 1:
            warnings.append(f"{gid}: 属于 {len(rows)} 个系列，打包仅采用第一个（数据模型异常）")

        result = pack_manga(session, gid, kavita_root)
        if result.success:
            packed += 1
            if result.skipped:
                warnings.append(f"{gid}: {'; '.join(result.skipped)}")
        else:
            failed += 1
            errors.append(f"{gid}: {result.error}")

    if task_manager:
        task_manager.update(
            message=f"打包完成：{packed} 成功 / {skipped_unchanged} 跳过 / {failed} 失败"
        )

    return BatchPackResult(
        total=total,
        packed=packed,
        skipped_unchanged=skipped_unchanged,
        failed=failed,
        warnings=warnings,
        errors=errors,
    )


def packable_gids(session: Session) -> list[str]:
    """All manga eligible for whole-library packing.

    Grouped manga only (target_folder set and not _unknown); status is
    deliberately not filtered — pack_batch verifies each packed member
    before skipping it, while pending manga with
    a placement are packable per the single-pack rule.
    """
    return [
        row[0]
        for row in session.query(Manga.gid)
        .filter(Manga.target_folder.isnot(None), Manga.target_folder != "_unknown")
        .all()
    ]


def mark_stale(session: Session, *gids: str) -> int:
    """Roll packed manga back to organized（待重打）.

    Only ever downgrades ``packed`` → ``organized``; never touches other
    statuses and never repacks. The caller owns the commit.
    """
    if not gids:
        return 0
    count = 0
    for manga in (
        session.query(Manga)
        .filter(Manga.gid.in_(gids), Manga.status == "packed")
        .all()
    ):
        manga.status = "organized"
        count += 1
    return count
