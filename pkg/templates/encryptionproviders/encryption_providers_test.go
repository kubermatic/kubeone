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

package encryptionproviders

import (
	"slices"
	"testing"

	apiserverconfigv1 "k8s.io/apiserver/pkg/apis/apiserver/v1"
)

func TestUpdateEncryptionConfigKeyRotation(t *testing.T) {
	tests := []struct {
		name     string
		existing []apiserverconfigv1.Key
	}{
		{
			name:     "single key",
			existing: []apiserverconfigv1.Key{{Name: "key1", Secret: "secret1"}},
		},
		{
			name: "previous rotation was interrupted before the old key was removed",
			existing: []apiserverconfigv1.Key{
				{Name: "key2", Secret: "secret2"},
				{Name: "key1", Secret: "secret1"},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			config, err := NewEncryptionProvidersConfig(nil)
			if err != nil {
				t.Fatal(err)
			}
			config.Resources[0].Providers[0].AESCBC.Keys = slices.Clone(tt.existing)

			if err := UpdateEncryptionConfigWithNewKey(config); err != nil {
				t.Fatal(err)
			}

			// The new key must not be used for encryption yet.
			keys := slices.Clone(config.Resources[0].Providers[0].AESCBC.Keys)
			if len(keys) != len(tt.existing)+1 || !slices.Equal(keys[:len(tt.existing)], tt.existing) {
				t.Fatalf("got %d keys, want all %d existing keys followed by the new one", len(keys), len(tt.existing))
			}
			newKey := keys[len(keys)-1]

			UpdateEncryptionConfigPromoteNewKey(config)

			keys = config.Resources[0].Providers[0].AESCBC.Keys
			if keys[0] != newKey || !slices.Equal(keys[1:], tt.existing) {
				t.Errorf("want the new key followed by all %d existing keys", len(tt.existing))
			}
		})
	}
}
