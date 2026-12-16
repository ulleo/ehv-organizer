"""Tree view API endpoint for displaying kavita_library structure."""

from __future__ import annotations

from typing import Annotated

from fastapi import APIRouter, Depends, Request
from pydantic import BaseModel
from sqlalchemy.orm import Session

from ..models import Manga, Series, manga_series, Tag, TagDefinition
from ..packer import sp_label
from .dependencies import get_db_session


# ── Pydantic models ──────────────────────────────────────────────


class TreeNode(BaseModel):
    """A node in the tree view."""

    id: str
    name: str
    type: str  # 'directory', 'cbz', 'manga'
    status: str | None = None  # 'organized', 'pending', 'packed', 'error'
    path: str | None = None
    gid: str | None = None
    children: list[TreeNode] = []
    metadata: dict | None = None


class TreeResponse(BaseModel):
    """Response for tree view API."""

    root: TreeNode
    stats: dict[str, int]


# ── Helper functions ─────────────────────────────────────────────


def _aggregate_status(children: list[TreeNode]) -> str | None:
    """Derive a directory's status from its children, worst first.

    Any member still organized（待重打）keeps the directory non-green so
    pending repacks stay visible; only fully-packed directories show
    packed.
    """
    statuses = {c.status for c in children if c.status}
    for status in ('error', 'pending', 'organized', 'packed'):
        if status in statuses:
            return status
    return None


def _get_artist_group(manga: Manga) -> str | None:
    """Get artist or group name from manga tags using classification rules.

    Classification rules:
    1. Single artist → use artist
    2. Multiple artists with group → use group
    3. Single cosplayer (no artist) → use cosplayer
    4. Multiple cosplayers with group → use group
    5. Multiple artists/cosplayers no group → '多作者'
    6. No artist/cosplayer/group → '_unknown'
    """
    artists = []
    groups = []
    cosplayers = []

    for tag in manga.tags:
        if tag.tag_definition:
            ns = tag.tag_definition.namespace
            if ns == 'artist':
                artists.append(tag.tag_definition)
            elif ns == 'group':
                groups.append(tag.tag_definition)
            elif ns == 'cosplayer':
                cosplayers.append(tag.tag_definition)

    # Apply classification rules
    if len(artists) == 1:
        return artists[0].name
    elif len(artists) > 1 and groups:
        return groups[0].name
    elif len(cosplayers) == 1 and not artists:
        return cosplayers[0].name
    elif len(cosplayers) > 1 and groups:
        return groups[0].name
    elif (len(artists) > 1 or len(cosplayers) > 1) and not groups:
        return '多作者'
    elif artists:
        return artists[0].name
    elif cosplayers:
        return cosplayers[0].name
    elif groups:
        return groups[0].name
    else:
        return '_unknown'


def _build_pending_nodes(
    manga_list: list[Manga],
) -> list[TreeNode]:
    """Build virtual nodes for pending manga.

    Parameters
    ----------
    manga_list:
        List of manga objects with pending status.

    Returns
    -------
    list[TreeNode]:
        List of virtual tree nodes for pending manga.
    """
    pending_nodes = []

    for manga in sorted(manga_list, key=lambda m: (m.final_title or m.title).lower()):
        # Extract artist/group from source path or title
        # For now, use a simple structure
        title = manga.final_title or manga.title
        # Clean up title for display
        display_name = title[:80] + '...' if len(title) > 80 else title

        node = TreeNode(
            id=f"pending:{manga.gid}",
            name=display_name,
            type='manga',
            status=manga.status,
            gid=manga.gid,
            metadata={
                'title': manga.title,
                'title_japanese': manga.title_japanese,
                'final_title': manga.final_title,
                'category': manga.category,
                'language': manga.language,
            },
        )
        pending_nodes.append(node)

    return pending_nodes


def _build_organized_nodes(
    manga_list: list[Manga],
    session: Session,
) -> tuple[list[TreeNode], TreeNode]:
    """Build virtual nodes for organized manga grouped by artist/group.

    Parameters
    ----------
    manga_list:
        List of manga objects with organized status.
    session:
        Database session for querying series.

    Returns
    -------
    tuple:
        (artist_group_nodes, unknown_node) where:
        - artist_group_nodes: list of TreeNode for each artist/group
        - unknown_node: TreeNode for manga without artist/group
    """
    # Group manga by artist/group
    groups: dict[str, list[Manga]] = {}
    unknown_manga: list[Manga] = []

    for manga in manga_list:
        # Use target_folder if available, otherwise fall back to _get_artist_group
        artist_group = manga.target_folder or _get_artist_group(manga)
        if artist_group and artist_group != '_unknown':
            if artist_group not in groups:
                groups[artist_group] = []
            groups[artist_group].append(manga)
        else:
            unknown_manga.append(manga)

    # Specials flagged per manga (one batched query for the whole tree);
    # their chapter box doubles as the SP number
    special_gids = {
        row[0] for row in session.query(Manga.gid).filter(Manga.is_special.is_(True)).all()
    }

    # Get all series with their manga (sorted by chapter; specials last,
    # ordered by their user-authored SP number)
    # Query manga_series with chapter info
    series_data: dict[int, dict] = {}  # series_id -> {name, mangas: [(gid, chapter)], target_folder}
    for series in session.query(Series).all():
        series_mangas = []
        for row in session.execute(
            manga_series.select().where(manga_series.c.series_id == series.id)
        ).fetchall():
            is_sp = row.manga_gid in special_gids
            sp = sp_label(row.chapter) if is_sp else None
            series_mangas.append({
                'gid': row.manga_gid,
                'chapter': row.chapter,
                'is_sp': is_sp,
                'sp': sp,
                'sp_num': int(sp[2:]) if sp else None,
            })
        # Sort by chapter: null first, then ascending; specials trail
        # the regulars — numbered ones in SP01.. order, unnumbered last
        series_mangas.sort(key=lambda x: (
            x['is_sp'],                   # specials after regulars
            x['sp_num'] if x['sp_num'] is not None else 10**9,
            x['sp'] is None,              # unnumbered specials at the tail
            _parse_chapter_for_sort(x['chapter']),
        ))
        series_data[series.id] = {
            'name': series.name,
            'mangas': series_mangas,
            'target_folder': series.target_folder,
        }

    # Build a mapping: manga_gid -> list of series_ids
    manga_to_series: dict[str, list[int]] = {}
    for series_id, data in series_data.items():
        for m in data['mangas']:
            if m['gid'] not in manga_to_series:
                manga_to_series[m['gid']] = []
            manga_to_series[m['gid']].append(series_id)

    def _format_chapter_display(chapter: str | float | None) -> str | None:
        """Format chapter for display.

        Converts:
        - 6.0 -> "6"
        - "6.0" -> "6"
        - "1-2" -> "1-2"
        - None -> None
        """
        if chapter is None:
            return None
        if isinstance(chapter, (int, float)):
            if isinstance(chapter, float) and chapter == int(chapter):
                return str(int(chapter))
            return str(chapter)
        # String type
        chapter_str = str(chapter)
        # Handle "6.0" -> "6"
        if '.' in chapter_str:
            try:
                num = float(chapter_str)
                if num == int(num):
                    return str(int(num))
            except ValueError:
                pass
        return chapter_str

    def _build_manga_node(
        manga: Manga,
        chapter: str | float | None = None,
        in_series: bool = False,
        sp: str | None = None,
        is_special: bool = False,
    ) -> TreeNode:
        """Build a manga tree node.

        Parameters
        ----------
        manga:
            The manga object.
        chapter:
            Chapter number/range.
        in_series:
            If True, display only chapter + sub_title (for series view).
        sp:
            SP label ('SP01'…, user-authored via the chapter box);
            None = no usable number (regular member or unnumbered SP).
        is_special:
            The member is a Kavita special (drives the tree badge).
        """
        formatted_chapter = _format_chapter_display(chapter)

        if in_series and sp is not None:
            # Special member: SP label replaces the chapter prefix,
            # named by the work itself (matches the CBZ filename stem)
            title = manga.sub_title or manga.final_title or manga.title
            display_name = f"{sp} {title}" if title else sp
        elif in_series and is_special:
            # Unnumbered special — pack names it by the work itself
            display_name = manga.sub_title or manga.final_title or manga.title
        elif in_series and formatted_chapter is not None:
            # In series view: show "Ch.X sub_title" or just "Ch.X"
            if manga.sub_title:
                display_name = f"Ch.{formatted_chapter} {manga.sub_title}"
            else:
                display_name = f"Ch.{formatted_chapter}"
        else:
            # Standalone view: show final_title with chapter prefix
            title = manga.final_title or manga.title
            if formatted_chapter is not None:
                display_name = f"Ch.{formatted_chapter} {title}"
            else:
                display_name = title

        display_name = display_name[:80] + '...' if len(display_name) > 80 else display_name

        # Ambiguous placement marker: several author-ish tags while sitting
        # in a concrete folder — auto-move is disabled for these, the user
        # resolves them via 移动到目标分组 (see CONTEXT.md §整理分组)
        author_count = sum(
            1 for tag in manga.tags
            if tag.tag_definition
            and tag.tag_definition.namespace in ('artist', 'group', 'cosplayer')
        )
        ambiguous = bool(
            author_count > 1
            and manga.target_folder
            and manga.target_folder not in ('_unknown', '多作者')
        )

        return TreeNode(
            id=f"organized:{manga.gid}",
            name=display_name,
            type='manga',
            status=manga.status or 'organized',
            gid=manga.gid,
            metadata={
                'title': manga.title,
                'title_japanese': manga.title_japanese,
                'final_title': manga.final_title,
                'sub_title': manga.sub_title,
                'category': manga.category,
                'language': manga.language,
                'chapter': formatted_chapter,
                'ambiguous': ambiguous,
                'is_special': is_special,
            },
        )

    # Build artist/group nodes (excluding _unknown, which is handled separately)
    artist_group_nodes = []
    for group_name, mangas in sorted(groups.items()):
        # Skip _unknown, it's handled separately
        if group_name == '_unknown':
            continue

        # Separate manga into: in series vs standalone
        manga_in_series: dict[int, list[Manga]] = {}  # series_id -> [Manga]
        standalone_manga: list[Manga] = []

        # Create a mapping of gid to manga for quick lookup
        manga_by_gid = {m.gid: m for m in mangas}

        for manga in mangas:
            series_ids = manga_to_series.get(manga.gid, [])
            if series_ids:
                # Manga is in a series
                for series_id in series_ids:
                    if series_id not in manga_in_series:
                        manga_in_series[series_id] = []
                    manga_in_series[series_id].append(manga)
            else:
                standalone_manga.append(manga)

        children = []

        # Add series nodes (sorted by series name)
        series_nodes = []
        for series_id, series_mangas in manga_in_series.items():
            series_info = series_data[series_id]
            series_children = []
            for m in series_info['mangas']:
                manga_obj = manga_by_gid.get(m['gid'])
                if manga_obj:
                    series_children.append(_build_manga_node(
                        manga_obj, m['chapter'], in_series=True,
                        sp=m['sp'], is_special=m['is_sp'],
                    ))

            if series_children:
                series_nodes.append(TreeNode(
                    id=f"series:{series_id}",
                    name=series_info['name'],
                    type='directory',
                    status=_aggregate_status(series_children),
                    children=series_children,
                    metadata={
                        'series_id': series_id,
                        'manga_count': len(series_children),
                    },
                ))
        series_nodes.sort(key=lambda n: n.name.lower())
        children.extend(series_nodes)

        # Add standalone manga nodes (sorted by title)
        for manga in sorted(standalone_manga, key=lambda m: (m.final_title or m.title).lower()):
            children.append(_build_manga_node(manga))

        artist_group_nodes.append(TreeNode(
            id=f"group:{group_name}",
            name=group_name,
            type='directory',
            status=_aggregate_status(children),
            children=children,
        ))

    # Add empty series that have target_folder set but no manga in the current directory
    # Find series that weren't already added (empty series or series with manga in other directories)
    added_series_ids = set()
    for node in artist_group_nodes:
        for child in node.children:
            if child.id.startswith('series:'):
                series_id = int(child.id.replace('series:', ''))
                added_series_ids.add(series_id)

    # Add remaining series that have target_folder set
    for series_id, data in series_data.items():
        if series_id in added_series_ids:
            continue
        if not data['target_folder']:
            continue

        # Find the target artist/group node
        target_group_name = data['target_folder']
        target_node = None
        for node in artist_group_nodes:
            if node.name == target_group_name:
                target_node = node
                break

        if target_node:
            # Add empty series node to the target group
            target_node.children.append(TreeNode(
                id=f"series:{series_id}",
                name=data['name'],
                type='directory',
                status=None,
                children=[],
                metadata={
                    'series_id': series_id,
                    'manga_count': 0,
                },
            ))
        else:
            # Debug: print when target node not found
            print(f"DEBUG: Target node '{target_group_name}' not found for series '{data['name']}' (id={series_id})")

    # Build unknown node (sorted by title, same rule as standalone manga)
    unknown_children = [
        _build_manga_node(manga)
        for manga in sorted(unknown_manga, key=lambda m: (m.final_title or m.title).lower())
    ]

    unknown_node = TreeNode(
        id='unknown',
        name='_unknown',
        type='directory',
        status=_aggregate_status(unknown_children),
        children=unknown_children,
    )

    return artist_group_nodes, unknown_node


def _parse_chapter_for_sort(chapter: str | float | None) -> float:
    """Parse chapter string for sorting purposes.

    Handles:
    - None -> -1 (sort first)
    - Single number "1" or 1.0 -> 1.0
    - Range "2-3" -> 2.0 (use start of range)
    - Invalid -> 0

    Parameters
    ----------
    chapter:
        Chapter string or float to parse.

    Returns
    -------
    float:
        Numeric value for sorting.
    """
    if chapter is None:
        return -1  # Sort first

    # Handle float type (old data)
    if isinstance(chapter, (int, float)):
        return float(chapter)

    try:
        # Convert to string if needed
        chapter_str = str(chapter)
        # Handle range format "2-3"
        if '-' in chapter_str:
            start = chapter_str.split('-')[0].strip()
            return float(start)
        return float(chapter_str)
    except (ValueError, AttributeError):
        return 0


def _get_stats(root: TreeNode) -> dict[str, int]:
    """Get statistics from the tree.

    Parameters
    ----------
    root:
        Root node of the tree.

    Returns
    -------
    dict[str, int]:
        Statistics with status counts.
    """
    stats = {'organized': 0, 'packed': 0, 'pending': 0, 'error': 0}

    def _count(node: TreeNode):
        # Only count leaf nodes (nodes without children)
        if not node.children and node.status:
            stats[node.status] = stats.get(node.status, 0) + 1
        for child in node.children:
            _count(child)

    _count(root)
    return stats


# ── Router factory ───────────────────────────────────────────────


def create_tree_router() -> APIRouter:
    """Create the tree router with proper dependency injection."""
    router = APIRouter(prefix="/api/tree", tags=["tree"])

    @router.get("", response_model=TreeResponse)
    async def get_tree(
        request: Request,
        session: Annotated[Session, Depends(get_db_session)],
    ):
        """Get the tree view of kavita_library.

        Returns a hierarchical structure showing:
        - 待整理: pending manga (always first)
        - unknown: organized manga without artist/group
        - artist/group directories: organized manga by artist/group
        - Status indicators (green/yellow/red)
        """
        try:
            cfg = request.app.state.config
            kavita_library = cfg.kavita_library_path

            # Get all manga from database with tags
            # Eager-load tags + definitions: every manga node inspects its
            # author tags (ambiguous marker) — lazy loading here is an
            # N+1 that costs seconds on a full library
            from sqlalchemy.orm import joinedload
            all_manga = (
                session.query(Manga)
                .options(joinedload(Manga.tags).joinedload(Tag.tag_definition))
                .all()
            )

            # Separate manga by status
            pending_manga = []
            organized_manga = []
            packed_manga = []
            for manga in all_manga:
                if manga.status == 'pending':
                    pending_manga.append(manga)
                elif manga.status in ('organized', 'error'):
                    organized_manga.append(manga)
                elif manga.status == 'packed':
                    packed_manga.append(manga)

            # Build root node
            root = TreeNode(
                id='root',
                name=kavita_library.name or 'kavita_library',
                type='directory',
                children=[],
            )

            # 1. Add "待整理" directory (always first, even if empty)
            pending_nodes = _build_pending_nodes(pending_manga)
            pending_dir = TreeNode(
                id='pending-root',
                name='待整理',
                type='directory',
                status='pending' if pending_nodes else None,
                children=pending_nodes,
            )
            root.children.append(pending_dir)

            # 2. Add "unknown" and artist/group directories for organized manga
            all_organized = organized_manga + packed_manga
            if all_organized:
                artist_group_nodes, unknown_node = _build_organized_nodes(all_organized, session)

                # Add unknown node second (after 待整理) only if it has children
                if unknown_node.children:
                    root.children.append(unknown_node)

                # 多作者 sits right after _unknown, before the alphabetical
                # artist/group folders (it's a fallback bucket, not a real
                # author folder)
                multi_node = next(
                    (n for n in artist_group_nodes if n.name == '多作者'), None
                )
                if multi_node:
                    artist_group_nodes.remove(multi_node)
                    root.children.append(multi_node)

                # Add artist/group nodes (after unknown)
                root.children.extend(artist_group_nodes)

            # Get statistics
            stats = _get_stats(root)

            return TreeResponse(root=root, stats=stats)
        finally:
            session.close()

    return router
