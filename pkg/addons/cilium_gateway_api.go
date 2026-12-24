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

package addons

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/sirupsen/logrus"

	kubeoneapi "k8c.io/kubeone/pkg/apis/kubeone"
	"k8c.io/kubeone/pkg/fail"
	"k8c.io/kubeone/pkg/state"
	"k8c.io/kubeone/pkg/templates/resources"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/sets"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	// paramCreateGatewayClass is the name of the addon parameter that tells the cni-cilium addon whether to create
	// the "cilium" GatewayClass.
	paramCreateGatewayClass = "createGatewayClass"

	gatewayClassCRD   = "gatewayclasses.gateway.networking.k8s.io"
	gatewayAPIVersion = "v1"

	// Cilium reads its configuration and looks for the Gateway API CRDs only on start. These pod template annotations
	// roll the pods when either changes.
	gatewayAPIAnnotation         = "kubeone.k8c.io/gateway-api"
	gatewayAPICRDsHashAnnotation = "kubeone.k8c.io/gateway-api-crds-hash"
)

var (
	// requiredGatewayAPICRDs have to be installed, otherwise Cilium disables its Gateway API support.
	requiredGatewayAPICRDs = []string{
		"backendtlspolicies.gateway.networking.k8s.io",
		gatewayClassCRD,
		"gateways.gateway.networking.k8s.io",
		"grpcroutes.gateway.networking.k8s.io",
		"httproutes.gateway.networking.k8s.io",
		"referencegrants.gateway.networking.k8s.io",
		"tlsroutes.gateway.networking.k8s.io",
	}

	// optionalGatewayAPICRDs enable additional Cilium features when installed.
	optionalGatewayAPICRDs = []string{
		"listenersets.gateway.networking.k8s.io",
		"tcproutes.gateway.networking.k8s.io",
		"udproutes.gateway.networking.k8s.io",
	}
)

func ciliumGatewayAPIEnabled(cluster *kubeoneapi.KubeOneCluster) bool {
	cni := cluster.ClusterNetwork.CNI

	return cni != nil && cni.Cilium != nil && cni.Cilium.EnableGatewayAPI
}

// installedGatewayAPICRDs returns the names of the Gateway API CRDs used by Cilium that are ready to use. Only a
// missing CRD counts as not installed, all other errors are returned: treating them as a missing CRD would prune the
// GatewayClass.
func installedGatewayAPICRDs(s *state.State) (sets.Set[string], error) {
	if s.DynamicClient == nil {
		return nil, fail.NoKubeClient()
	}

	installed := sets.New[string]()

	for _, name := range slices.Concat(requiredGatewayAPICRDs, optionalGatewayAPICRDs) {
		crd := &apiextensionsv1.CustomResourceDefinition{}
		if err := s.DynamicClient.Get(s.Context, client.ObjectKey{Name: name}, crd); err != nil {
			if k8serrors.IsNotFound(err) {
				continue
			}

			return nil, fail.KubeClient(err, "getting CustomResourceDefinition %s", name)
		}

		established := slices.ContainsFunc(crd.Status.Conditions, func(c apiextensionsv1.CustomResourceDefinitionCondition) bool {
			return c.Type == apiextensionsv1.Established && c.Status == apiextensionsv1.ConditionTrue
		})
		served := slices.ContainsFunc(crd.Spec.Versions, func(v apiextensionsv1.CustomResourceDefinitionVersion) bool {
			return v.Name == gatewayAPIVersion && v.Served
		})

		if established && served {
			installed.Insert(name)
		}
	}

	return installed, nil
}

func warnMissingGatewayAPICRDs(logger logrus.FieldLogger, installed sets.Set[string]) {
	missing := sets.New(requiredGatewayAPICRDs...).Difference(installed)
	if missing.Len() == 0 {
		return
	}

	logger.Warnf(
		"Cilium Gateway API is enabled, but it will not work until these CRDs are installed in version %s: %s. "+
			"Enable the %q addon or install them manually, then run kubeone apply again",
		gatewayAPIVersion, strings.Join(sets.List(missing), ", "), resources.AddonGatewayAPICRDs,
	)
}

// withCreateGatewayClassParam returns a copy of the addon params with the createGatewayClass param set, unless the
// user already set it in the manifest or in the credentials file.
func (a *applier) withCreateGatewayClassParam(addonParams map[string]string, installedCRDs sets.Set[string]) map[string]string {
	if _, ok := addonParams[paramCreateGatewayClass]; ok {
		return addonParams
	}

	if _, ok := a.AddonParams[resources.AddonCNICilium][paramCreateGatewayClass]; ok {
		return addonParams
	}

	params := maps.Clone(addonParams)
	if params == nil {
		params = map[string]string{}
	}

	params[paramCreateGatewayClass] = strconv.FormatBool(installedCRDs.Has(gatewayClassCRD))

	return params
}

// annotateCiliumForGatewayAPI annotates the pod templates of the Cilium agent and operator, so they are rolled when
// Gateway API gets enabled or disabled. The operator is also rolled when the installed Gateway API CRDs change.
func annotateCiliumForGatewayAPI(objs []*unstructured.Unstructured, installedCRDs sets.Set[string]) error {
	crdsHash := sha256.Sum256([]byte(strings.Join(sets.List(installedCRDs), ",")))

	for _, obj := range objs {
		var key, value string

		switch {
		case obj.GetKind() == "DaemonSet" && obj.GetName() == "cilium":
			key, value = gatewayAPIAnnotation, "enabled"
		case obj.GetKind() == "Deployment" && obj.GetName() == "cilium-operator":
			key, value = gatewayAPICRDsHashAnnotation, hex.EncodeToString(crdsHash[:])
		default:
			continue
		}

		if err := unstructured.SetNestedField(obj.Object, value, "spec", "template", "metadata", "annotations", key); err != nil {
			return fail.Runtime(err, "annotating pod template of %s %q", obj.GetKind(), obj.GetName())
		}
	}

	return nil
}
