#!/usr/bin/env bash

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

set -ex
GO111MODULE=off
DIR=/go/src/agones.dev/agones/test/sdk/cpp/
SANITIZER_FLAGS="-fsanitize=address,undefined -fno-omit-frame-pointer"
echo "$DIR"/sdk

# Copy CPP SDK sources unconditionally and reconfigure so source or build-flag changes are picked up.
mkdir -p "$DIR"/sdk/.build
cp -r /go/src/agones.dev/agones/sdks/cpp/* $DIR/sdk
cd $DIR/sdk/.build
cmake .. -DCMAKE_BUILD_TYPE=RelWithDebInfo -DAGONES_SILENT_OUTPUT=OFF \
  -DCMAKE_CXX_FLAGS="${SANITIZER_FLAGS}" \
  -DCMAKE_INSTALL_PREFIX=$DIR/sdk/.build -G "Unix Makefiles" -Wno-dev
cmake --build . --target install -j$(nproc)
cd $DIR && mkdir -p .build && cd .build
cmake .. -G "Unix Makefiles" \
   -DCMAKE_PREFIX_PATH=$DIR/sdk/.build \
   -Dagones_DIR=$DIR/sdk/.build/agones/cmake \
   -DCMAKE_BUILD_TYPE=RelWithDebInfo \
   -DCMAKE_CXX_FLAGS="${SANITIZER_FLAGS}" \
   -DCMAKE_EXE_LINKER_FLAGS="-fsanitize=address,undefined" \
   -DCMAKE_INSTALL_PREFIX=.bin
cmake --build . --target install -j$(nproc)
