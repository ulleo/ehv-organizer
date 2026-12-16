# AGENTS.md

This file provides guidance for coding agents working in this repository.

## Project Overview

EHV Organizer (ehv-organizer) is a web-based manga/comic organization system. It scans a source directory (`new-download`, read-only), lets users visually edit metadata and categorize manga, provides AI-assisted classification suggestions, and packs results as CBZ files into a target directory (`kavita_library`).

The primary language is Chinese for user-facing content and documentation (see SPEC.md for the full specification).

## Tech Stack

- **Backend:** FastAPI + SQLAlchemy + SQLite
- **Frontend:** Alpine.js + Tailwind CSS + SortableJS (served as static files, no separate build step)
- **AI:** OpenAI-compatible API (configurable model)
- **Package manager / build:** uv
- **Python:** 3.11+

## Commands

```bash
# Install dependencies
uv sync

# Run the application
uv run ehv-organizer
# or
uv run python -m ehv_organizer

# Run tests
uv run pytest

# Run a single test
uv run pytest tests/path/to/test_file.py::test_function_name

# Add a dependency
uv add <package>

# Add a dev dependency
uv add --dev <package>
```

## Architecture

The application has these core modules (defined in SPEC.md):

- **Scanner** — reads `new-download` directory (read-only), extracts GID from folder names
- **Organizer** — categorization logic, tag management, series association
- **AI Service** — OpenAI-compatible chat for classification suggestions; deterministic logic runs first, AI handles uncertain cases
- **Database** — SQLAlchemy + SQLite; tables: `manga`, `tags`, `series`, `manga_series`, `organized`, `config`, `chat_history`
- **API** — FastAPI REST endpoints under `/api/`
- **Frontend** — single-page app with Alpine.js; tree view, form/YAML dual editor, AI chat panel

### Key API Endpoints

| Endpoint | Method | Purpose |
|---|---|---|
| `/api/manga` | GET | List manga |
| `/api/manga/{gid}` | GET/PUT | Get/update manga details |
| `/api/scan` | POST | Scan source directory |
| `/api/series` | GET/POST | Series CRUD |
| `/api/ai/suggest` | POST | AI classification suggestions (**deferred**, see ADR-0001) |
| `/api/ai/chat` | POST | AI chat with manga context (**deferred**, see ADR-0001) |
| `/api/tree` | GET | Directory tree view |
| `/api/manga/{gid}/pack` | POST | Pack one manga as CBZ (sync) |
| `/api/manga/batch-pack` | POST | Pack multiple manga (background task + SSE) |
| `/api/pack` | POST | Pack the whole library (background task + SSE) |

### CBZ Packing (implemented — see CONTEXT.md §四 and ADR-0002)

`packer.py` writes each manga into `kavita_library` as one CBZ +
`ComicInfo.xml`. The full spec (naming, ComicInfo mapping, rollback
rules, source-cleanup loop) lives in `CONTEXT.md` §四 — that file is
the single authority. Key invariants:

- Source directories are never modified; only top-level non-hidden
  files are copied (original names, natural order), except root `ComicInfo.xml`
  (case-insensitive), which is reserved for generated metadata
- `status='packed'`（树绿色）= CBZ fully consistent with the DB; any
  breaking edit/tag-fetch/series-op/move rolls back to `organized`
  (待重打) via `packer.mark_stale` — never auto-repacked
- Repacking with a changed path deletes the old CBZ and prunes empty
  parent directories; no-source repack rebuilds from the existing CBZ
- `_unknown` / ungrouped manga are rejected
- Prune: a record survives source deletion only while its
  `packed_path` CBZ exists in the library

### Chapter Range Support

The system supports chapter ranges (e.g., "2-3", "1-5") in addition to single chapters:

**Supported formats:**
- Single chapter: `Ch.1`, `#1`, `1`, `第1話`
- Chapter range: `Ch.2-3`, `#2-5`, `2-3`, `第2-3話`

**Database:**
- `manga_series.chapter` field is `VARCHAR(32)` to store both single and range formats
- Migration script: `src/ehv_organizer/migrate_chapter_field.py`

**ComicInfo.xml:**
- `<Number>2-3</Number>` is valid and supported by Kavita
- Kavita correctly parses and displays chapter ranges

**Series detection:**
- Automatically detects chapter ranges in manga titles
- Stores range as "start-end" format (e.g., "2-3")
- Sorting uses the start chapter number

## Configuration

Runtime config lives in `data/config.yaml` (untracked; created with defaults on first start — see `config.example.yaml` for a template):

```yaml
paths:
  ehviewer_download: "~/Downloads/ehv/new-download/download"  # EhViewer download output (read-only)
  kavita_library: "~/Downloads/ehv/kavita_library" # target (read-write)
  translations: "~/Downloads/ehv/tag_translations.json"
  database: "~/Project/ehv-organizer/data/organizer.db"
  ehviewer_database: "~/Downloads/ehv/xxx.db"  # EhViewer sqlite export (authoritative; empty = degraded scan, see ehviewer_source.py)
  cookie: "~/Downloads/ehv/cookie.txt"  # exhentai cookie

exhentai:
  proxy: "http://127.0.0.1:7890"
  delay: 1.5
```

The `kavita_library` path is user-configurable at runtime via the settings page.

## Exhentai Data Fetching

For manga without tag info, fetch from exhentai:

1. **URL**: `https://exhentai.org/g/{gid}/{token}`
2. **Auth**: Cookie from `cookie.txt`
3. **Proxy**: `http://127.0.0.1:7890`
4. **Parse**: BeautifulSoup
   - `#gd2 #gn` - English title
   - `#gd2 #gj` - Japanese title
   - `#taglist` - Tags (artist, group, language, female, male, mixed, other, parody, character)
5. **Store**: Update DOWNLOADS titles, save to Gallery_Tags table

Reference script: `~/Downloads/ehv/fetch_tags.py`

## Tree Status Model

The tree view uses three states for items in `kavita_library`:
- **Green (已入库)** — packed CBZ, already in library
- **Yellow (待入库)** — newly scanned, awaiting processing
- **Red (有错误)** — needs user attention/fix

## Agent skills

### Issue tracker

新任务和规格使用 `ulleo/ehv-organizer` 的 GitHub Issues。详见 `docs/agents/issue-tracker.md`。

### Triage labels

使用五个默认分诊标签。详见 `docs/agents/triage-labels.md`。

### Domain docs

项目采用单一领域上下文，术语表位于根目录，架构决策位于 `docs/adr/`。详见 `docs/agents/domain.md`。
