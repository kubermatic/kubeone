/*
Copyright 2021 The KubeOne Authors.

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

package tasks

import (
	"bytes"
	"testing"
	"testing/fstest"
	"time"

	"k8c.io/kubeone/pkg/certificate"
)

func Test_timeBefore(t *testing.T) {
	type args struct {
		t1 time.Time
		t2 time.Time
	}
	tests := []struct {
		name string
		args args
		want bool
	}{
		{
			name: "t2 zero",
			args: args{
				t1: time.Now(),
			},
			want: true,
		},
		{
			name: "simple",
			args: args{
				t1: time.Now(),
				t2: time.Now().Add(time.Minute),
			},
			want: true,
		},
		{
			name: "simple",
			args: args{
				t1: time.Now().Add(time.Minute),
				t2: time.Now(),
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := timeBefore(tt.args.t1, tt.args.t2); got != tt.want {
				t.Errorf("timeBefore() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestFetchCerts(t *testing.T) {
	old := testOldCAMaterial(t)

	current, err := certificate.GenerateRotationMaterial(old, []certificate.RotationTrack{certificate.RotationTrackCA}, 24*time.Hour, "")
	if err != nil {
		t.Fatal(err)
	}

	oldCA, newCA := old[certificate.KubernetesCACertPath], current[certificate.KubernetesCACertPath]

	tests := []struct {
		name    string
		content []byte
		want    int
		wantErr bool
	}{
		{name: "single certificate", content: oldCA, want: 1},
		{name: "bundle during PKI rotation", content: bytes.Join([][]byte{oldCA, newCA}, nil), want: 2},
		{name: "not PEM", content: []byte("garbage"), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fsys := fstest.MapFS{"ca.crt": {Data: tt.content}}

			certs, err := fetchCerts(fsys, "ca.crt")
			if (err != nil) != tt.wantErr {
				t.Fatalf("fetchCerts() error = %v, wantErr %v", err, tt.wantErr)
			}
			if len(certs) != tt.want {
				t.Errorf("fetchCerts() returned %d certificates, want %d", len(certs), tt.want)
			}
		})
	}
}
