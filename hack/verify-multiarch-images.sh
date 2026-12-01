#!/usr/bin/env bash

# Copyright 2026 The KubeOne Authors.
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

# Lists the images used by KubeOne (`kubeone config images list`) and checks
# with crane that each of them is published for all required architectures.
#
# Usage:
#   ./hack/verify-multiarch-images.sh [kubeone config images list flags...]
#
# Without arguments, `--all` is passed to `kubeone config images list`.
#
# Examples:
#   ./hack/verify-multiarch-images.sh
#   ./hack/verify-multiarch-images.sh --provider aws,hetzner
#   ./hack/verify-multiarch-images.sh --kubernetes-version 1.36.0 --filter base
#
# Available variables:
#
#   KUBEONE [default=go run . from the repository root]
#     kubeone command used to list the images, e.g. ./dist/kubeone
#
#   REQUIRED_ARCHS [default="amd64 arm64"]
#     space separated list of architectures every image must provide
#
#   JOBS [default=8]
#     number of images to inspect in parallel
#
# Requires: crane, jq. Exit code is 1 if at least one image is missing a
# required architecture or could not be inspected.

set -euo pipefail

cd "$(dirname "$0")/.."

REQUIRED_ARCHS=${REQUIRED_ARCHS:-"amd64 arm64"}
JOBS=${JOBS:-8}
export REQUIRED_ARCHS

for bin in crane jq; do
  if ! command -v "$bin" > /dev/null; then
    echo "error: $bin is required but was not found in PATH" >&2
    exit 1
  fi
done

if [[ -n "${KUBEONE:-}" ]]; then
  read -r -a kubeone_cmd <<< "$KUBEONE"
else
  kubeone_cmd=(go run .)
fi

list_args=("$@")
if [[ ${#list_args[@]} -eq 0 ]]; then
  list_args=(--all)
fi

# Prints one result line per image:
#   OK      <image> <archs>
#   MISSING <image> <archs> missing=<archs>
#   ERROR   <image> <reason>
check_image() {
  local image="$1"
  local manifest archs

  if ! manifest="$(crane manifest "$image" 2> /dev/null)"; then
    echo "ERROR   $image failed to fetch manifest"
    return
  fi

  if jq -e 'has("manifests")' <<< "$manifest" > /dev/null; then
    # Image index / manifest list. Skip attestation manifests (unknown/unknown).
    archs="$(jq -r '
      [.manifests[]
        | select(.platform != null and .platform.os != "unknown")
        | .platform.architecture + (if .platform.variant then "/" + .platform.variant else "" end)]
      | unique | join(",")' <<< "$manifest")"
  else
    # Single-platform image, read architecture from the image config.
    local config
    if ! config="$(crane config "$image" 2> /dev/null)"; then
      echo "ERROR   $image failed to fetch config"
      return
    fi
    archs="$(jq -r '.architecture + (if .variant then "/" + .variant else "" end)' <<< "$config")"
  fi

  local missing=()
  local arch
  for arch in $REQUIRED_ARCHS; do
    # match "arch" exactly or "arch/<variant>"
    if ! grep -qE "(^|,)${arch}(/[^,]*)?(,|$)" <<< "$archs"; then
      missing+=("$arch")
    fi
  done

  if [[ ${#missing[@]} -eq 0 ]]; then
    echo "OK      $image $archs"
  else
    local IFS=,
    echo "MISSING $image ${archs:-none} missing=${missing[*]}"
  fi
}
export -f check_image

echo "Listing images: ${kubeone_cmd[*]} config images list ${list_args[*]}" >&2
images="$("${kubeone_cmd[@]}" config images list "${list_args[@]}" | sort -u)"

if [[ -z "$images" ]]; then
  echo "error: no images listed" >&2
  exit 1
fi

echo "Inspecting $(wc -l <<< "$images") images (required: $REQUIRED_ARCHS)" >&2

results="$(xargs -P "$JOBS" -I{} bash -c 'check_image "$1"' _ {} <<< "$images" | sort -k1,1r -k2,2)"
echo "$results"

failed="$(grep -cvE '^OK ' <<< "$results" || true)"
if [[ "$failed" -gt 0 ]]; then
  echo >&2
  echo "$failed image(s) are not available for all of: $REQUIRED_ARCHS" >&2
  exit 1
fi

echo >&2
echo "All images are available for: $REQUIRED_ARCHS" >&2
