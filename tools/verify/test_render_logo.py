"""验证默认 assets/logo.svg 光栅化输出及节日主题合成、日期调度与冲突裁决逻辑。"""

from datetime import date, datetime
import io
import json
import re
import struct
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
import xml.etree.ElementTree as ET

from PIL import Image, ImageChops

from tools.render_logo import (
    DEFAULT_PNG_SIZE,
    DEFAULT_SCHEDULE,
    DEFAULT_SVG,
    ICO_SIZES,
    compose_logo_svg,
    render_logo_ico,
    render_logo_png,
    render_svg_to_png_bytes,
    resolve_logo_theme,
)

ROOT = Path(__file__).resolve().parents[2]
DISALLOWED_SVG_TAGS = {"script", "image", "foreignObject"}

TEST_OVERLAY_SVG = """<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512" width="512" height="512" data-base-transform="translate(26 42) scale(0.88)" data-hide="ribbon,bow" data-base-clip="test-clip" data-fill-hair="#ffb3d1">
  <defs>
    <clipPath id="test-clip">
      <rect x="0" y="0" width="420" height="512" />
    </clipPath>
    <linearGradient id="test-grad" x1="0%" y1="0%" x2="100%" y2="0%">
      <stop offset="0%" stop-color="#e63946" />
      <stop offset="100%" stop-color="#ffd147" />
    </linearGradient>
  </defs>
  <g id="theme-front">
    <circle cx="256" cy="48" r="24" fill="url(#test-grad)" stroke="#000000" stroke-width="6" />
  </g>
</svg>
"""


class RenderLogoTest(unittest.TestCase):
    def test_default_logo_renders_safe_svg_png_and_ico(self) -> None:
        resolved, svg_text = compose_logo_svg(theme="default")
        self.assertEqual(resolved, "default")
        root = ET.fromstring(svg_text)
        tags = {
            el.tag.split("}", 1)[1] if "}" in el.tag else el.tag
            for el in root.iter()
        }
        self.assertTrue(tags.isdisjoint(DISALLOWED_SVG_TAGS), tags)

        with tempfile.TemporaryDirectory() as tmp:
            out_png = Path(tmp) / "locales" / "MDA-Tiny.png"
            out_ico = Path(tmp) / "MDA.ico"
            render_logo_png(out_png, theme="default")
            render_logo_ico(out_ico, theme="default")

            with Image.open(out_png) as im:
                rgba = im.convert("RGBA")
                self.assertEqual(rgba.size, (DEFAULT_PNG_SIZE, DEFAULT_PNG_SIZE))
                self.assertEqual(rgba.getpixel((0, 0))[3], 0)
                self.assertEqual(rgba.getpixel((DEFAULT_PNG_SIZE - 1, 0))[3], 0)
                self.assertEqual(rgba.getpixel((0, DEFAULT_PNG_SIZE - 1))[3], 0)
                self.assertEqual(
                    rgba.getpixel((DEFAULT_PNG_SIZE - 1, DEFAULT_PNG_SIZE - 1))[3],
                    0,
                )
                self.assertGreater(rgba.getpixel((256, 256))[3], 0)

            data = out_ico.read_bytes()
            reserved, ico_type, count = struct.unpack("<HHH", data[:6])
            self.assertEqual((reserved, ico_type, count), (0, 1, len(ICO_SIZES)))
            actual_sizes = set()
            for idx in range(count):
                off = 6 + idx * 16
                w, h, *_ = struct.unpack("<BBBBHHII", data[off : off + 16])
                actual_sizes.add((256 if w == 0 else w, 256 if h == 0 else h))
            self.assertEqual(actual_sizes, {(s, s) for s in ICO_SIZES})

    def test_repo_schedule_activates_holidays_and_respects_blackout(self) -> None:
        schedule = json.loads(DEFAULT_SCHEDULE.read_text(encoding="utf-8"))
        themes = {entry["name"]: entry for entry in schedule.get("themes", [])}
        self.assertIn("christmas", themes)
        self.assertIn("new-year", themes)
        self.assertEqual(themes["christmas"]["tier"], "minor")
        self.assertEqual(themes["new-year"]["tier"], "major")

        expected_cases = [
            (date(2026, 12, 2), "default"),
            (date(2026, 12, 3), "christmas"),
            (date(2026, 12, 10), "christmas"),
            (date(2026, 12, 13), "default"),
            (date(2026, 12, 24), "christmas"),
            (date(2026, 12, 25), "christmas"),
            (date(2026, 12, 30), "christmas"),
            (date(2026, 12, 31), "new-year"),
            (date(2027, 1, 1), "new-year"),
            (date(2027, 1, 7), "new-year"),
            (date(2027, 1, 20), "new-year"),
            (date(2027, 1, 21), "new-year"),
            (datetime.fromisoformat("2027-01-21T04:59:59+09:00"), "new-year"),
            (datetime.fromisoformat("2027-01-21T05:00:00+09:00"), "default"),
            (date(2027, 1, 22), "default"),
            (date(2027, 12, 31), "default"),
            (date(2028, 1, 1), "default"),
        ]
        for mode in ("readme", "release"):
            for d, expected in expected_cases:
                with self.subTest(mode=mode, date=d.isoformat()):
                    self.assertEqual(
                        resolve_logo_theme("auto", mode=mode, on_date=d),
                        expected,
                    )

    def test_repo_holiday_logos_render_safe_svg_png_and_ico(self) -> None:
        for theme in ("christmas", "new-year"):
            with self.subTest(theme=theme):
                self._assert_holiday_logo(theme)

    def _assert_holiday_logo(self, theme: str) -> None:
        resolved, svg_text = compose_logo_svg(theme=theme)
        self.assertEqual(resolved, theme)
        self.assertEqual(svg_text, (DEFAULT_SCHEDULE.parent / f"{theme}.svg").read_text(encoding="utf-8"))
        root = ET.fromstring(svg_text)
        tags = {
            el.tag.split("}", 1)[1] if "}" in el.tag else el.tag
            for el in root.iter()
        }
        self.assertTrue(tags.isdisjoint(DISALLOWED_SVG_TAGS), tags)

        with tempfile.TemporaryDirectory() as tmp:
            tmp_dir = Path(tmp)
            default_png = tmp_dir / "default.png"
            theme_png = tmp_dir / f"{theme}.png"
            theme_ico = tmp_dir / f"{theme}.ico"
            render_logo_png(default_png, theme="default")
            render_logo_png(theme_png, theme=theme)
            render_logo_ico(theme_ico, theme=theme)

            with Image.open(default_png) as im_def, Image.open(theme_png) as im_theme:
                rgba = im_theme.convert("RGBA")
                self.assertEqual(rgba.size, (DEFAULT_PNG_SIZE, DEFAULT_PNG_SIZE))
                for corner in (
                    (0, 0),
                    (DEFAULT_PNG_SIZE - 1, 0),
                    (0, DEFAULT_PNG_SIZE - 1),
                    (DEFAULT_PNG_SIZE - 1, DEFAULT_PNG_SIZE - 1),
                ):
                    self.assertEqual(rgba.getpixel(corner)[3], 0)
                diff = ImageChops.difference(im_def.convert("RGBA"), rgba)
                self.assertIsNotNone(diff.getbbox())

            data = theme_ico.read_bytes()
            reserved, ico_type, count = struct.unpack("<HHH", data[:6])
            self.assertEqual((reserved, ico_type, count), (0, 1, len(ICO_SIZES)))
            actual_sizes = set()
            for idx in range(count):
                off = 6 + idx * 16
                w, h, *_ = struct.unpack("<BBBBHHII", data[off : off + 16])
                actual_sizes.add((256 if w == 0 else w, 256 if h == 0 else h))
            self.assertEqual(actual_sizes, {(s, s) for s in ICO_SIZES})

    def test_standalone_svg_theme_validation(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tmp_dir = Path(tmp)
            (tmp_dir / "overlay.svg").write_text(TEST_OVERLAY_SVG, encoding="utf-8")
            (tmp_dir / "standalone.svg").write_text(
                DEFAULT_SVG.read_text(encoding="utf-8"),
                encoding="utf-8",
            )
            sched_path = tmp_dir / "schedule.json"
            sched_path.write_text(
                json.dumps(
                    {
                        "timezone_offset_hours": 8,
                        "default_theme": "default",
                        "blackout": [],
                        "themes": [
                            {
                                "name": "both-fields",
                                "tier": "minor",
                                "svg": "standalone.svg",
                                "overlay": "overlay.svg",
                                "readme": [{"start": "01-01", "end": "12-31"}],
                            },
                            {
                                "name": "missing-fields",
                                "tier": "minor",
                                "readme": [{"start": "01-01", "end": "12-31"}],
                            },
                            {
                                "name": "missing-file",
                                "tier": "minor",
                                "svg": "not-exists.svg",
                                "readme": [{"start": "01-01", "end": "12-31"}],
                            },
                        ],
                    }
                ),
                encoding="utf-8",
            )
            with self.assertRaises(ValueError):
                compose_logo_svg(theme="both-fields", schedule_path=sched_path)
            with self.assertRaises(ValueError):
                compose_logo_svg(theme="missing-fields", schedule_path=sched_path)
            with self.assertRaises(FileNotFoundError):
                compose_logo_svg(theme="missing-file", schedule_path=sched_path)

    def test_synthetic_overlay_composition_supports_hide_clip_fill_and_transform(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            tmp_dir = Path(tmp)
            overlay_path = tmp_dir / "test-overlay.svg"
            overlay_path.write_text(TEST_OVERLAY_SVG, encoding="utf-8")
            sched_path = tmp_dir / "schedule.json"
            sched_path.write_text(
                json.dumps(
                    {
                        "timezone_offset_hours": 8,
                        "default_theme": "default",
                        "blackout": ["12-13"],
                        "themes": [
                            {
                                "name": "test-holiday",
                                "tier": "major",
                                "overlay": "test-overlay.svg",
                                "core": ["12-25"],
                                "readme": [{"start": "12-24", "end": "12-26"}],
                                "release": [{"start": "12-23", "end": "12-27"}],
                            }
                        ],
                    }
                ),
                encoding="utf-8",
            )

            resolved, svg_text = compose_logo_svg(
                theme="auto",
                mode="readme",
                on_date=date(2026, 12, 25),
                schedule_path=sched_path,
            )
            self.assertEqual(resolved, "test-holiday")
            root = ET.fromstring(svg_text)
            group_ids = {
                el.attrib.get("id")
                for el in root.iter()
                if el.attrib.get("id")
            }
            self.assertIn("doro-base", group_ids)
            self.assertIn("theme-front", group_ids)
            self.assertNotIn("ribbon", group_ids)
            self.assertNotIn("bow", group_ids)
            self.assertIn("test-clip", group_ids)
            self.assertIn("test-grad", group_ids)

            default_png = tmp_dir / "default.png"
            holiday_png = tmp_dir / "holiday.png"
            render_logo_png(default_png, theme="default", schedule_path=sched_path)
            render_logo_png(
                holiday_png,
                theme="auto",
                mode="readme",
                on_date=date(2026, 12, 25),
                schedule_path=sched_path,
            )
            with Image.open(default_png) as im1, Image.open(holiday_png) as im2:
                diff = ImageChops.difference(im1.convert("RGBA"), im2.convert("RGBA"))
                self.assertIsNotNone(diff.getbbox())

    def test_five_tier_conflict_priority_cross_year_windows_and_blackout(self) -> None:
        schedule = {
            "timezone_offset_hours": 8,
            "default_theme": "default",
            "blackout": ["12-13"],
            "themes": [
                {
                    "name": "major-a",
                    "tier": "major",
                    "overlay": "overlay.svg",
                    "core": ["10-01"],
                    "readme": [{"start": "10-01", "end": "10-07"}],
                },
                {
                    "name": "minor-b",
                    "tier": "minor",
                    "overlay": "overlay.svg",
                    "core": ["10-02", "12-13"],
                    "readme": [{"start": "10-02", "end": "10-02"}, {"start": "12-13", "end": "12-13"}],
                },
                {
                    "name": "medium-c",
                    "tier": "medium",
                    "overlay": "overlay.svg",
                    "core": ["10-01", "10-03"],
                    "readme": [{"start": "10-01", "end": "10-04"}],
                },
                {
                    "name": "major-d",
                    "tier": "major",
                    "overlay": "overlay.svg",
                    "core": ["10-05", "12-31", "01-01"],
                    "readme": [
                        {"start": "10-05", "end": "10-06"},
                        {"start": "12-31", "end": "01-03"},
                    ],
                    "release": [{"start": "12-29", "end": "01-04"}],
                },
            ],
        }
        with tempfile.TemporaryDirectory() as tmp:
            sched_path = Path(tmp) / "schedule.json"
            sched_path.write_text(json.dumps(schedule), encoding="utf-8")

            # blackout 强制压制
            self.assertEqual(
                resolve_logo_theme("auto", on_date=date(2026, 12, 13), schedule_path=sched_path),
                "default",
            )
            # 大节正日 (50) > 中节正日 (40)
            self.assertEqual(
                resolve_logo_theme("auto", on_date=date(2026, 10, 1), schedule_path=sched_path),
                "major-a",
            )
            # 大节延展期 (30) > 小节正日 (20)
            self.assertEqual(
                resolve_logo_theme("auto", on_date=date(2026, 10, 2), schedule_path=sched_path),
                "major-a",
            )
            # 中节正日 (40) > 大节延展期 (30)
            self.assertEqual(
                resolve_logo_theme("auto", on_date=date(2026, 10, 3), schedule_path=sched_path),
                "medium-c",
            )
            # 大节延展期 (30) > 中节延展期 (10)
            self.assertEqual(
                resolve_logo_theme("auto", on_date=date(2026, 10, 4), schedule_path=sched_path),
                "major-a",
            )
            # major-d 正日 (50) > major-a 延展期 (30)
            self.assertEqual(
                resolve_logo_theme("auto", on_date=date(2026, 10, 5), schedule_path=sched_path),
                "major-d",
            )
            # 跨年 MM-DD 区间 & readme/release 双窗口
            self.assertEqual(
                resolve_logo_theme("auto", mode="readme", on_date=date(2026, 12, 29), schedule_path=sched_path),
                "default",
            )
            self.assertEqual(
                resolve_logo_theme("auto", mode="release", on_date=date(2026, 12, 29), schedule_path=sched_path),
                "major-d",
            )
            self.assertEqual(
                resolve_logo_theme("auto", mode="readme", on_date=date(2027, 1, 2), schedule_path=sched_path),
                "major-d",
            )
            self.assertEqual(
                resolve_logo_theme("auto", mode="readme", on_date=date(2027, 1, 4), schedule_path=sched_path),
                "default",
            )

    def test_default_theme_is_stable_when_theme_not_auto(self) -> None:
        png_bytes = render_svg_to_png_bytes(DEFAULT_SVG, size=128)
        with Image.open(io.BytesIO(png_bytes)) as im:
            self.assertEqual(im.size, (128, 128))
        self.assertEqual(resolve_logo_theme(None, on_date=date(2026, 12, 25)), "default")

    def test_cli_outputs_svg_png_ico_and_theme_json(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            out_svg = Path(tmp) / "logo.svg"
            out_png = Path(tmp) / "logo.png"
            out_ico = Path(tmp) / "logo.ico"
            out_meta = Path(tmp) / "theme.json"
            proc = subprocess.run(
                [
                    sys.executable,
                    str(ROOT / "tools" / "render_logo.py"),
                    "--theme",
                    "auto",
                    "--mode",
                    "readme",
                    "--date",
                    "2026-12-25",
                    "--svg-out",
                    str(out_svg),
                    "--png",
                    str(out_png),
                    "--ico",
                    str(out_ico),
                    "--theme-json",
                    str(out_meta),
                    "--print-theme",
                ],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(proc.returncode, 0, proc.stderr)
            self.assertEqual(proc.stdout.splitlines()[0].strip(), "christmas")
            self.assertTrue(out_svg.is_file())
            self.assertTrue(out_png.is_file())
            self.assertTrue(out_ico.is_file())
            meta = json.loads(out_meta.read_text(encoding="utf-8"))
            self.assertEqual(meta["theme"], "christmas")
            self.assertEqual(meta["mode"], "readme")
            self.assertEqual(meta["date"], "2026-12-25")
            self.assertEqual(len(meta["sha256"]), 64)

            proc_blackout = subprocess.run(
                [
                    sys.executable,
                    str(ROOT / "tools" / "render_logo.py"),
                    "--theme",
                    "auto",
                    "--mode",
                    "readme",
                    "--date",
                    "2026-12-13",
                    "--print-theme",
                ],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(proc_blackout.returncode, 0, proc_blackout.stderr)
            self.assertEqual(proc_blackout.stdout.splitlines()[0].strip(), "default")

    def test_android_profiles_point_icon_into_staged_assets(self) -> None:
        profiles = sorted((ROOT / "Android").glob("*profile.yaml"))
        self.assertEqual(len(profiles), 4)
        for profile in profiles:
            text = profile.read_text(encoding="utf-8")
            assets_match = re.search(r"^assets:\s*(\S+)", text, re.MULTILINE)
            icon_match = re.search(r"^\s*icon:\s*(\S+)", text, re.MULTILINE)
            self.assertIsNotNone(assets_match, profile.name)
            self.assertIsNotNone(icon_match, profile.name)
            expected = f"{assets_match.group(1)}/locales/MDA-Tiny.png"
            self.assertEqual(icon_match.group(1), expected, profile.name)


if __name__ == "__main__":
    unittest.main()
