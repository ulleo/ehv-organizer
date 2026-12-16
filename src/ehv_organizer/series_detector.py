"""Series detection logic for manga titles.

Detects manga series by analyzing title patterns like "Part 1", "Ch01", "#1", etc.
Ported from organize_series.py with adaptations for the web app.
"""

from __future__ import annotations

import re
from dataclasses import dataclass, field
from collections import defaultdict


# ── Series detection patterns ─────────────────────────────────────

# Patterns to extract series name and part number from titles
SERIES_PATTERNS = [
    # Part 1, Part01, Part 2.5 (excluding Another/EX/After prefix)
    (r'^(.+?)\s*(?:Another|EX|After)?\s*Part\s*(\d+\.?\d*)\s*.*$', 'part'),
    # Ch01-03, Ch 01-03, Ch.1-3, Chapter 1-3 (range)
    (r'^(.+?)\s*(?:Ch\.?|Chapter)\s*(\d+\.?\d*)\s*[-~～]\s*(\d+\.?\d*)\s*.*$', 'ch_range'),
    # Ch01, Ch 01, Ch.1, Chapter 1
    (r'^(.+?)\s*(?:Ch\.?|Chapter)\s*(\d+\.?\d*)\s*.*$', 'ch'),
    # #1-3, #2-5 (range)
    (r'^(.+?)\s*#\s*(\d+\.?\d*)\s*[-~～]\s*(\d+\.?\d*)\s*$', 'hash_range'),
    # #1, #2, # 1
    (r'^(.+?)\s*#\s*(\d+\.?\d*)\s*$', 'hash'),
    # ①②③...
    (r'^(.+?)\s*([①②③④⑤⑥⑦⑧⑨⑩])\s*$', 'circled'),
    # ?2, ?6 (question mark followed by number)
    (r'^(.+?)\?\s*(\d+\.?\d*)\s*$', 'question'),
    # 第0-3話, 第1-5話 (range)
    (r'^(.+?)\s*第(\d+\.?\d*)\s*[-~～]\s*(\d+\.?\d*)話\s*.*$', 'dai_range'),
    # 第0話, 第1話
    (r'^(.+?)\s*第(\d+\.?\d*)話\s*.*$', 'dai'),
    # Roman numerals: I, II, III, IV, V, VI, VII, VIII, IX, X
    (r'^(.+?)\s+(I{1,3}|IV|V|VI{0,3}|IX|X)\s*$', 'roman'),
    # Trailing number range with optional subtitle: "Title 1-3", "Title 2-5 - subtitle"
    (r'^(.+?)[_\s]+(\d+\.?\d*)\s*[-~～]\s*(\d+\.?\d*)\s*[~～]?.*$', 'trailing_range'),
    # Trailing number with optional subtitle: "Title 1", "Title 2 - subtitle"
    (r'^(.+?)[_\s]+(\d+\.?\d*)\s*[~～]?.*$', 'trailing'),
    # 前編, 後編, 上, 下, 中, 序章, 終章
    (r'^(.+?)\s*(前編|後編|上編|下編|中編|序章|終章|前半|後半|上|下|中)\s*$', 'part_jp'),
    # 番外編, EX, After, Another (not followed by -)
    (r'^(.+?)\s*(番外編?|EX|After(?!-)|Another)\s*.*$', 'extra'),
]

# Circled number mapping
CIRCLED_NUMS = {'①': '1', '②': '2', '③': '3', '④': '4', '⑤': '5',
                '⑥': '6', '⑦': '7', '⑧': '8', '⑨': '9', '⑩': '10'}

# Roman numeral mapping
ROMAN_NUMS = {
    'I': '1', 'II': '2', 'III': '3', 'IV': '4', 'V': '5',
    'VI': '6', 'VII': '7', 'VIII': '8', 'IX': '9', 'X': '10',
}

# Suffixes to remove before series detection (not part of series name)
REMOVE_SUFFIXES = [
    r'\s*\(Pixiv Fanbox\)\s*$',
    r'\s*（Pixiv Fanbox）\s*$',
    r'\s*\(End\)\s*$',
    r'\s*（End）\s*$',
]

# Series separator keywords - titles with these are treated as different series
# e.g., "Alien Abduction" vs "Alien Abduction 重置版"
SERIES_SEPARATORS = ['重置版', '重制版', 'Remake', 'REMAKE', 'Redux']


# ── Data models ───────────────────────────────────────────────────

@dataclass
class SeriesManga:
    """A manga entry in a detected series."""
    gid: str
    title: str
    part: str | None = None  # Extracted part number


@dataclass
class SeriesGroup:
    """A detected series with its manga."""
    series_name: str
    mangas: list[SeriesManga] = field(default_factory=list)
    existing_series_id: int | None = None  # If matched to an existing series


@dataclass
class DetectionResult:
    """Result of series detection."""
    series_groups: list[SeriesGroup] = field(default_factory=list)
    single_works: list[SeriesManga] = field(default_factory=list)
    skipped_in_series: list[SeriesManga] = field(default_factory=list)  # Already in a series


# ── Helper functions ──────────────────────────────────────────────

def _normalize_title(title: str) -> str:
    """Normalize title for series matching.

    - Unify punctuation
    - Remove known suffixes
    - Normalize separators
    """
    # Unify punctuation
    title = title.replace('？', '?').replace('！', '!').replace('～', '~')
    title = title.replace('（', '(').replace('）', ')')

    # Remove known suffixes
    for pattern in REMOVE_SUFFIXES:
        title = re.sub(pattern, '', title)

    # Normalize separators: underscore and space to single space
    title = re.sub(r'[_\s]+', ' ', title)

    # Normalize spaces
    title = re.sub(r'\s+', ' ', title).strip()

    return title


def _extract_series_info(title: str) -> tuple[str, str | None]:
    """Extract series name and part number from title.

    Parameters
    ----------
    title:
        The manga title (preferably final_title).

    Returns
    -------
    tuple:
        (series_name, part_number) - part_number is None if no pattern matched.
        For ranges, part_number will be like "2-3".
    """
    normalized = _normalize_title(title)

    # Check for series separator keywords first
    # If title contains "重置版" etc., split the series
    for separator in SERIES_SEPARATORS:
        if separator in normalized:
            # Split at the separator
            parts = normalized.split(separator, 1)
            series_name = parts[0].strip()
            # Remove trailing punctuation
            series_name = re.sub(r'[,，\s]+$', '', series_name)
            # The rest might contain chapter info
            rest = parts[1].strip() if len(parts) > 1 else ''
            if rest:
                # Try to extract chapter from the rest
                for pattern, pattern_type in SERIES_PATTERNS:
                    match = re.match(pattern, rest, re.IGNORECASE)
                    if match:
                        part_raw = _extract_part_from_match(match, pattern_type)
                        if part_raw:
                            return f"{series_name} {separator}", part_raw
            return f"{series_name} {separator}", None

    for pattern, pattern_type in SERIES_PATTERNS:
        match = re.match(pattern, normalized, re.IGNORECASE)
        if match:
            series_name = match.group(1).strip()
            # Remove trailing punctuation
            series_name = re.sub(r'[,，\s]+$', '', series_name)

            part_raw = _extract_part_from_match(match, pattern_type)
            return series_name, part_raw

    return normalized, None


def _extract_part_from_match(match: re.Match, pattern_type: str) -> str | None:
    """Extract part number from a regex match.

    Parameters
    ----------
    match:
        The regex match object.
    pattern_type:
        The type of pattern matched (e.g., 'ch', 'ch_range', 'trailing').

    Returns
    -------
    str or None:
        The part number, or None if no part found.
        For ranges, returns "start-end" format.
    """
    if match.lastindex < 2:
        return None

    # Handle range patterns (3 groups: name, start, end)
    if pattern_type.endswith('_range'):
        start = match.group(2)
        end = match.group(3)
        if start and end:
            # Remove trailing .0 for integers
            start = start.rstrip('0').rstrip('.') if '.' in start else start
            end = end.rstrip('0').rstrip('.') if '.' in end else end
            return f"{start}-{end}"
        return None

    # Handle single number patterns
    part_raw = match.group(2)
    if not part_raw:
        return None

    if pattern_type == 'circled':
        part_raw = CIRCLED_NUMS.get(part_raw, part_raw)
    elif pattern_type == 'roman':
        part_raw = ROMAN_NUMS.get(part_raw, part_raw)

    return part_raw


def _names_match(name1: str, name2: str) -> bool:
    """Check if two series names match (space-insensitive).

    Parameters
    ----------
    name1:
        First series name.
    name2:
        Second series name.

    Returns
    -------
    bool:
        True if names match after removing spaces.
    """
    n1 = re.sub(r'\s+', '', name1).lower()
    n2 = re.sub(r'\s+', '', name2).lower()

    if n1 == n2:
        return True

    # Check if one is a prefix of the other
    # But NOT if the suffix contains a series separator keyword
    if n1.startswith(n2):
        suffix = n1[len(n2):]
        # Check if suffix contains any separator keyword
        for sep in SERIES_SEPARATORS:
            if re.sub(r'\s+', '', sep).lower() in suffix:
                return False
        return True

    if n2.startswith(n1):
        suffix = n2[len(n1):]
        # Check if suffix contains any separator keyword
        for sep in SERIES_SEPARATORS:
            if re.sub(r'\s+', '', sep).lower() in suffix:
                return False
        return True

    return False


def _match_existing_series(
    series_name: str,
    existing_series: list[dict],
) -> int | None:
    """Check if a detected series name matches an existing series.

    Parameters
    ----------
    series_name:
        The detected series name.
    existing_series:
        List of existing series dicts with 'id' and 'name'.

    Returns
    -------
    int or None:
        The existing series ID if matched, None otherwise.
    """
    normalized = re.sub(r'\s+', '', series_name).lower()
    for series in existing_series:
        existing_normalized = re.sub(r'\s+', '', series['name']).lower()
        if normalized == existing_normalized:
            return series['id']
        # Check if one is a prefix of the other
        if normalized.startswith(existing_normalized) or existing_normalized.startswith(normalized):
            return series['id']
    return None


# ── Main detection function ───────────────────────────────────────

def detect_series(
    mangas: list[dict],
    existing_series: list[dict] | None = None,
    manga_in_series: set[str] | None = None,
) -> DetectionResult:
    """Detect series from a list of manga.

    Parameters
    ----------
    mangas:
        List of manga dicts with 'gid' and 'title'. The caller supplies
        the preferred title (final_title if organized, else raw title).
    existing_series:
        Optional list of existing series dicts with 'id' and 'name'.
        If provided, detection will try to match to existing series.
    manga_in_series:
        Optional set of manga GIDs that are already in a series.
        These will be skipped in detection.

    Returns
    -------
    DetectionResult:
        Detected series groups and single works.
    """
    # Filter out manga already in series
    if manga_in_series:
        skipped = [m for m in mangas if m['gid'] in manga_in_series]
        mangas = [m for m in mangas if m['gid'] not in manga_in_series]
    else:
        skipped = []

    # Step 1: Extract series info for each manga
    entries: list[tuple[str, str | None, dict]] = []
    for manga in mangas:
        gid = manga['gid']
        title = manga.get('title') or manga.get('final_title') or ''
        series_name, part = _extract_series_info(title)
        entries.append((series_name, part, manga))

    # Step 2: Group by series name
    series_map: dict[str, list[tuple[str | None, dict]]] = defaultdict(list)
    for series_name, part, manga in entries:
        series_map[series_name].append((part, manga))

    # Step 3: Merge single works into series if names match
    single_works = {k: v for k, v in series_map.items() if len(v) == 1}
    multi_works = {k: v for k, v in series_map.items() if len(v) > 1}

    # Check if single works are actually part of a series
    for single_key in list(single_works.keys()):
        for multi_key in multi_works:
            if _names_match(single_key, multi_key):
                # Merge into series
                series_map[multi_key].extend(series_map[single_key])
                del series_map[single_key]
                break

    # Step 4: Build result
    result = DetectionResult()
    result.skipped_in_series = [
        SeriesManga(
            gid=m['gid'],
            title=m.get('title') or '',
        )
        for m in skipped
    ]

    for series_name, items in series_map.items():
        if len(items) == 1:
            # Single work - but check if it matches an existing series
            part, manga = items[0]
            existing_id = None
            if existing_series:
                existing_id = _match_existing_series(series_name, existing_series)

            if existing_id:
                # Single work matches an existing series - add it to that series
                result.series_groups.append(SeriesGroup(
                    series_name=series_name,
                    mangas=[SeriesManga(
                        gid=manga['gid'],
                        title=manga.get('title') or manga.get('final_title') or '',
                        part=part,
                    )],
                    existing_series_id=existing_id,
                ))
            else:
                # Truly a single work
                result.single_works.append(SeriesManga(
                    gid=manga['gid'],
                    title=manga.get('title') or manga.get('final_title') or '',
                    part=part,
                ))
        else:
            # Series
            series_mangas = []
            for part, manga in items:
                series_mangas.append(SeriesManga(
                    gid=manga['gid'],
                    title=manga.get('title') or manga.get('final_title') or '',
                    part=part,
                ))

            # Check if this matches an existing series
            existing_id = None
            if existing_series:
                existing_id = _match_existing_series(series_name, existing_series)

            result.series_groups.append(SeriesGroup(
                series_name=series_name,
                mangas=series_mangas,
                existing_series_id=existing_id,
            ))

    return result
