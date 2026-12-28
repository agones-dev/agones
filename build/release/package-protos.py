#!/usr/bin/env python3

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

"""Build the two versioned Agones protobuf source archives without publishing them."""

import argparse
import re
from pathlib import Path
from tempfile import TemporaryDirectory
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo


ROOT = Path(__file__).resolve().parents[2]


def write_bundle(archive, entrypoints, google_protos):
    files = {
        "LICENSE": "LICENSE",
        "licenses/grpc-gateway-LICENSE": "proto/grpc-gateway/LICENSE.txt",
        **entrypoints,
    }
    for name in ("api/annotations", "api/http", *google_protos):
        path = f"google/{name}.proto"
        files[path] = f"proto/googleapis/{path}"
    for name in ("annotations", "openapiv2"):
        path = f"protoc-gen-openapiv2/options/{name}.proto"
        files[path] = f"proto/grpc-gateway/{path}"

    with ZipFile(archive, "w") as output:
        for path, source in sorted(files.items()):
            # ZipInfo uses a fixed timestamp; don't inherit the checkout's mtime or mode.
            info = ZipInfo(path)
            info.create_system = 3
            info.external_attr = 0o100644 << 16
            output.writestr(info, (ROOT / source).read_bytes(), compress_type=ZIP_DEFLATED)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("version")
    parser.add_argument("output_dir", type=Path)
    args = parser.parse_args()
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._+-]*", args.version):
        parser.error("version must be a nonempty filename component (e.g. 1.63.0)")

    args.output_dir.mkdir(parents=True, exist_ok=True)
    with TemporaryDirectory(dir=args.output_dir) as staging:
        sdk = Path(staging) / f"agones-sdk-protos-{args.version}.zip"
        allocation = Path(staging) / f"agones-allocation-protos-{args.version}.zip"
        # Preserve the descriptor filenames used by the upstream code generators.
        write_bundle(sdk, {
            "sdk.proto": "proto/sdk/sdk.proto",
            "alpha.proto": "proto/sdk/alpha/alpha.proto",
            "beta.proto": "proto/sdk/beta/beta.proto",
        }, ("api/client", "api/field_behavior", "api/launch_stage", "api/resource"))
        write_bundle(allocation, {
            path: path for path in ("proto/allocation/allocation.proto", "proto/allocation/processor.proto")
        }, ("rpc/status",))
        for archive in (sdk, allocation):
            archive.replace(args.output_dir / archive.name)


if __name__ == "__main__":
    main()
