"""Exhentai service for fetching manga tags and titles."""

from __future__ import annotations

import json
import time
from pathlib import Path
from typing import Any

import requests
from bs4 import BeautifulSoup
from pydantic import BaseModel

from .config import Config, _resolve


# ── Pydantic models ──────────────────────────────────────────────


class ExhentaiResult(BaseModel):
    """Result of fetching a gallery from exhentai."""

    title: str | None = None
    title_jpn: str | None = None
    tags: dict[str, list[str]] = {}
    error: str | None = None


# ── Helper functions ─────────────────────────────────────────────


def _read_cookie(cookie_path: Path) -> str:
    """Read cookie from file.

    Parameters
    ----------
    cookie_path:
        Path to the cookie file.

    Returns
    -------
    str:
        Cookie string.

    Raises
    ------
    FileNotFoundError:
        If cookie file not found.
    """
    if not cookie_path.exists():
        raise FileNotFoundError(f"Cookie file not found: {cookie_path}")
    return cookie_path.read_text(encoding="utf-8").strip()


def _create_session(proxy: str | None = None) -> requests.Session:
    """Create a requests session with proxy and retry support.

    Parameters
    ----------
    proxy:
        Proxy URL (e.g., "http://127.0.0.1:7890").

    Returns
    -------
    requests.Session:
        Configured session.
    """
    import urllib3
    from requests.adapters import HTTPAdapter
    from urllib3.util.retry import Retry

    # Disable SSL warnings
    urllib3.disable_warnings(urllib3.exceptions.InsecureRequestWarning)

    session = requests.Session()
    session.verify = False

    # Configure retry
    retry = Retry(total=3, backoff_factor=1, status_forcelist=[500, 502, 503, 504])
    adapter = HTTPAdapter(max_retries=retry)
    session.mount("https://", adapter)
    session.mount("http://", adapter)

    # Set proxy
    if proxy:
        session.proxies = {
            "http": proxy,
            "https": proxy,
        }

    return session


def _parse_gallery_page(html: str) -> ExhentaiResult:
    """Parse exhentai gallery page.

    Parameters
    ----------
    html:
        HTML content of the gallery page.

    Returns
    -------
    ExhentaiResult:
        Parsed result with title and tags.
    """
    soup = BeautifulSoup(html, "html.parser")

    # Extract titles
    gd2 = soup.find(id="gd2")
    if not gd2:
        return ExhentaiResult(error="page_parse_error")

    gn = gd2.find(id="gn")
    gj = gd2.find(id="gj")
    title = gn.get_text(strip=True) if gn else None
    title_jpn = gj.get_text(strip=True) if gj else None

    # Extract tags
    tags: dict[str, list[str]] = {}
    taglist = soup.find(id="taglist")
    if taglist:
        current_cat = None
        for tr in taglist.find_all("tr"):
            cat_td = tr.find("td", class_="tc")
            if cat_td:
                current_cat = cat_td.get_text(strip=True).rstrip(":")
                tags[current_cat] = []
            if current_cat:
                # Tag elements carry gt-prefixed classes: gt / gtl for plain
                # tags, gtw for wiki-backed namespaces (artist/group/parody/
                # character) — match any of them
                for div in tr.find_all(
                    "div",
                    class_=lambda c: c and any(x.startswith("gt") for x in c.split()),
                ):
                    tag_text = div.get_text(strip=True)
                    if tag_text:
                        tags[current_cat].append(tag_text)

    return ExhentaiResult(
        title=title,
        title_jpn=title_jpn,
        tags=tags,
    )


def _split_tags(tag_list: list[str]) -> list[str]:
    """Split tags separated by '|'.

    Parameters
    ----------
    tag_list:
        List of tags (may contain '|' separator).

    Returns
    -------
    list[str]:
        Split tags.
    """
    result = []
    for tag in tag_list:
        result.extend([t.strip() for t in tag.split("|") if t.strip()])
    return result


# ── Main fetch function ──────────────────────────────────────────


def fetch_gallery(
    gid: int,
    token: str,
    config: Config,
    session: requests.Session | None = None,
) -> ExhentaiResult:
    """Fetch gallery information from exhentai.

    Parameters
    ----------
    gid:
        Gallery ID.
    token:
        Gallery token.
    config:
        Application configuration.
    session:
        Optional requests session (will create new one if not provided).

    Returns
    -------
    ExhentaiResult:
        Fetched result with title and tags.
    """
    url = f"https://exhentai.org/g/{gid}/{token}"

    # Read cookie from config (supports both file path and direct string)
    cookie = config.exhentai_cookie
    if not cookie:
        # Fallback to file path for backward compatibility
        cookie_path = config.get("paths.cookie")
        if cookie_path:
            try:
                cookie = _read_cookie(_resolve(Path(cookie_path)))
            except FileNotFoundError as e:
                return ExhentaiResult(error=str(e))
        else:
            return ExhentaiResult(error="no_cookie_configured")

    # Create session if not provided
    if session is None:
        session = _create_session(config.exhentai_proxy)

    headers = {
        "Cookie": cookie,
        "User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36",
    }

    # Make request
    try:
        resp = session.get(url, headers=headers, timeout=30)
    except requests.RequestException as e:
        return ExhentaiResult(error=f"network_error: {e}")

    # Handle HTTP errors
    if resp.status_code == 404:
        return ExhentaiResult(error="not_found_404")
    if resp.status_code == 410:
        return ExhentaiResult(error="gone_410")
    if resp.status_code != 200:
        return ExhentaiResult(error=f"http_{resp.status_code}")

    # Parse response
    return _parse_gallery_page(resp.text)


def fetch_gallery_with_retry(
    gid: int,
    token: str,
    config: Config,
    session: requests.Session | None = None,
    max_retries: int = 3,
) -> ExhentaiResult:
    """Fetch gallery with retry on network errors.

    Parameters
    ----------
    gid:
        Gallery ID.
    token:
        Gallery token.
    config:
        Application configuration.
    session:
        Optional requests session.
    max_retries:
        Maximum number of retries for network errors.

    Returns
    -------
    ExhentaiResult:
        Fetched result with title and tags.
    """
    for attempt in range(max_retries):
        result = fetch_gallery(gid, token, config, session)

        if not result.error:
            return result

        # Only retry on network errors
        if "network" not in result.error:
            return result

        # Wait before retry
        if attempt < max_retries - 1:
            wait = 5 * (attempt + 1)
            time.sleep(wait)

    return result
