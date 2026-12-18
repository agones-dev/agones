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

#!/bin/bash

set -x
set -o errexit
set -o nounset
set -o pipefail

CODEGEN_SCRIPT="/go/src/k8s.io/code-generator/kube_codegen.sh"

source "${CODEGEN_SCRIPT}"

echo "Generating CRD client code..."
OUTPUT_DIR="/go/src/agones.dev/agones/pkg/client"
OUTPUT_PKG="agones.dev/agones/pkg/client"
OPENAPI_OUTPUT_DIR="/go/src/agones.dev/agones/pkg/apis/openapi"
OPENAPI_OUTPUT_PKG="agones.dev/agones/pkg/apis/openapi"
OPENAPI_SCHEMA="$(mktemp)"
OPENAPI_REPORT="$(mktemp)"
trap 'rm -f "${OPENAPI_SCHEMA}" "${OPENAPI_REPORT}"' EXIT

kube::codegen::gen_openapi \
  --output-dir "${OPENAPI_OUTPUT_DIR}" \
  --output-pkg "${OPENAPI_OUTPUT_PKG}" \
  --boilerplate /go/src/agones.dev/agones/build/boilerplate.go.txt \
  --report-filename "${OPENAPI_REPORT}" \
  --update-report \
  --extra-pkgs k8s.io/api/admissionregistration/v1 \
  --extra-pkgs k8s.io/api/apps/v1 \
  --extra-pkgs k8s.io/api/autoscaling/v1 \
  --extra-pkgs k8s.io/api/core/v1 \
  --extra-pkgs k8s.io/apimachinery/pkg/util/intstr \
  /go/src/agones.dev/agones/pkg/apis

go run -mod=vendor /go/src/agones.dev/agones/build/scripts/generate-applyconfiguration-openapi \
  --output "${OPENAPI_SCHEMA}"

kube::codegen::gen_client \
  --with-watch \
  --with-applyconfig \
  --applyconfig-openapi-schema "${OPENAPI_SCHEMA}" \
  --output-dir "${OUTPUT_DIR}" \
  --output-pkg "${OUTPUT_PKG}" \
  --boilerplate /go/src/agones.dev/agones/build/boilerplate.go.txt \
  /go/src/agones.dev/agones/pkg/apis

# gen_client only generates apply configurations for packages with +genclient resources, so it skips
# pkg/apis/plugins, whose types are only embedded in other resources. Regenerate the apply configurations
# with it included, so the builders that embed those types take apply configurations rather than the
# API types, and can omit the fields they do not manage.
echo "Generating apply configurations, including pkg/apis/plugins..."
APPLYCONFIG_PKGS=()
while read -r dir; do
  APPLYCONFIG_PKGS+=("agones.dev/agones/${dir#/go/src/agones.dev/agones/}")
done < <(grep -rl --include '*.go' -E '^\s*//\s*\+genclient' /go/src/agones.dev/agones/pkg/apis | xargs -n1 dirname | LC_ALL=C sort -u)

"${GOBIN}/applyconfiguration-gen" \
  --go-header-file /go/src/agones.dev/agones/build/boilerplate.go.txt \
  --output-dir "${OUTPUT_DIR}/applyconfiguration" \
  --output-pkg "${OUTPUT_PKG}/applyconfiguration" \
  --openapi-schema "${OPENAPI_SCHEMA}" \
  "${APPLYCONFIG_PKGS[@]}" \
  agones.dev/agones/pkg/apis/plugins/v1

echo "CRD client code generation complete."

echo "Generating CRD conversions, deepcopy, and defaults code..."

kube::codegen::gen_helpers \
  --boilerplate /go/src/agones.dev/agones/build/boilerplate.go.txt \
  /go/src/agones.dev/agones/pkg/apis

echo "CRD conversions, deepcopy, and defaults code generation complete."
