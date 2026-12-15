"""用小文件验证干净构建、旧版迁移和本地模型保护，无需拉取子模块。"""

import hashlib
import os
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from tools import configure


class ConfigureOCRTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.assets = Path(tmp.name)
        models = self.assets / "MaaCommonAssets/OCR"
        self.source = models / "ppocr_v6/small"
        self.previous = models / "ppocr_v5/zh_cn"
        self.target = self.assets / "resource/model/ocr"
        self.files = {"det.onnx": b"det6", "rec.onnx": b"rec6", "keys.txt": b"a\nb\n"}
        hashes = {k: hashlib.sha256(v).hexdigest() for k, v in self.files.items()}
        model_hashes = patch.object(configure, "OCR_SHA256", hashes)
        model_hashes.start()
        self.addCleanup(model_hashes.stop)
        self.source.mkdir(parents=True)
        self.previous.mkdir(parents=True)
        for name, data in self.files.items():
            (self.source / name).write_bytes(data)
            (self.previous / name).write_bytes(b"old-" + data)

    def test_clean_install_and_repeat_without_submodule(self):
        (self.source / "keys.txt").write_bytes(b"a\r\nb\r\n")
        self.assertTrue(configure.configure_ocr_model(self.assets))
        self.assertEqual(
            {p.name: p.read_bytes() for p in self.target.iterdir()}, self.files
        )
        self.source.rename(self.source.with_name("unavailable"))
        self.assertFalse(configure.configure_ocr_model(self.assets))

    def test_upgrade_default_and_resume_partial_install(self):
        self.target.mkdir(parents=True)
        for name in self.files:
            (self.target / name).write_bytes((self.previous / name).read_bytes())
        (self.source / "README.md").write_bytes(b"v6\n")
        (self.previous / "README.md").write_bytes(b"v5\n")
        (self.target / "README.md").write_bytes(b"v5\r\n")
        (self.target / "notes.txt").write_text("local", encoding="utf-8")
        (self.target / "keys.txt").write_bytes(b"old-a\r\nb\r\n")
        self.assertTrue(configure.configure_ocr_model(self.assets))
        configure.verify_ocr_model(self.target)
        self.assertEqual((self.target / "README.md").read_bytes(), b"v6\n")
        self.assertEqual(
            (self.target / "notes.txt").read_text(encoding="utf-8"), "local"
        )
        (self.target / "det.onnx").unlink()
        (self.target / "rec.onnx").write_bytes(b"old-rec6")
        self.assertTrue(configure.configure_ocr_model(self.assets))
        configure.verify_ocr_model(self.target)

    def test_old_model_link_cannot_mutate_the_submodule(self):
        self.target.parent.mkdir(parents=True)
        if os.name == "nt":
            import _winapi

            _winapi.CreateJunction(str(self.previous), str(self.target))
        else:
            self.target.symlink_to(self.previous, target_is_directory=True)
        with self.assertRaisesRegex(ValueError, "链接"):
            configure.configure_ocr_model(self.assets)
        self.assertEqual((self.previous / "det.onnx").read_bytes(), b"old-det6")

    def test_custom_dictionary_blocks_replacement_of_the_entire_set(self):
        self.target.mkdir(parents=True)
        (self.target / "keys.txt").write_bytes(b"local")
        with self.assertRaisesRegex(ValueError, "keys.txt"):
            configure.configure_ocr_model(self.assets)
        self.assertEqual(list(self.target.iterdir()), [self.target / "keys.txt"])
        self.assertEqual((self.target / "keys.txt").read_bytes(), b"local")

    def test_missing_or_wrong_source_cannot_replace_current_files(self):
        self.target.mkdir(parents=True)
        detector = self.target / "det.onnx"
        detector.write_bytes(b"old-det6")
        source = self.source / "rec.onnx"
        source.unlink()
        for data in (None, b"wrong"):
            with self.subTest(data=data):
                if data is not None:
                    source.write_bytes(data)
                with self.assertRaisesRegex(ValueError, "rec.onnx"):
                    configure.configure_ocr_model(self.assets)
                self.assertEqual(detector.read_bytes(), b"old-det6")


if __name__ == "__main__":
    unittest.main()
