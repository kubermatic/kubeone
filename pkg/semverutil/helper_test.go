/*
Copyright 2026 The KubeOne Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package semverutil

import (
	"fmt"
	"testing"

	"github.com/Masterminds/semver/v3"
)

func TestParseContainerImageVersionValid(t *testing.T) {
	t.Parallel()

	testcases := []struct {
		name            string
		image           string
		expectedVersion *semver.Version
	}{
		{
			name:            "docker image",
			image:           "test/test-image:v1.13.3",
			expectedVersion: semver.MustParse("v1.13.3"),
		},
		{
			name:            "docker.io image",
			image:           "docker.io/test/test-image:v1.13.2",
			expectedVersion: semver.MustParse("v1.13.2"),
		},
		{
			name:            "gcr.io image",
			image:           "gcr.io/kubernetes/kubernetes:v1.14.0",
			expectedVersion: semver.MustParse("v1.14.0"),
		},
		{
			name:            "gcr.io image without v prefix",
			image:           "gcr.io/kubernetes:1.14.0",
			expectedVersion: semver.MustParse("1.14.0"),
		},
		{
			name:            "gcr.io image without v prefix and patch version",
			image:           "gcr.io/kubernetes:1.14",
			expectedVersion: semver.MustParse("v1.14.0"),
		},
		{
			name:            "registry with port and path",
			image:           "127.0.0.1:5000/example/kube-apiserver:v1.35.3",
			expectedVersion: semver.MustParse("v1.35.3"),
		},
		{
			name:            "registry with port",
			image:           "my.corp:5000/kube-apiserver:v1.35.3",
			expectedVersion: semver.MustParse("v1.35.3"),
		},
		{
			name:            "registry with port, tag and digest",
			image:           "my.corp:5000/kube-apiserver:v1.35.3@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			expectedVersion: semver.MustParse("v1.35.3"),
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ver, err := ParseContainerImageVersion(tc.image)
			if err != nil {
				t.Fatal(err)
			}
			if !ver.Equal(tc.expectedVersion) {
				t.Fatalf("expected version %s, but got version %s", tc.expectedVersion.String(), ver.String())
			}
		})
	}
}

func TestParseContainerImageVersionInvalid(t *testing.T) {
	t.Parallel()

	testcases := []struct {
		name          string
		image         string
		expectedError error
	}{
		{
			name:          "docker image without version",
			image:         "test/test-image",
			expectedError: fmt.Errorf("invalid container image format: test/test-image"),
		},
		{
			name:          "docker image with the latest tag",
			image:         "test/test-image:latest",
			expectedError: fmt.Errorf("invalid semantic version"),
		},
		{
			name:          "gcr.io image without version",
			image:         "gcr.io/kubernetes/kube-apiserver",
			expectedError: fmt.Errorf("invalid container image format: gcr.io/kubernetes/kube-apiserver"),
		},
		{
			name:          "registry with port without version",
			image:         "127.0.0.1:5000/example/kube-apiserver",
			expectedError: fmt.Errorf("invalid container image format: 127.0.0.1:5000/example/kube-apiserver"),
		},
		{
			name:          "image with digest only",
			image:         "registry.k8s.io/kube-apiserver@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
			expectedError: fmt.Errorf("invalid container image format: registry.k8s.io/kube-apiserver@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"),
		},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseContainerImageVersion(tc.image)
			if err.Error() != tc.expectedError.Error() {
				t.Fatal(err)
			}
		})
	}
}
