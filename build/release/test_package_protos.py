# Copyright Contributors to Agones a Series of LF Projects, LLC.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

import re
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path


SCRIPT = Path(__file__).resolve().with_name("package-protos.py")
ROOT = SCRIPT.parents[2]
IMPORT = re.compile(r'^\s*import\s+(?:(?:public|weak)\s+)?"([^"]+)"\s*;', re.M)


class ProtoReleaseTest(unittest.TestCase):
    def test_release_archives(self):
        version = "1.2.3"
        entrypoints = {
            "sdk": {
                "sdk.proto": "proto/sdk/sdk.proto",
                "alpha.proto": "proto/sdk/alpha/alpha.proto",
                "beta.proto": "proto/sdk/beta/beta.proto",
            },
            "allocation": {
                "proto/allocation/allocation.proto": "proto/allocation/allocation.proto",
                "proto/allocation/processor.proto": "proto/allocation/processor.proto",
            },
        }
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp)
            cmd = [sys.executable, str(SCRIPT), version, tmp]
            subprocess.run(cmd, check=True)
            originals = {}
            for kind, sources in entrypoints.items():
                path = output / f"agones-{kind}-protos-{version}.zip"
                originals[path] = path.read_bytes()
                # Derive the closure from source imports rather than mirroring the packager's list.
                pending = dict(sources)
                expected = {}
                while pending:
                    name, source = pending.popitem()
                    body = (ROOT / source).read_bytes()
                    expected[name] = body
                    for dep in IMPORT.findall(body.decode()):
                        if dep in expected or dep in sources or dep.startswith("google/protobuf/"):
                            continue
                        directory = "googleapis" if dep.startswith("google/") else "grpc-gateway"
                        pending[dep] = f"proto/{directory}/{dep}"
                expected["LICENSE"] = (ROOT / "LICENSE").read_bytes()
                license_path = ROOT / "proto/grpc-gateway/LICENSE.txt"
                expected["licenses/grpc-gateway-LICENSE"] = license_path.read_bytes()
                with zipfile.ZipFile(path) as archive:
                    self.assertCountEqual(archive.namelist(), expected)
                    self.assertIsNone(archive.testzip())
                    for name, body in expected.items():
                        self.assertEqual(archive.read(name), body, name)
                with zipfile.ZipFile(path, "a") as archive:
                    archive.writestr("obsolete.proto", "")
            self.assertCountEqual(output.iterdir(), originals)
            # Running a release again must rebuild, not update an old ZIP in-place.
            subprocess.run(cmd, check=True)
            for path, original in originals.items():
                self.assertEqual(path.read_bytes(), original)

    def test_prerelease_version(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "release"
            version = "1.2.3-rc.1+build.2"
            subprocess.run([sys.executable, str(SCRIPT), version, str(output)], check=True)
            self.assertCountEqual(
                (path.name for path in output.iterdir()),
                [f"agones-sdk-protos-{version}.zip",
                 f"agones-allocation-protos-{version}.zip"],
            )

    def test_missing_source_does_not_publish_bundles(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = Path(tmp) / "repo"
            script = repo / "build/release/package-protos.py"
            script.parent.mkdir(parents=True)
            shutil.copyfile(SCRIPT, script)
            shutil.copyfile(ROOT / "LICENSE", repo / "LICENSE")
            shutil.copytree(ROOT / "proto", repo / "proto")
            # Fail during allocation packaging, after the SDK archive has been staged.
            (repo / "proto/allocation/processor.proto").unlink()
            output = Path(tmp) / "out"
            result = subprocess.run(
                [sys.executable, str(script), "1.2.3", str(output)],
                capture_output=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b"processor.proto", result.stderr)
            self.assertEqual(list(output.iterdir()), [])

    def test_invalid_versions_leave_no_artifacts(self):
        with tempfile.TemporaryDirectory() as tmp:
            for version in ("", "1/2", "release candidate"):
                with self.subTest(version=version):
                    cmd = [sys.executable, str(SCRIPT), version, tmp]
                    result = subprocess.run(cmd, capture_output=True)
                    self.assertNotEqual(result.returncode, 0)
                    self.assertEqual(list(Path(tmp).iterdir()), [])


if __name__ == "__main__":
    unittest.main()
