"""Tests for the exhentai service."""

from __future__ import annotations

from pathlib import Path
from unittest.mock import MagicMock, patch

import pytest

from ehv_organizer.config import Config
from ehv_organizer.exhentai import (
    ExhentaiResult,
    _parse_gallery_page,
    _read_cookie,
    _split_tags,
    fetch_gallery,
    fetch_gallery_with_retry,
)


# ── Helper functions ──────────────────────────────────────────────


def create_cookie_file(tmp_path: Path, cookie: str = "test_cookie") -> Path:
    """Create a test cookie file."""
    cookie_path = tmp_path / "cookie.txt"
    cookie_path.write_text(cookie, encoding="utf-8")
    return cookie_path


# ── Tests ─────────────────────────────────────────────────────────


class TestReadCookie:
    """Test cookie file reading."""

    def test_read_cookie(self, tmp_path: Path):
        """Test reading cookie from file."""
        cookie_path = create_cookie_file(tmp_path, "my_cookie_value")
        result = _read_cookie(cookie_path)
        assert result == "my_cookie_value"

    def test_read_cookie_with_whitespace(self, tmp_path: Path):
        """Test reading cookie with whitespace."""
        cookie_path = create_cookie_file(tmp_path, "  my_cookie_value  ")
        result = _read_cookie(cookie_path)
        assert result == "my_cookie_value"

    def test_read_cookie_file_not_found(self, tmp_path: Path):
        """Test reading cookie from non-existent file."""
        cookie_path = tmp_path / "nonexistent.txt"
        with pytest.raises(FileNotFoundError):
            _read_cookie(cookie_path)


class TestSplitTags:
    """Test tag splitting."""

    def test_split_tags_simple(self):
        """Test splitting simple tags."""
        assert _split_tags(["tag1", "tag2"]) == ["tag1", "tag2"]

    def test_split_tags_with_pipe(self):
        """Test splitting tags with pipe separator."""
        assert _split_tags(["tag1|tag2", "tag3"]) == ["tag1", "tag2", "tag3"]

    def test_split_tags_empty(self):
        """Test splitting empty tags."""
        assert _split_tags([]) == []

    def test_split_tags_with_whitespace(self):
        """Test splitting tags with whitespace."""
        assert _split_tags([" tag1 | tag2 ", " tag3 "]) == ["tag1", "tag2", "tag3"]


class TestParseGalleryPage:
    """Test gallery page parsing."""

    def test_parse_gallery_page_success(self):
        """Test parsing a valid gallery page."""
        html = """
        <html>
        <body>
            <div id="gd2">
                <h1 id="gn">English Title</h1>
                <h1 id="gj">Japanese Title</h1>
            </div>
            <div id="taglist">
                <table>
                    <tr>
                        <td class="tc">artist:</td>
                        <td>
                            <div class="gt">Artist Name</div>
                        </td>
                    </tr>
                    <tr>
                        <td class="tc">group:</td>
                        <td>
                            <div class="gt">Group Name</div>
                        </td>
                    </tr>
                    <tr>
                        <td class="tc">female:</td>
                        <td>
                            <div class="gt">tag1</div>
                            <div class="gt">tag2</div>
                        </td>
                    </tr>
                </table>
            </div>
        </body>
        </html>
        """

        result = _parse_gallery_page(html)
        assert result.title == "English Title"
        assert result.title_jpn == "Japanese Title"
        assert result.error is None
        assert "artist" in result.tags
        assert result.tags["artist"] == ["Artist Name"]
        assert "group" in result.tags
        assert result.tags["group"] == ["Group Name"]
        assert "female" in result.tags
        assert result.tags["female"] == ["tag1", "tag2"]

    def test_parse_gallery_page_no_gd2(self):
        """Test parsing page without gd2 element."""
        html = "<html><body></body></html>"
        result = _parse_gallery_page(html)
        assert result.error == "page_parse_error"

    def test_parse_gallery_page_no_titles(self):
        """Test parsing page without title elements."""
        html = """
        <html>
        <body>
            <div id="gd2"></div>
        </body>
        </html>
        """
        result = _parse_gallery_page(html)
        assert result.title is None
        assert result.title_jpn is None
        assert result.error is None

    def test_parse_gallery_page_no_tags(self):
        """Test parsing page without tag list."""
        html = """
        <html>
        <body>
            <div id="gd2">
                <h1 id="gn">Title</h1>
            </div>
        </body>
        </html>
        """
        result = _parse_gallery_page(html)
        assert result.title == "Title"
        assert result.tags == {}


class TestFetchGallery:
    """Test gallery fetching."""

    @patch("ehv_organizer.exhentai.requests.Session")
    def test_fetch_gallery_success(self, mock_session_class, tmp_path: Path):
        """Test successful gallery fetch."""
        # Setup mock
        mock_session = MagicMock()
        mock_session_class.return_value = mock_session

        mock_response = MagicMock()
        mock_response.status_code = 200
        mock_response.text = """
        <html>
        <body>
            <div id="gd2">
                <h1 id="gn">Title</h1>
            </div>
            <div id="taglist">
                <table>
                    <tr>
                        <td class="tc">artist:</td>
                        <td>
                            <div class="gt">Artist</div>
                        </td>
                    </tr>
                </table>
            </div>
        </body>
        </html>
        """
        mock_session.get.return_value = mock_response

        # Create config
        cookie_path = create_cookie_file(tmp_path)
        config = MagicMock()
        config.cookie_path = cookie_path
        config.exhentai_proxy = None

        result = fetch_gallery(123456, "token123", config, mock_session)
        assert result.title == "Title"
        assert result.error is None
        assert "artist" in result.tags

    @patch("ehv_organizer.exhentai.requests.Session")
    def test_fetch_gallery_404(self, mock_session_class, tmp_path: Path):
        """Test gallery fetch with 404 error."""
        mock_session = MagicMock()
        mock_session_class.return_value = mock_session

        mock_response = MagicMock()
        mock_response.status_code = 404
        mock_session.get.return_value = mock_response

        cookie_path = create_cookie_file(tmp_path)
        config = MagicMock()
        config.cookie_path = cookie_path
        config.exhentai_proxy = None

        result = fetch_gallery(123456, "token123", config, mock_session)
        assert result.error == "not_found_404"

    @patch("ehv_organizer.exhentai.requests.Session")
    def test_fetch_gallery_network_error(self, mock_session_class, tmp_path: Path):
        """Test gallery fetch with network error."""
        import requests as req

        mock_session = MagicMock()
        mock_session_class.return_value = mock_session
        mock_session.get.side_effect = req.RequestException("Connection error")

        cookie_path = create_cookie_file(tmp_path)
        config = MagicMock()
        config.cookie_path = cookie_path
        config.exhentai_proxy = None

        result = fetch_gallery(123456, "token123", config, mock_session)
        assert "network_error" in result.error

    def test_fetch_gallery_no_cookie(self, tmp_path: Path):
        """Test gallery fetch without cookie."""
        config = MagicMock()
        config.exhentai_cookie = ""
        config.get.return_value = None  # No cookie path fallback
        config.exhentai_proxy = None

        result = fetch_gallery(123456, "token123", config)
        assert "no_cookie_configured" in result.error


class TestFetchGalleryWithRetry:
    """Test gallery fetching with retry."""

    @patch("ehv_organizer.exhentai.fetch_gallery")
    def test_retry_on_network_error(self, mock_fetch, tmp_path: Path):
        """Test retry on network error."""
        config = MagicMock()

        # First call fails with network error, second succeeds
        mock_fetch.side_effect = [
            ExhentaiResult(error="network_error: Connection failed"),
            ExhentaiResult(title="Success", tags={}),
        ]

        result = fetch_gallery_with_retry(123456, "token123", config, max_retries=3)
        assert result.title == "Success"
        assert mock_fetch.call_count == 2

    @patch("ehv_organizer.exhentai.fetch_gallery")
    def test_no_retry_on_404(self, mock_fetch, tmp_path: Path):
        """Test no retry on 404 error."""
        config = MagicMock()
        mock_fetch.return_value = ExhentaiResult(error="not_found_404")

        result = fetch_gallery_with_retry(123456, "token123", config, max_retries=3)
        assert result.error == "not_found_404"
        assert mock_fetch.call_count == 1

    @patch("ehv_organizer.exhentai.fetch_gallery")
    def test_max_retries_exceeded(self, mock_fetch, tmp_path: Path):
        """Test max retries exceeded."""
        config = MagicMock()
        mock_fetch.return_value = ExhentaiResult(error="network_error: Connection failed")

        result = fetch_gallery_with_retry(123456, "token123", config, max_retries=3)
        assert "network_error" in result.error
        assert mock_fetch.call_count == 3


class TestExhentaiResult:
    """Test ExhentaiResult model."""

    def test_exhentai_result_model(self):
        """Test ExhentaiResult model creation."""
        result = ExhentaiResult(
            title="Test Title",
            title_jpn="テストタイトル",
            tags={"artist": ["Artist Name"]},
        )
        assert result.title == "Test Title"
        assert result.title_jpn == "テストタイトル"
        assert result.tags == {"artist": ["Artist Name"]}
        assert result.error is None

    def test_exhentai_result_defaults(self):
        """Test ExhentaiResult model with defaults."""
        result = ExhentaiResult()
        assert result.title is None
        assert result.title_jpn is None
        assert result.tags == {}
        assert result.error is None

    def test_exhentai_result_with_error(self):
        """Test ExhentaiResult model with error."""
        result = ExhentaiResult(error="not_found_404")
        assert result.error == "not_found_404"


class TestParseGalleryPageGtw:
    """Wiki-backed namespaces (artist/group/parody/character) render with
    class 'gtw' on exhentai — the parser must accept any gt-prefixed
    class (regression: group tags were silently dropped)."""

    def test_parse_gtw_group_artist(self):
        html = """
        <html><body>
            <div id="gd2"><h1 id="gn">T</h1></div>
            <div id="taglist"><table>
                <tr><td class="tc">group:</td><td>
                    <div class="gtw" id="td_group:seika_kairaku_shoten"><a>seika kairaku shoten</a></div>
                </td></tr>
                <tr><td class="tc">artist:</td><td>
                    <div class="gtw" id="td_artist:someone"><a>someone</a></div>
                    <div class="gtl" id="td_artist:other"><a>other</a></div>
                </td></tr>
            </table></div>
        </body></html>
        """
        r = _parse_gallery_page(html)
        assert r.tags.get("group") == ["seika kairaku shoten"]
        assert r.tags.get("artist") == ["someone", "other"]

    def test_parse_mixed_gt_variants(self):
        html = """
        <html><body>
            <div id="gd2"><h1 id="gn">T</h1></div>
            <div id="taglist"><table>
                <tr><td class="tc">language:</td><td>
                    <div class="gt">chinese</div>
                    <div class="gtl">translated</div>
                    <div class="gtw">whatever</div>
                </td></tr>
            </table></div>
        </body></html>
        """
        r = _parse_gallery_page(html)
        assert r.tags.get("language") == ["chinese", "translated", "whatever"]
