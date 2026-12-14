#!/usr/bin/env python3
"""Offline regressions for the native Signal build input trust boundary."""
import hashlib
import io
from pathlib import Path
import runpy
import tempfile
import unittest
from unittest.mock import patch

BUILD = runpy.run_path(str(Path(__file__).with_name("build-signal-native.py")))


class SignalBuildInputs(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory(prefix="signal-input-test-")
        self.addCleanup(self.temporary.cleanup)
        self.cache = Path(self.temporary.name)
        self.payload = b"reviewed native input"
        self.sha = hashlib.sha256(self.payload).hexdigest()
        self.cached = self.cache / self.sha
        self.url = "https://invalid.example/not-a-real-download"

    def test_offline_go_environment_overrides_network_settings(self):
        with patch.dict("os.environ", GOPROXY="direct", GOSUMDB="sum.golang.org",
                        GONOPROXY="*", GOVCS="*:all", GOTOOLCHAIN="auto"):
            for cgo in ("0", "1"):
                env = BUILD["go_environment"](True, CGO_ENABLED=cgo)
                self.assertEqual(env["CGO_ENABLED"], cgo)
                for key, value in dict(GOPROXY="off", GOSUMDB="off", GONOPROXY="none",
                                       GOVCS="*:off", GOTOOLCHAIN="local").items():
                    self.assertEqual(env[key], value)
            self.assertEqual(BUILD["go_environment"](False)["GOPROXY"], "direct")

    def test_valid_cache_is_verified_without_network(self):
        self.cached.write_bytes(self.payload)
        with patch("urllib.request.urlopen") as download:
            self.assertEqual(BUILD["fetch"](self.url, self.sha, self.cache, True), self.cached)
            download.assert_not_called()

    def test_tampered_cache_is_refused_without_replacement(self):
        self.cached.write_bytes(b"tampered")
        with patch("urllib.request.urlopen") as download:
            with self.assertRaises(RuntimeError):
                BUILD["fetch"](self.url, self.sha, self.cache, False)
            download.assert_not_called()
        self.assertEqual(self.cached.read_bytes(), b"tampered")

    def test_symlinked_cache_is_refused_even_with_matching_contents(self):
        target = self.cache / "other"
        target.write_bytes(self.payload)
        self.cached.symlink_to(target)
        with patch("urllib.request.urlopen") as download:
            with self.assertRaises(RuntimeError):
                BUILD["fetch"](self.url, self.sha, self.cache, False)
            download.assert_not_called()

    def test_missing_offline_input_does_not_download(self):
        with patch("urllib.request.urlopen") as download:
            with self.assertRaises(RuntimeError):
                BUILD["fetch"](self.url, self.sha, self.cache, True)
            download.assert_not_called()

    def test_downloaded_checksum_mismatch_leaves_no_installable_input(self):
        with patch("urllib.request.urlopen", return_value=io.BytesIO(b"tampered")):
            with self.assertRaises(RuntimeError):
                BUILD["fetch"](self.url, self.sha, self.cache, False)
        self.assertEqual(list(self.cache.iterdir()), [])

    def test_matching_download_is_cached_only_after_verification(self):
        with patch("urllib.request.urlopen", return_value=io.BytesIO(self.payload)):
            self.assertEqual(BUILD["fetch"](self.url, self.sha, self.cache, False), self.cached)
        self.assertEqual(list(self.cache.iterdir()), [self.cached])
        self.assertEqual(self.cached.read_bytes(), self.payload)


if __name__ == "__main__":
    unittest.main()
