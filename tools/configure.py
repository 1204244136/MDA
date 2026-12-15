"""为开发环境、桌面发布包和 Android PI 配置同一套 OCR 模型。"""

import hashlib
import tempfile
import zipfile
from pathlib import Path

try:
    from cli_support import configure_utf8_stdio
except ImportError:
    configure_utf8_stdio = None

ASSETS_DIR = Path(__file__).resolve().parents[1] / "assets"
OCR_MODEL = "ppocr_v6/small"
# 与 MaaCommonAssets 子模块一起更新，避免打包时混用不同版本的检测、识别模型和字典。
OCR_SHA256 = {
    "det.onnx": "66c0f34caaf432553710fd9973a7134d8cf924db7109310c3d2562dcc39b209d",
    "rec.onnx": "7dcf6298d77d2a6eb44c1ebeed990826ca895a9c68d955a3eace00763d052949",
    "keys.txt": "b5f2bfe2bdd9448429e3e82b51c789775d9b42f2403d082b00662eb77e401c5d",
}


def _model_bytes(path: Path | zipfile.Path) -> bytes:
    data = path.read_bytes()
    # Windows 的 Git 检出可能把文本换行转换为 CRLF，ONNX 必须逐字节一致。
    return data if path.name.endswith(".onnx") else data.replace(b"\r\n", b"\n")


def verify_ocr_model(ocr_dir: Path | zipfile.Path) -> None:
    for name, expected in OCR_SHA256.items():
        path = ocr_dir / name
        if not path.is_file():
            raise ValueError(f"OCR 缺少 {name}，需要 {OCR_MODEL}")
        if hashlib.sha256(_model_bytes(path)).hexdigest() != expected:
            raise ValueError(f"OCR 文件 {name} 与 {OCR_MODEL} 的 SHA-256 不符")


def verify_ocr_archive(pi: zipfile.ZipFile) -> None:
    verify_ocr_model(zipfile.Path(pi, at="resource/model/ocr/"))


def _needs_update(target: Path, previous: Path) -> bool:
    """仅允许补齐缺件、替换旧版默认文件或恢复中断的升级。"""
    outdated = False
    for name, expected in OCR_SHA256.items():
        path = target / name
        if not path.exists():
            outdated = True
            continue
        data = _model_bytes(path)
        if hashlib.sha256(data).hexdigest() == expected:
            continue
        old = previous / name
        if not old.is_file() or data != _model_bytes(old):
            raise ValueError(
                f"检测到非默认 OCR 文件 {path}，已保留原件。请先将自定义模型移出该目录再重新配置"
            )
        outdated = True
    return outdated


def configure_ocr_model(assets_dir: Path = ASSETS_DIR) -> bool:
    """安装或升级默认模型，返回是否更新了文件。"""
    target = assets_dir / "resource/model/ocr"
    models = assets_dir / "MaaCommonAssets/OCR"
    source = models / OCR_MODEL
    previous = models / "ppocr_v5/zh_cn"
    if not _needs_update(target, previous):
        return False
    if target.resolve() != target.parent.resolve() / target.name:
        raise ValueError(
            f"OCR 目录 {target} 是链接，请先解除链接再配置，以免修改源模型"
        )
    if not source.is_dir():
        raise ValueError(
            f"缺少 OCR 模型 {source}，请运行 git submodule update --init assets/MaaCommonAssets"
        )

    # 先准备并核对完整模型，再逐文件替换，避免复制失败时损坏已有模型。
    target.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=target.parent) as tmp:
        staged = Path(tmp)
        for name in OCR_SHA256:
            path = source / name
            if not path.is_file():
                raise ValueError(f"OCR 模型缺少 {path}")
            (staged / name).write_bytes(_model_bytes(path))
        readme = target / "README.md"
        old_readme = previous / "README.md"
        if (source / "README.md").is_file() and (
            not readme.exists()
            or (
                old_readme.is_file()
                and _model_bytes(readme) == _model_bytes(old_readme)
            )
        ):
            (staged / "README.md").write_bytes((source / "README.md").read_bytes())
        verify_ocr_model(staged)
        for path in staged.iterdir():
            path.replace(target / path.name)
    return True


if __name__ == "__main__":
    if configure_utf8_stdio:
        configure_utf8_stdio()
    try:
        configure_ocr_model()
    except (OSError, ValueError) as exc:
        raise SystemExit(str(exc)) from exc
    print(f"OCR 模型已就绪 {OCR_MODEL}")
