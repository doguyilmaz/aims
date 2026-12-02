"""Exercise the npm and shell installers against a temporary release mirror."""

from concurrent.futures import ThreadPoolExecutor
import hashlib
import io
import json
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tarfile
import tempfile
import unittest
import zipfile

ROOT = Path(__file__).resolve().parents[1]
TAG = "v1.2.3"
PROGRAM = b"#!/bin/sh\necho 'aims v1.2.3'\n"


class ReleaseInstallTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.archives = self.root / "download" / TAG
        self.archives.mkdir(parents=True)
        self.sums = {}
        for system, cpu in [
            ("linux", "amd64"), ("linux", "arm64"), ("darwin", "amd64"),
            ("darwin", "arm64"), ("windows", "amd64"),
        ]:
            prefix = f"aims_1.2.3_{system}_{cpu}"
            if system == "windows":
                path = self.archives / (prefix + ".zip")
                with zipfile.ZipFile(path, "w") as archive:
                    archive.writestr("aims.exe", PROGRAM)
            else:
                path = self.archives / (prefix + ".tar.gz")
                with tarfile.open(path, "w:gz") as archive:
                    entry = tarfile.TarInfo("aims")
                    entry.size, entry.mode = len(PROGRAM), 0o755
                    archive.addfile(entry, io.BytesIO(PROGRAM))
            self.sums[path.name] = hashlib.sha256(path.read_bytes()).hexdigest()
        self.write_sums()
        shutil.copytree(ROOT / "scripts/npm", self.root / "scripts/npm")
        for name in ("README.md", "LICENSE"):
            shutil.copy(ROOT / name, self.root / name)

    def write_sums(self):
        (self.archives / "checksums.txt").write_text(
            "".join(f"{value}  {name}\n" for name, value in self.sums.items())
        )

    def build(self, tag=TAG):
        return subprocess.run(
            ["node", self.root / "scripts/npm/build.mjs", tag, "--from", self.archives],
            capture_output=True, text=True,
        )

    def test_npm_release_requires_all_verified_platforms(self):
        result = self.build()
        self.assertEqual(result.returncode, 0, result.stderr)
        package = self.root / "dist/npm/aims"
        self.assertEqual(json.loads((package / "package.json").read_text())["version"], TAG[1:])
        self.assertEqual(len(list((package / "bin").glob("*/*"))), 5)
        for binary in (package / "bin").glob("*/*"):
            self.assertEqual(binary.read_bytes(), PROGRAM)
        self.assertNotEqual(self.build("v1.2.4").returncode, 0)
        name = "aims_1.2.3_windows_amd64.zip"
        checksum = self.sums.pop(name)
        self.write_sums()
        self.assertIn("missing checksum", self.build().stderr)
        self.sums[name] = checksum
        self.write_sums()
        (self.archives / name).write_bytes(b"incomplete")
        self.assertIn("checksum mismatch", self.build().stderr)
        (self.archives / name).unlink()
        self.assertNotEqual(self.build().returncode, 0)
        self.assertEqual((package / "bin/win32-x64/aims.exe").read_bytes(), PROGRAM)

    def test_install_is_atomic_and_accepts_parallel_runs(self):
        dest = self.root / "custom bin"
        env = dict(os.environ, AIMS_VERSION=TAG, AIMS_BASE_URL=self.root.as_uri(),
                   AIMS_BIN_DIR=str(dest), HOME=str(self.root))
        def install(_=None):
            return subprocess.run(["sh", ROOT / "scripts/install.sh"], env=env, capture_output=True)
        with ThreadPoolExecutor(3) as workers:
            for result in workers.map(install, range(3)):
                self.assertEqual(result.returncode, 0, result.stderr)
        binary = dest / "aims"
        self.assertEqual(binary.read_bytes(), PROGRAM)
        cpu = {"x86_64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[platform.machine()]
        name = f"aims_1.2.3_{platform.system().lower()}_{cpu}.tar.gz"
        archive = self.archives / name
        original = archive.read_bytes()
        archive.write_bytes(b"incomplete")
        self.assertNotEqual(install().returncode, 0)
        self.assertEqual(binary.read_bytes(), PROGRAM)
        archive.write_bytes(original)
        binary.unlink()
        binary.mkdir()
        self.assertNotEqual(install().returncode, 0)
        self.assertEqual(list(dest.iterdir()), [binary])
        self.assertEqual(list(binary.iterdir()), [])


if __name__ == "__main__":
    unittest.main()
