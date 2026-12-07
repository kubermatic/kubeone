/*
Copyright 2019 The KubeOne Authors.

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

package apiserverstatus

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/tunnel"
)

const (
	healthzEndpoint = "https://%s/healthz"
)

type Report struct {
	Health bool `json:"health,omitempty"`
}

// Get uses the /healthz endpoint to check are all API server instances healthy
func Get(s *state.State, node kubeoneapi.HostConfig) (*Report, error) {
	insecureTLSConfig := &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	roundTripper, err := tunnel.NewHTTPTransport(s.Executor, node, insecureTLSConfig)
	if err != nil {
		return &Report{
			Health: false,
		}, err
	}

	health, err := apiserverHealth(s.Context, roundTripper, s.Cluster.ClusterNetwork.HostInternalAddress(node))
	if err != nil {
		return &Report{
			Health: false,
		}, err
	}

	return &Report{Health: health}, nil
}

// apiserverHealth checks is API server healthy
func apiserverHealth(ctx context.Context, t http.RoundTripper, nodeAddress string) (bool, error) {
	endpoint := fmt.Sprintf(healthzEndpoint, net.JoinHostPort(nodeAddress, "6443"))
	request, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return false, fail.Runtime(err, "apiserver status request")
	}

	httpClient := http.Client{Transport: t}
	resp, err := httpClient.Do(request)
	if err != nil {
		return false, fail.Runtime(err, "apiserver status request")
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, fail.Runtime(err, "apiserver status response body read")
	}

	return string(body) == "ok", nil
}
