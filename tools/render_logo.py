"""将 assets/logo.svg 统一合成为节日变体并光栅化为运行时 PNG 与多尺寸 Windows ICO 图标。"""

from __future__ import annotations

import argparse
from datetime import date, datetime, time, timedelta, timezone
import hashlib
import io
import json
import os
from pathlib import Path
from typing import Sequence
import xml.etree.ElementTree as ET

try:
    from cli_support import configure_utf8_stdio
except ImportError:
    configure_utf8_stdio = None

if configure_utf8_stdio:
    configure_utf8_stdio()

ROOT = Path(__file__).resolve().parent.parent
DEFAULT_SVG = ROOT / "assets" / "logo.svg"
THEMES_DIR = ROOT / "assets" / "logo-themes"
DEFAULT_SCHEDULE = THEMES_DIR / "schedule.json"
DEFAULT_THEME = "default"
DEFAULT_PNG_SIZE = 512
ICO_SIZES: tuple[int, ...] = (256, 128, 64, 48, 32, 24, 16)
SVG_NS = "http://www.w3.org/2000/svg"
ET.register_namespace("", SVG_NS)


def _require_render_deps():
    try:
        import resvg_py
        from PIL import Image
    except ModuleNotFoundError as exc:
        raise ImportError(
            "缺少图标渲染依赖（resvg-py / pillow）。\n"
            "请使用 uv 运行：uv run --frozen --only-group install python tools/render_logo.py ...\n"
            "或先同步依赖：uv sync --frozen --only-group install"
        ) from exc
    return resvg_py, Image


def _local_tag(tag: str) -> str:
    return tag.split("}", 1)[1] if "}" in tag else tag


def _load_schedule(schedule_path: Path = DEFAULT_SCHEDULE) -> dict:
    if not schedule_path.is_file():
        return {
            "timezone_offset_hours": 8,
            "default_theme": DEFAULT_THEME,
            "blackout": [],
            "themes": [],
        }
    return json.loads(schedule_path.read_text(encoding="utf-8"))


def parse_iso_date(value: str) -> date:
    """解析 YYYY-MM-DD 格式日期。"""
    return date.fromisoformat(value.strip())


def _schedule_time(on_date: date | None, offset_hours: int) -> datetime:
    """按排期时区判定，单独指定日期时取当天零点。"""
    tz = timezone(timedelta(hours=offset_hours))
    if on_date is None:
        return datetime.now(tz)
    if isinstance(on_date, datetime):
        return on_date.astimezone(tz) if on_date.tzinfo else on_date.replace(tzinfo=tz)
    return datetime.combine(on_date, time.min, tz)


def matches_date_spec(target: date, spec: str) -> bool:
    """判断 target 是否匹配 YYYY-MM-DD 或 MM-DD。"""
    s = spec.strip()
    if len(s) == 5 and s[2] == "-":
        mm, dd = map(int, s.split("-"))
        return target.month == mm and target.day == dd
    return target == date.fromisoformat(s)


def matches_range(target: date, start: str, end: str) -> bool:
    """判断 target 是否落在 [start, end] 区间内，支持 YYYY-MM-DD 与可跨年的 MM-DD。"""
    s = start.strip()
    e = end.strip()
    if len(s) == 5 and len(e) == 5 and s[2] == "-" and e[2] == "-":
        sm, sd = map(int, s.split("-"))
        em, ed = map(int, e.split("-"))
        cur = (target.month, target.day)
        start_md = (sm, sd)
        end_md = (em, ed)
        if start_md <= end_md:
            return start_md <= cur <= end_md
        return cur >= start_md or cur <= end_md
    return date.fromisoformat(s) <= target <= date.fromisoformat(e)


def _in_window(moment: datetime, window: dict[str, str]) -> bool:
    """end_before 只限制结束日，未设置时包含整个结束日。"""
    day = moment.date()
    if not matches_range(day, window["start"], window["end"]):
        return False
    if "end_before" in window and matches_date_spec(day, window["end"]):
        return moment.time() < time.fromisoformat(window["end_before"])
    return True


def _priority_for_hit(tier: str, is_core: bool) -> int:
    tier_norm = tier.strip().lower()
    if tier_norm == "major":
        return 50 if is_core else 30
    if tier_norm == "medium":
        return 40 if is_core else 10
    if tier_norm == "minor":
        return 20 if is_core else 10
    raise ValueError(f"未知节日级别：{tier!r}")


def resolve_env_theme(default: str = DEFAULT_THEME) -> str:
    val = os.environ.get("MDA_LOGO_THEME", "").strip()
    return val or default


def resolve_env_mode(default: str = "release") -> str:
    val = os.environ.get("MDA_LOGO_MODE", "").strip().lower()
    return val or default


def resolve_logo_theme(
    theme: str | None = None,
    mode: str = "readme",
    on_date: date | None = None,
    schedule_path: Path = DEFAULT_SCHEDULE,
) -> str:
    """解析最终生效的 logo 主题名。

    - theme 为 None 或空串时默认返回 default（保证本地与未开启轮换时稳定）；
    - theme == "auto" 时读取 schedule_path 按五档优先级与 blackout 规则裁决；
    - theme 为具体主题名时校验其存在后返回。
    """
    if mode not in ("readme", "release"):
        raise ValueError(f"mode 必须为 'readme' 或 'release'，实际为 {mode!r}")

    schedule = _load_schedule(schedule_path)
    default_name = str(schedule.get("default_theme", DEFAULT_THEME))
    themes = schedule.get("themes", [])
    known_names = {default_name, *(entry["name"] for entry in themes)}

    requested = (theme or default_name).strip()
    if requested != "auto":
        if requested not in known_names:
            raise ValueError(
                f"未知 logo 主题：{requested!r}（可选：{', '.join(sorted(known_names))} 或 auto）"
            )
        return requested

    offset_hours = int(schedule.get("timezone_offset_hours", 8))
    moment = _schedule_time(on_date, offset_hours)
    target = moment.date()

    for blackout_spec in schedule.get("blackout", []):
        if matches_date_spec(target, str(blackout_spec)):
            return default_name

    best_theme = default_name
    best_priority = -1
    for entry in themes:
        window_key = mode if entry.get(mode) else "readme"
        ranges = entry.get(window_key, [])
        if not any(_in_window(moment, item) for item in ranges):
            continue
        is_core = any(matches_date_spec(target, str(spec)) for spec in entry.get("core", []))
        prio = _priority_for_hit(str(entry.get("tier", "minor")), is_core)
        if prio > best_priority:
            best_priority = prio
            best_theme = str(entry["name"])

    return best_theme


def _find_theme_entry(theme_name: str, schedule_path: Path) -> dict:
    schedule = _load_schedule(schedule_path)
    for entry in schedule.get("themes", []):
        if entry.get("name") == theme_name:
            return entry
    raise ValueError(f"在 {schedule_path} 中找不到主题：{theme_name!r}")


def _apply_fill_overrides(elem: ET.Element, fill_overrides: dict[str, str]) -> None:
    gid = elem.attrib.get("id", "")
    if gid in fill_overrides:
        new_fill = fill_overrides[gid]
        if "fill" in elem.attrib:
            elem.set("fill", new_fill)
        for child in elem:
            if "fill" in child.attrib:
                child.set("fill", new_fill)


def compose_logo_svg(
    theme: str | None = None,
    svg_path: Path = DEFAULT_SVG,
    schedule_path: Path = DEFAULT_SCHEDULE,
    mode: str = "readme",
    on_date: date | None = None,
) -> tuple[str, str]:
    """根据主题合成最终纯矢量 SVG（支持独立 svg 与叠加层 overlay），返回 (resolved_theme, svg_text)。"""
    if not svg_path.is_file():
        raise FileNotFoundError(f"找不到 SVG 源文件：{svg_path}")

    resolved = resolve_logo_theme(
        theme=theme,
        mode=mode,
        on_date=on_date,
        schedule_path=schedule_path,
    )
    base_text = svg_path.read_text(encoding="utf-8")
    if resolved == DEFAULT_THEME:
        return resolved, base_text

    entry = _find_theme_entry(resolved, schedule_path)
    svg_rel = entry.get("svg")
    overlay_rel = entry.get("overlay")
    if svg_rel and overlay_rel:
        raise ValueError(f"主题 {resolved!r} 不能同时指定 svg 与 overlay")
    if svg_rel:
        theme_svg_path = schedule_path.parent / str(svg_rel)
        if not theme_svg_path.is_file():
            raise FileNotFoundError(f"找不到主题独立 SVG 文件：{theme_svg_path}")
        return resolved, theme_svg_path.read_text(encoding="utf-8")
    if not overlay_rel:
        raise ValueError(f"主题 {resolved!r} 缺少 svg 或 overlay 字段")
    overlay_path = schedule_path.parent / str(overlay_rel)
    if not overlay_path.is_file():
        raise FileNotFoundError(f"找不到主题叠加层文件：{overlay_path}")

    base_root = ET.fromstring(base_text)
    overlay_root = ET.fromstring(overlay_path.read_text(encoding="utf-8"))

    fill_overrides: dict[str, str] = {}
    for attr_name, attr_val in overlay_root.attrib.items():
        if attr_name.startswith("data-fill-"):
            target_id = attr_name[len("data-fill-") :]
            fill_overrides[target_id] = attr_val

    base_transform = overlay_root.attrib.get("data-base-transform", "").strip()
    base_clip_id = overlay_root.attrib.get("data-base-clip", "").strip()
    hidden_groups = {
        gid.strip()
        for gid in overlay_root.attrib.get("data-hide", "").split(",")
        if gid.strip()
    }

    out_root = ET.Element(
        f"{{{SVG_NS}}}svg",
        {
            "viewBox": base_root.attrib.get("viewBox", "0 0 512 512"),
            "width": base_root.attrib.get("width", "512"),
            "height": base_root.attrib.get("height", "512"),
        },
    )

    merged_defs = ET.Element(f"{{{SVG_NS}}}defs")
    for src_root in (base_root, overlay_root):
        for child in src_root:
            if _local_tag(child.tag) == "defs":
                for def_item in child:
                    merged_defs.append(def_item)
    if len(merged_defs) > 0:
        out_root.append(merged_defs)

    for child in overlay_root:
        if _local_tag(child.tag) == "g" and child.attrib.get("id") == "theme-back":
            out_root.append(child)

    base_wrapper_attrs = {"id": "doro-base"}
    if base_transform:
        base_wrapper_attrs["transform"] = base_transform
    doro_base = ET.SubElement(out_root, f"{{{SVG_NS}}}g", base_wrapper_attrs)
    base_target = (
        ET.SubElement(doro_base, f"{{{SVG_NS}}}g", {"clip-path": f"url(#{base_clip_id})"})
        if base_clip_id
        else doro_base
    )

    for child in base_root:
        if _local_tag(child.tag) == "defs":
            continue
        if child.attrib.get("id", "") in hidden_groups:
            continue
        _apply_fill_overrides(child, fill_overrides)
        base_target.append(child)

    for child in overlay_root:
        if _local_tag(child.tag) == "g" and child.attrib.get("id") == "theme-front":
            out_root.append(child)

    ET.indent(out_root, space="  ")
    return resolved, ET.tostring(out_root, encoding="unicode") + "\n"


def render_logo_svg(
    output_path: Path,
    svg_path: Path = DEFAULT_SVG,
    theme: str | None = None,
    mode: str = "readme",
    on_date: date | None = None,
    schedule_path: Path = DEFAULT_SCHEDULE,
) -> tuple[str, Path]:
    """合成并写入最终 SVG 文件，返回 (resolved_theme, output_path)。"""
    resolved, svg_text = compose_logo_svg(
        theme=theme,
        svg_path=svg_path,
        schedule_path=schedule_path,
        mode=mode,
        on_date=on_date,
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(svg_text, encoding="utf-8")
    return resolved, output_path


def render_svg_to_png_bytes(
    svg_path: Path = DEFAULT_SVG,
    size: int = DEFAULT_PNG_SIZE,
    theme: str | None = None,
    mode: str = "readme",
    on_date: date | None = None,
    schedule_path: Path = DEFAULT_SCHEDULE,
) -> bytes:
    """使用 resvg-py 将（可选节日合成后的）SVG 原生光栅化为 RGBA PNG 字节流。"""
    if size <= 0:
        raise ValueError(f"图标尺寸必须为正整数，实际为 {size}")
    resvg_py, _ = _require_render_deps()
    _, svg_text = compose_logo_svg(
        theme=theme,
        svg_path=svg_path,
        schedule_path=schedule_path,
        mode=mode,
        on_date=on_date,
    )
    return bytes(
        resvg_py.svg_to_bytes(
            svg_string=svg_text,
            width=size,
            height=size,
        )
    )


def render_logo_png(
    output_path: Path,
    svg_path: Path = DEFAULT_SVG,
    size: int = DEFAULT_PNG_SIZE,
    theme: str | None = None,
    mode: str = "readme",
    on_date: date | None = None,
    schedule_path: Path = DEFAULT_SCHEDULE,
) -> Path:
    """将 SVG（按主题合成后）渲染为指定尺寸的 PNG 文件并返回输出路径。"""
    png_bytes = render_svg_to_png_bytes(
        svg_path=svg_path,
        size=size,
        theme=theme,
        mode=mode,
        on_date=on_date,
        schedule_path=schedule_path,
    )
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_bytes(png_bytes)
    return output_path


def render_logo_ico(
    output_path: Path,
    svg_path: Path = DEFAULT_SVG,
    sizes: Sequence[int] = ICO_SIZES,
    theme: str | None = None,
    mode: str = "readme",
    on_date: date | None = None,
    schedule_path: Path = DEFAULT_SCHEDULE,
) -> Path:
    """按 sizes 中每个尺寸分别从 SVG 原生光栅化并打包为多帧 Windows ICO。"""
    sorted_sizes = sorted({int(s) for s in sizes}, reverse=True)
    if not sorted_sizes or sorted_sizes[-1] <= 0:
        raise ValueError(f"ICO 尺寸列表无效：{sizes!r}")

    _, Image = _require_render_deps()
    frames = []
    for size in sorted_sizes:
        png_bytes = render_svg_to_png_bytes(
            svg_path=svg_path,
            size=size,
            theme=theme,
            mode=mode,
            on_date=on_date,
            schedule_path=schedule_path,
        )
        with Image.open(io.BytesIO(png_bytes)) as im:
            frames.append(im.convert("RGBA"))

    output_path.parent.mkdir(parents=True, exist_ok=True)
    primary, rest = frames[0], frames[1:]
    primary.save(
        output_path,
        format="ICO",
        sizes=[(s, s) for s in sorted_sizes],
        append_images=rest,
    )
    return output_path


def main(argv: Sequence[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="按节日规则合成 SVG 并渲染 PNG 与多尺寸 ICO 图标"
    )
    parser.add_argument(
        "--svg",
        type=Path,
        default=DEFAULT_SVG,
        help=f"源 SVG 路径（默认：{DEFAULT_SVG}）",
    )
    parser.add_argument(
        "--schedule",
        type=Path,
        default=DEFAULT_SCHEDULE,
        help=f"节日规则表路径（默认：{DEFAULT_SCHEDULE}）",
    )
    parser.add_argument(
        "--theme",
        type=str,
        default=None,
        help="主题名、default 或 auto（默认读取 MDA_LOGO_THEME，否则 default）",
    )
    parser.add_argument(
        "--mode",
        choices=("readme", "release"),
        default=None,
        help="时间窗口模式（readme | release，默认读取 MDA_LOGO_MODE，否则 readme）",
    )
    parser.add_argument(
        "--date",
        type=str,
        default=None,
        help="覆盖判定日期 YYYY-MM-DD（默认按规则表时区取今日）",
    )
    parser.add_argument(
        "--svg-out",
        type=Path,
        help="输出合成后的独立 SVG 路径",
    )
    parser.add_argument(
        "--png",
        type=Path,
        help="输出 PNG 路径",
    )
    parser.add_argument(
        "--size",
        type=int,
        default=DEFAULT_PNG_SIZE,
        help=f"输出 PNG 边长像素（默认：{DEFAULT_PNG_SIZE}）",
    )
    parser.add_argument(
        "--ico",
        type=Path,
        help="输出多尺寸 ICO 路径（包含 256/128/64/48/32/24/16）",
    )
    parser.add_argument(
        "--theme-json",
        type=Path,
        help="输出主题元数据 JSON（theme/date/sha256）供 Pages 变更检测使用",
    )
    parser.add_argument(
        "--print-theme",
        action="store_true",
        help="仅打印命中的主题名",
    )
    args = parser.parse_args(argv)

    theme_arg = args.theme if args.theme is not None else resolve_env_theme(DEFAULT_THEME)
    mode_arg = args.mode if args.mode is not None else resolve_env_mode("readme")
    target_date = parse_iso_date(args.date) if args.date else None

    if (
        args.svg_out is None
        and args.png is None
        and args.ico is None
        and args.theme_json is None
        and not args.print_theme
    ):
        parser.error("至少需要指定 --svg-out / --png / --ico / --theme-json / --print-theme 之一")

    resolved_theme, svg_text = compose_logo_svg(
        theme=theme_arg,
        svg_path=args.svg,
        schedule_path=args.schedule,
        mode=mode_arg,
        on_date=target_date,
    )

    if args.print_theme:
        print(resolved_theme)

    if args.svg_out is not None:
        args.svg_out.parent.mkdir(parents=True, exist_ok=True)
        args.svg_out.write_text(svg_text, encoding="utf-8")
        print(f"Rendered SVG ({resolved_theme}): {args.svg_out}")

    if args.png is not None:
        out_png = render_logo_png(
            args.png,
            svg_path=args.svg,
            size=args.size,
            theme=resolved_theme,
            mode=mode_arg,
            on_date=target_date,
            schedule_path=args.schedule,
        )
        print(f"Rendered PNG ({resolved_theme}, {args.size}x{args.size}): {out_png}")

    if args.ico is not None:
        out_ico = render_logo_ico(
            args.ico,
            svg_path=args.svg,
            theme=resolved_theme,
            mode=mode_arg,
            on_date=target_date,
            schedule_path=args.schedule,
        )
        print(f"Rendered ICO ({resolved_theme}, {','.join(map(str, ICO_SIZES))}): {out_ico}")

    if args.theme_json is not None:
        schedule = _load_schedule(args.schedule)
        eff_date = _schedule_time(target_date, int(schedule.get("timezone_offset_hours", 8))).date()
        meta = {
            "theme": resolved_theme,
            "mode": mode_arg,
            "date": eff_date.isoformat(),
            "sha256": hashlib.sha256(svg_text.encode("utf-8")).hexdigest(),
        }
        args.theme_json.parent.mkdir(parents=True, exist_ok=True)
        args.theme_json.write_text(
            json.dumps(meta, ensure_ascii=False, indent=2) + "\n",
            encoding="utf-8",
        )
        print(f"Wrote theme metadata: {args.theme_json}")

    return 0


if __name__ == "__main__":
    raise SystemExit(main())
