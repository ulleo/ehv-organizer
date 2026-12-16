"""Tests for series detection with chapter range support."""

import pytest
from ehv_organizer.series_detector import _extract_series_info, detect_series


class TestExtractSeriesInfo:
    """Test series info extraction from titles."""

    def test_single_chapter(self):
        """Test single chapter extraction."""
        series_name, part = _extract_series_info("Manga Title Ch.1")
        assert series_name == "Manga Title"
        assert part == "1"

    def test_chapter_range(self):
        """Test chapter range extraction."""
        series_name, part = _extract_series_info("Manga Title Ch.2-3")
        assert series_name == "Manga Title"
        assert part == "2-3"

    def test_chapter_range_with_space(self):
        """Test chapter range with spaces."""
        series_name, part = _extract_series_info("Manga Title Ch. 2 - 3")
        assert series_name == "Manga Title"
        assert part == "2-3"

    def test_hash_range(self):
        """Test hash range extraction."""
        series_name, part = _extract_series_info("Manga Title #2-5")
        assert series_name == "Manga Title"
        assert part == "2-5"

    def test_trailing_range(self):
        """Test trailing number range."""
        series_name, part = _extract_series_info("Manga Title 2-3")
        assert series_name == "Manga Title"
        assert part == "2-3"

    def test_dai_range(self):
        """Test Japanese chapter range."""
        series_name, part = _extract_series_info("Manga Title 第2-3話")
        assert series_name == "Manga Title"
        assert part == "2-3"

    def test_single_number(self):
        """Test single trailing number."""
        series_name, part = _extract_series_info("Manga Title 1")
        assert series_name == "Manga Title"
        assert part == "1"

    def test_no_number(self):
        """Test title without number."""
        series_name, part = _extract_series_info("Manga Title")
        assert series_name == "Manga Title"
        assert part is None


class TestDetectSeries:
    """Test series detection with chapter ranges."""

    def test_detect_series_with_ranges(self):
        """Test detecting series with chapter ranges."""
        mangas = [
            {'gid': '1', 'title': 'My Manga Ch.1'},
            {'gid': '2', 'title': 'My Manga Ch.2-3'},
            {'gid': '3', 'title': 'My Manga Ch.4'},
        ]

        result = detect_series(mangas)

        assert len(result.series_groups) == 1
        group = result.series_groups[0]
        assert group.series_name == "My Manga"
        assert len(group.mangas) == 3

        # Check parts
        parts = [m.part for m in group.mangas]
        assert '1' in parts
        assert '2-3' in parts
        assert '4' in parts

    def test_detect_series_with_mixed_formats(self):
        """Test detecting series with mixed chapter formats."""
        mangas = [
            {'gid': '1', 'title': 'Series Part 1'},
            {'gid': '2', 'title': 'Series Part 2-3'},
            {'gid': '3', 'title': 'Series Part 4'},
        ]

        result = detect_series(mangas)

        assert len(result.series_groups) == 1
        group = result.series_groups[0]
        assert len(group.mangas) == 3
