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
import zipfile
import zlib
from contextlib import ExitStack, contextmanager
from copy import copy
from dataclasses import dataclass, field
from lzma import LZMAError
from pathlib import Path
from typing import Any, BinaryIO
from unicodedata import normalize
from uuid import uuid4
from xml.etree import ElementTree as ET

from sqlalchemy.orm import Session

from .database import begin_immediate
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


def _case_insensitive(directory: Path) -> bool:
    """Check an existing directory without creating probe files in the library."""
    for parent in (directory, *directory.parents):
        alternate = parent.name.swapcase()
        if alternate == parent.name:
            continue
        try:
            if parent.is_dir():
                return parent.samefile(parent.with_name(alternate))
        except FileNotFoundError:
            return False
    return os.path.normcase("A") == os.path.normcase("a")


class LibraryPaths:
    """Index the actual paths claimed by records once per scan or pack batch."""

    def __init__(self, session: Session, root: Path, download_root: Path | None = None):
        self.root = root.resolve()
        self.ignore_case = _case_insensitive(self.root)
        self.downloads = self.key(download_root) if download_root else None
        self.owners: dict[Path, set[str]] = {}
        for gid, rel in session.query(Manga.gid, Manga.packed_path).filter(Manga.packed_path.isnot(None)):
            self.claim(gid, rel)

    def _normalize(self, name: str) -> str:
        return normalize("NFC", name).casefold() if self.ignore_case else name

    def key(self, path: Path) -> Path:
        return Path(self._normalize(str(path.resolve())))

    def claim(self, gid: str, rel: str, previous: str | None = None) -> None:
        try:
            if previous:
                self.owners.get(self.key(self.root / previous), set()).discard(gid)
            self.owners.setdefault(self.key(self.root / rel), set()).add(gid)
        except (OSError, RuntimeError, ValueError):
            # A cyclic link cannot be a usable destination. Reject that item
            # in allows(), without preventing unrelated records from packing.
            return

    def still_available(self, session: Session, manga: Manga, rel: str) -> bool:
        """Repeat the ownership check under the writer lock, including new reservations."""
        if not self.allows(manga, rel):
            return False
        target = self.key(self.root / rel)
        reservations = session.query(Manga.packed_path).filter(
            Manga.gid != manga.gid, Manga.packed_path.isnot(None),
        )
        for (other,) in reservations:
            # Resolve aliases only for matching filenames. Library paths
            # permit directory aliases, but never a symlink as the file.
            if self._normalize(other.rsplit(os.sep, 1)[-1]) != target.name:
                continue
            try:
                if self.key(self.root / other) == target:
                    return False
            except (OSError, RuntimeError, ValueError):
                continue
        return True

    def allows(self, manga: Manga, rel: str) -> bool:
        path = self.root / rel
        try:
            if Path(rel).is_absolute() or ".." in Path(rel).parts or path.is_symlink():
                return False
            key = self.key(path)
            if not key.is_relative_to(self.key(self.root)):
                return False
            if self.downloads and key.is_relative_to(self.downloads):
                return False
            if manga.source_path and key.is_relative_to(self.key(Path(manga.source_path))):
                return False
        except (OSError, RuntimeError, ValueError):
            return False
        return not self.owners.get(key, set()).difference({manga.gid})


def _can_use_path(paths: LibraryPaths, manga: Manga, rel: str) -> bool:
    if not paths.allows(manga, rel):
        return False
    path = paths.root / rel
    if not path.exists():
        return True
    if not path.is_file():
        return False
    try:
        with zipfile.ZipFile(path) as archive:
            return _owned_archive(archive, manga, rel)
    except (OSError, zipfile.BadZipFile, ET.ParseError, LookupError, ValueError, RuntimeError,
            EOFError, zlib.error, LZMAError):
        return False


def _owned_archive(archive: zipfile.ZipFile, manga: Manga, rel: str) -> bool:
    known = manga.packed_path == rel
    for info in archive.infolist():
        if info.filename.casefold() != "comicinfo.xml":
            continue
        xml = ET.fromstring(archive.read(info))
        for element in xml.findall("Gid"):
            gid = (element.text or "").strip()
            if gid and gid != manga.gid:
                return False
            known = known or gid == manga.gid
    return known


def _file_version(path: Path) -> tuple[int, int, int, int] | None:
    try:
        info = path.lstat()
    except FileNotFoundError:
        return None
    return _identity(info)


def _identity(info: os.stat_result) -> tuple[int, int, int, int]:
    return info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns


@contextmanager
def _verified_copy(manga: Manga, path: Path | None, rel: str, version: tuple | None):
    """Validate and copy from a single open file, even if a directory alias changes."""
    if path is None:
        yield None
        return
    with path.open("rb") as source:
        if _identity(os.fstat(source.fileno())) != version:
            raise ValueError("旧 CBZ 已变化，请核对后重试")
        with zipfile.ZipFile(source) as archive:
            if not _owned_archive(archive, manga, rel):
                raise ValueError("旧 CBZ 归属已变化，请核对后重试")
            yield archive


def _resolve_rel_path(session: Session, manga: Manga, paths: LibraryPaths):
    """Keep an owned name, or reserve a free candidate. Capture identity before validation."""
    old = manga.packed_path
    candidates = _path_candidates(session, manga)
    if old in candidates:
        candidates.remove(old)
        candidates.insert(0, old)
    for cand in candidates:
        path = paths.root / cand
        version = _file_version(path)
        if _can_use_path(paths, manga, cand):
            return cand, version, path.resolve()
    raise ValueError("名称冲突或路径不安全：请检查书库、下载目录和同名作品")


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


def packed_problem(session: Session, manga: Manga, root: Path | LibraryPaths) -> str | None:
    """Use the same evidence to restore green on scan and skip a batch item."""
    paths = root if isinstance(root, LibraryPaths) else LibraryPaths(session, root)
    root = paths.root
    rel = manga.packed_path
    if rel and not paths.allows(manga, rel):
        return "CBZ 路径不安全或被其他记录占用"
    if not rel or not (root / rel).is_file():
        return "CBZ 不存在"
    if (not manga.target_folder or manga.target_folder == "_unknown"
            or rel not in _path_candidates(session, manga)):
        return "CBZ 路径与当前整理结果不一致"
    try:
        with zipfile.ZipFile(root / rel) as archive:
            metadata = [entry for entry in archive.infolist()
                        if entry.filename.casefold() == "comicinfo.xml"]
            if len(metadata) != 1:
                return "ComicInfo 元数据缺失或存在多个同名条目"
            if not any(not entry.is_dir() and entry != metadata[0] for entry in archive.infolist()):
                return "CBZ 缺少元数据以外的内容"
            stored = archive.read(metadata[0])
        if stored != build_comicinfo(session, manga):
            return "ComicInfo 与当前数据库不一致"
    except (OSError, zipfile.BadZipFile, KeyError, ValueError, RuntimeError,
            EOFError, zlib.error, LZMAError) as exc:
        return f"CBZ 元数据无法读取：{exc}"
    return None


# ── CBZ writing ───────────────────────────────────────────────────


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


class _TargetDirectory:
    """Keep file operations in the verified directory if its path is redirected."""

    def __init__(self, root: Path, parent: Path, handles: ExitStack, created: list[Path]):
        self.fd = None
        directory = root
        root.mkdir(parents=True, exist_ok=True)
        if os.open in os.supports_dir_fd:
            flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
            self.fd = os.open(root, flags)
            handles.callback(os.close, self.fd)
        for name in parent.relative_to(root).parts:
            directory /= name
            if directory.resolve() != directory:
                raise ValueError("书库目录已变化，已停止写入")
            if not directory.is_dir():
                os.mkdir(self._name(directory), dir_fd=self.fd)
                created.append(directory)
            if self.fd is not None:
                self.fd = os.open(name, flags, dir_fd=self.fd)
                handles.callback(os.close, self.fd)
        if parent.resolve() != parent or (self.fd is not None
                and not os.path.samestat(os.fstat(self.fd), parent.stat())):
            raise ValueError("书库目录已变化，已停止写入")

    def _name(self, path: Path) -> Path:
        # Platforms without directory descriptors retain the resolved path.
        return Path(path.name) if self.fd is not None else path

    def create(self, path: Path) -> BinaryIO:
        fd = os.open(self._name(path), os.O_WRONLY | os.O_EXCL | os.O_CREAT, 0o666, dir_fd=self.fd)
        return os.fdopen(fd, "wb")

    def version(self, path: Path) -> tuple | None:
        try:
            info = os.stat(self._name(path), dir_fd=self.fd, follow_symlinks=False)
        except FileNotFoundError:
            return None
        return _identity(info)

    def unlink(self, path: Path) -> None:
        try:
            os.unlink(self._name(path), dir_fd=self.fd)
        except FileNotFoundError:
            pass

    def link_exclusive(self, source: Path, dest: Path) -> None:
        """Never replace a file that arrived under this name."""
        try:
            os.link(self._name(source), self._name(dest), src_dir_fd=self.fd, dst_dir_fd=self.fd)
        except FileExistsError as exc:
            raise FileExistsError("打包期间同名文件已出现，保留现有文件") from exc
        except OSError as exc:
            raise OSError(f"书库无法通过硬链接安全写入文件：{exc}") from exc

    def move_aside(self, dest: Path, tmp: Path) -> Path:
        # Verify hard-link support before touching the old file.
        backup = dest.with_name(f".ehv-{uuid4().hex}.bak")
        self.link_exclusive(tmp, backup)
        try:
            os.replace(self._name(dest), self._name(backup), src_dir_fd=self.fd, dst_dir_fd=self.fd)
        except OSError:
            self.unlink(backup)
            raise
        return backup


def _cleanup_after_commit(
    previous: Path, identity: tuple, root: Path, result: PackResult,
) -> None:
    """A failed cleanup must not undo a committed pack or stop its batch."""
    try:
        if not previous.exists():
            return
        if _file_version(previous) != identity:
            result.skipped.append(f"文件已变化，保留旧件：{previous.relative_to(root)}")
            return
        previous.unlink()
        _prune_empty_parents(previous.parent, root)
    except OSError as exc:
        result.skipped.append(f"旧件清理失败：{previous.relative_to(root)}（{exc}）")


_IMAGE_EXTENSIONS = {".jpg", ".jpeg", ".png", ".gif", ".webp", ".bmp", ".avif", ".jxl",
                     ".tif", ".tiff", ".heic", ".heif", ".apng"}


def _write_archive(manga: Manga, tmp: BinaryIO, previous: zipfile.ZipFile | None, xml: bytes) -> PackResult:
    """Prepare a complete, unpublished archive. An empty directory isn't a source."""
    result = PackResult(gid=manga.gid, success=True)
    source = Path(manga.source_path) if manga.source_path else None
    files = []
    if source and source.is_dir():
        for entry in sorted(source.iterdir(), key=lambda p: _natural_key(p.name)):
            if entry.name.startswith("."):
                continue
            if entry.is_dir():
                result.skipped.append(f"子目录跳过: {entry.name}/")
            elif entry.name.casefold() == "comicinfo.xml":
                result.skipped.append(f"保留元数据文件跳过: {entry.name}")
            elif entry.is_file():
                files.append(entry)

    # A download can contain only a sidecar after its pages disappeared.
    # Keep the complete old payload in that case, just as for an empty source.
    if previous and files and not any(f.suffix.casefold() in _IMAGE_EXTENSIONS for f in files):
        if any(not info.is_dir() and Path(info.filename).suffix.casefold() in _IMAGE_EXTENSIONS
               for info in previous.infolist()):
            files.clear()
            result.skipped.append("源目录未找到图片，已沿用旧 CBZ 内容")

    # Store already compressed images verbatim. Only the generated XML is deflated.
    with zipfile.ZipFile(tmp, "w", zipfile.ZIP_STORED) as archive:
        archive.writestr("ComicInfo.xml", xml, compress_type=zipfile.ZIP_DEFLATED)
        if files:
            for entry in files:
                archive.write(entry, arcname=entry.name)
            result.pages = len(files)
        elif previous:
            result.rebuild = True
            for info in previous.infolist():
                if info.filename.casefold() == "comicinfo.xml":
                    continue
                # writestr mutates ZipInfo. Keep the input metadata intact.
                output = copy(info)
                output.compress_type = zipfile.ZIP_STORED
                archive.writestr(output, previous.read(info))
                if not info.is_dir():
                    result.pages += 1
        if not result.pages:
            raise ValueError("源目录没有可打包的文件，且没有可重建的 CBZ 内容")
    return result


def _lock_and_verify(session: Session, manga: Manga, paths: LibraryPaths, rel: str,
                     xml: bytes, original: tuple) -> Manga:
    """Take the SQLite writer lock only after the expensive ZIP work is done."""
    gid = manga.gid
    begin_immediate(session)
    # Re-read links, series and tag definitions too. None of them is versioned
    # by Manga.updated_at, and a worker's session may have loaded them earlier.
    session.expire_all()
    current = session.get(Manga, gid)
    if (current is None
            or (current.source_path, current.packed_path, current.status) != original
            or rel not in _path_candidates(session, current)
            or build_comicinfo(session, current) != xml):
        raise ValueError("打包期间整理信息已变化，请重新打包")
    if not paths.still_available(session, current, rel):
        raise ValueError("书库路径已变化，已停止写入")
    return current


# ── Public interface ──────────────────────────────────────────────


def pack_manga(
    session: Session, gid: str, kavita_root: Path, *, download_root: Path | None = None,
) -> PackResult:
    """Pack a single work. Never publish into the configured download tree."""
    return _pack_one(session, gid, LibraryPaths(session, kavita_root, download_root))


def _pack_one(session: Session, gid: str, paths: LibraryPaths) -> PackResult:
    manga = session.get(Manga, gid)
    if manga is None:
        return PackResult(gid=gid, success=False, error=f"Manga not found: {gid}")
    with ExitStack() as handles:
        result = _pack_record(session, manga, paths, handles)
    if result.success:
        return result
    # A failed repair must not leave a missing or foreign archive green.
    try:
        current = session.get(Manga, gid)
        if current and current.status == "packed" and packed_problem(session, current, paths):
            mark_stale(session, gid)
            session.commit()
    except Exception as exc:
        session.rollback()
        result.error = f"{result.error}；更新待重打状态失败：{exc}"
    return result


def _record_recovery(session: Session, paths: LibraryPaths, gid: str,
                     recorded: str | None, recovery: str | None) -> None:
    """Keep a displaced archive reachable across rescans and no-source retries."""
    begin_immediate(session)
    session.expire_all()
    current = session.get(Manga, gid)
    if current is None or current.packed_path != recorded:
        session.rollback()
        raise ValueError("入库记录已变化，保留当前记录")
    current.packed_path = recovery
    if current.status == "packed":
        current.status = "organized"
    session.commit()
    if recovery:
        paths.claim(gid, recovery, recorded)


def _pack_record(session: Session, manga: Manga, paths: LibraryPaths, handles: ExitStack) -> PackResult:
    gid = manga.gid
    if not manga.target_folder or manga.target_folder == "_unknown":
        return PackResult(gid=gid, success=False, error="未分组（_unknown / 待整理），先整理到位再打包")

    root = paths.root
    original = (manga.source_path, manga.packed_path, manga.status)
    old_rel = manga.packed_path
    old = root / old_rel if old_rel else None
    backup = published = tmp = None
    created_dirs = []
    try:
        old_version = _file_version(old) if old else None
        if old_version and not _can_use_path(paths, manga, old_rel):
            raise ValueError(f"名称冲突：旧 CBZ 归属不明或 GID 不一致，保留原文件：{old_rel}")

        if old_version:
            old = old.resolve()

        rel, expected, dest = _resolve_rel_path(session, manga, paths)
        if old_version and expected and old_version != expected:
            # A matching GID does not prove that both copies have the same pages.
            raise ValueError(f"同一作品存在两份 CBZ，保留两份文件，请核对路径冲突：{old_rel}、{rel}")
        xml = build_comicinfo(session, manga)
        # Resolve the selected name once. Check the physical destination as
        # well as the logical one before creating even a temporary directory.
        if ((root / rel).resolve() != dest
                or not paths.allows(manga, str(dest.relative_to(root)))):
            raise ValueError("书库目录已变化，已停止写入")
        target = _TargetDirectory(root, dest.parent, handles, created_dirs)
        # A matching GID at the chosen destination is also an owned copy,
        # even when this record has a missing or stale packed_path.
        prior = old if old_version else (dest if expected else None)
        with _verified_copy(manga, prior, old_rel if old_version else rel,
                            old_version or expected) as archive:
            temporary = dest.with_name(f".ehv-{uuid4().hex}.tmp")
            with target.create(temporary) as output:
                tmp = temporary
                result = _write_archive(manga, output, archive, xml)
                output.flush()
                prepared = _identity(os.fstat(output.fileno()))
        manga = _lock_and_verify(session, manga, paths, rel, xml, original)

        if (root / rel).resolve() != dest:
            raise ValueError("打包期间目标目录已变化，请核对后重试")
        if old and (_file_version(old) != old_version
                    or (old_version and (root / old_rel).resolve() != old)):
            raise ValueError("打包期间旧 CBZ 已变化，请核对后重试")
        if _file_version(tmp) != prepared:
            raise ValueError("打包临时文件已变化")
        if expected is not None:
            if _file_version(dest) != expected:
                raise ValueError("打包目标已变化，保留现有文件")
            backup = target.move_aside(dest, tmp)
            if _file_version(backup) != expected:
                raise ValueError("打包目标已变化，保留现有文件")
        target.link_exclusive(tmp, dest)
        published = prepared
        if _file_version(dest) != published:
            raise ValueError("打包目标已被替换，未更新入库状态")
        manga.packed_path = rel
        manga.status = "packed"
        session.commit()
    except Exception as exc:
        session.rollback()
        message = f"打包失败: {exc}"
        try:
            if published:
                # The path may now refer to a different directory. Check
                # the same directory handle that will perform the unlink.
                actual = target.version(dest)
                if actual == published:
                    target.unlink(dest)
                elif actual is not None:
                    raise OSError(f"打包目标已被替换，未覆盖：{rel}")
            if backup:
                target.link_exclusive(backup, dest)
                target.unlink(backup)
        except OSError as rollback_error:
            message += f"；请检查文件 {(backup or dest).relative_to(root)}：{rollback_error}"
            # An external file took the original name while it was vacant.
            # Only register the backup if it is the verified prior archive.
            try:
                if (backup and expected and _file_version(backup) == expected
                        and (not old_version or _file_version(old) != old_version)):
                    _record_recovery(session, paths, gid, old_rel, str(backup.relative_to(root)))
            except Exception as recovery_error:
                session.rollback()
                message += f"；登记恢复路径失败：{recovery_error}"
        result = PackResult(gid=gid, success=False, error=message)

    if tmp:
        try:
            target.unlink(tmp)
        except OSError as exc:
            note = f"临时文件清理失败：{tmp.relative_to(root)}（{exc}）"
            if result.success:
                result.skipped.append(note)
            else:
                result.error += f"；{note}"
    if not result.success:
        for directory in reversed(created_dirs):
            try:
                if directory.resolve() == directory:
                    directory.rmdir()
            except (OSError, RuntimeError):
                break
        return result

    # SQLite committed, but an external writer may have replaced or removed
    # the publication during commit. Never discard the last usable archive.
    try:
        if _file_version(dest) != published or (root / rel).resolve() != dest:
            recovery = old_rel
            if backup and (not old_version or _file_version(old) != old_version):
                recovery = str(backup.relative_to(root))
            _record_recovery(session, paths, gid, rel, recovery)
            detail = f"；保留原包供重试：{recovery}" if recovery else ""
            return PackResult(gid=gid, success=False, error=f"提交期间目标文件已变化{detail}")
    except Exception as exc:
        session.rollback()
        retained = [str(p.relative_to(root)) for p in (old, backup) if p is not None]
        detail = f"；请核对：{', '.join(retained)}" if retained else ""
        return PackResult(gid=gid, success=False, error=f"提交后复核失败：{exc}{detail}")

    if backup:
        try:
            target.unlink(backup)
        except OSError as exc:
            result.skipped.append(f"备份清理失败：{backup.relative_to(root)}（{exc}）")
    if old_version and old != dest:
        _cleanup_after_commit(old, old_version, root, result)
    paths.claim(gid, rel, old_rel)
    result.path = rel
    return result


def pack_batch(
    session: Session,
    gids: list[str],
    kavita_root: Path,
    task_manager=None,
    *, download_root: Path | None = None,
) -> BatchPackResult:
    """Pack multiple manga; packed-and-unchanged ones are skipped."""
    paths = LibraryPaths(session, kavita_root, download_root)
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

        if manga.status == "packed" and packed_problem(session, manga, paths) is None:
            skipped_unchanged += 1
            continue

        # One manga should belong to at most one series — report anomalies
        rows = session.execute(
            manga_series.select().where(manga_series.c.manga_gid == gid)
        ).fetchall()
        if len(rows) > 1:
            warnings.append(f"{gid}: 属于 {len(rows)} 个系列，打包仅采用第一个（数据模型异常）")

        result = _pack_one(session, gid, paths)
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
    # The session may have loaded 'organized' before a concurrent pack
    # committed. Check the latest status in the write itself.
    return (
        session.query(Manga)
        .filter(Manga.gid.in_(gids), Manga.status == "packed")
        .update({Manga.status: "organized"}, synchronize_session="fetch")
    )
