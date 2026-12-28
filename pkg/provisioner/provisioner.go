/*
Copyright 2025 The KubeOne Authors.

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

package provisioner

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"text/template"
	"time"

	"github.com/sirupsen/logrus"

	"k8c.io/kubeone/pkg/fail"
	"k8c.io/machine-controller/pkg/cloudprovider"
	cloudprovidererrors "k8c.io/machine-controller/pkg/cloudprovider/errors"
	cloud "k8c.io/machine-controller/pkg/cloudprovider/instance"
	cloudprovidertypes "k8c.io/machine-controller/pkg/cloudprovider/types"
	clusterv1alpha1 "k8c.io/machine-controller/sdk/apis/cluster/v1alpha1"
	"k8c.io/machine-controller/sdk/providerconfig"
	"k8c.io/machine-controller/sdk/providerconfig/configvar"

	ctrlruntimeclient "sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	maxRetrieForMachines = 5
	// vSphere reports guest IPs through VMware Tools, which only happens after
	// the template has been cloned, booted and got a DHCP lease.
	maxRetrieForVsphereMachines = 60
	machineRetryInterval        = 5 * time.Second

	userDataTemplate = `#cloud-config
ssh_pwauth: false

{{- if .ProviderSpec.SSHPublicKeys }}
ssh_authorized_keys:
{{- range .ProviderSpec.SSHPublicKeys }}
- "{{ . }}"
{{- end }}
{{- end }}
`
)

func cleanupTemplateOutput(output string) (string, error) {
	// Valid YAML files are not allowed to have empty lines containing spaces or tabs.
	// So far only cleanup.
	woBlankLines := regexp.MustCompile(`(?m)^[ \t]+$`).ReplaceAllString(output, "")

	return woBlankLines, nil
}

func getUserData(pconfig *providerconfig.Config) (string, error) {
	data := struct {
		ProviderSpec *providerconfig.Config
	}{
		ProviderSpec: pconfig,
	}

	tmpl, err := template.New("user-data").Parse(userDataTemplate)
	if err != nil {
		return "", fail.Runtime(err, "parsing user-data template")
	}

	var buf strings.Builder
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", fail.Runtime(err, "executing user-data template")
	}

	return cleanupTemplateOutput(buf.String())
}

// emptyClient is a controller-runtime client that lists nothing. KubeOne
// talks to the cloud provider before any cluster exists, but some
// machine-controller providers (e.g. vSphere Cleanup, which lists
// PersistentVolumes to detach their disks) unconditionally call data.Client.
// Only List is implemented, other methods panic like a nil client would.
type emptyClient struct {
	ctrlruntimeclient.Client
}

func (emptyClient) List(context.Context, ctrlruntimeclient.ObjectList, ...ctrlruntimeclient.ListOption) error {
	return nil
}

// newProviderData returns ProviderData with an in-memory machine updater.
// KubeOne doesn't persist Machine objects, but some machine-controller
// providers (e.g. Azure) unconditionally call data.Update to manage
// finalizers, which panics if Update is nil.
func newProviderData(ctx context.Context) *cloudprovidertypes.ProviderData {
	return &cloudprovidertypes.ProviderData{
		Ctx:    ctx,
		Client: emptyClient{},
		Update: func(machine *clusterv1alpha1.Machine, modifiers ...cloudprovidertypes.MachineModifier) error {
			for _, modify := range modifiers {
				modify(machine)
			}

			return nil
		},
	}
}

func FindMachines(ctx context.Context, machines []clusterv1alpha1.Machine, logger logrus.FieldLogger) ([]Machine, error) {
	providerData := newProviderData(ctx)

	log := newMachineControllerLogger(logger)

	var instances []cloud.Instance

	for _, machine := range machines {
		prov, err := getProvider(ctx, machine)
		if err != nil {
			return nil, err
		}

		providerInstance, err := prov.Get(ctx, log, &machine, providerData)
		if err != nil {
			if errors.Is(err, cloudprovidererrors.ErrInstanceNotFound) {
				return nil, fail.MachineController(fmt.Errorf("machine %q not found", machine.Name), "looking up machine at cloudprovider")
			}

			return nil, fail.MachineController(err, "getting instance from provider")
		}

		logger.Debugf("found control-plane %q VM with id: %s", machine.Name, providerInstance.ID())

		addresses := providerInstance.Addresses()
		if len(addresses) == 0 {
			return nil, fail.MachineController(fmt.Errorf("machine %s has not been assigned an IP yet", providerInstance.Name()), "getting instance addresses from provider")
		}

		instances = append(instances, providerInstance)
	}

	return getMachineProvisionerOutput(instances), nil
}

// CleanupMachines deletes the instances associated with the given machines at
// the cloud provider and waits for them to be fully cleaned up.
func CleanupMachines(ctx context.Context, machines []clusterv1alpha1.Machine, logger logrus.FieldLogger) error {
	providerData := newProviderData(ctx)

	log := newMachineControllerLogger(logger)

	for _, machine := range machines {
		prov, err := getProvider(ctx, machine)
		if err != nil {
			return err
		}

		logger.Debugf("cleaning up control-plane %q VM", machine.Name)
		_, cleanupErr := prov.Cleanup(ctx, log, &machine, providerData)
		if cleanupErr != nil && !errors.Is(cleanupErr, cloudprovidererrors.ErrInstanceNotFound) {
			return fail.MachineController(cleanupErr, "cleaning up machine at cloudprovider")
		}
	}

	return nil
}

func FindOrCreateMachines(ctx context.Context, machines []clusterv1alpha1.Machine, logger logrus.FieldLogger) ([]Machine, error) {
	providerData := newProviderData(ctx)

	log := newMachineControllerLogger(logger)

	var instances []cloud.Instance

	// TODO: Dump all the errors in an array and do the max that is possible without early exit
	for _, machine := range machines {
		prov, err := getProvider(ctx, machine)
		if err != nil {
			return nil, err
		}

		// Some providers (e.g. KubeVirt, vSphere) often only assign a single
		// in-cluster or LAN (internal) IP to the instance, so we can't wait for
		// both a public and a private IP to be present before considering the
		// instance ready.
		pconfig, err := providerconfig.GetConfig(machine.Spec.ProviderSpec)
		if err != nil {
			return nil, fail.MachineController(err, "reading provider config")
		}
		privateIPOnly := pconfig.CloudProvider == providerconfig.CloudProviderKubeVirt ||
			pconfig.CloudProvider == providerconfig.CloudProviderVsphere

		machineCreated := false
		providerInstance, err := prov.Get(ctx, log, &machine, providerData)
		if err != nil {
			// case 1: instance was not found and we are going to create one
			if errors.Is(err, cloudprovidererrors.ErrInstanceNotFound) {
				// Get userdata (needed to inject SSH keys to instances)
				userdata, userdataErr := getUserData(pconfig)
				if userdataErr != nil {
					return nil, userdataErr
				}

				// Create the instance
				_, createErr := prov.Create(ctx, log, &machine, providerData, userdata)
				if createErr != nil {
					return nil, fail.MachineController(createErr, "creating machine at cloudprovider")
				}
				logger.Debugf("created a new control-plane machine %q", machine.Name)
				machineCreated = true
			} else if ok, _, _ := cloudprovidererrors.IsTerminalError(err); ok {
				// case 2: terminal error was returned and manual interaction is required to recover
				return nil, fail.MachineController(err, "creating machine at cloudprovider")
			} else {
				// case 3: transient error was returned, requeue the request and try again in the future
				return nil, fail.MachineController(err, "getting instance from provider")
			}
		}

		if machineCreated {
			for range addressRetries(pconfig.CloudProvider) {
				providerInstance, err = prov.Get(ctx, log, &machine, providerData)
				if err != nil {
					return nil, fail.MachineController(err, "getting instance from provider")
				}

				addresses := providerInstance.Addresses()
				if privateIPOnly {
					if len(addresses) > 0 {
						break
					}
				} else if len(addresses) > 0 && publicAndPrivateIPExist(addresses) {
					break
				}

				select {
				case <-ctx.Done():
					return nil, fail.MachineController(ctx.Err(), "waiting for instance addresses")
				case <-time.After(machineRetryInterval):
				}
			}
		} else {
			logger.Debugf("control-plane %q VM already exists with id: %s", machine.Name, providerInstance.ID())
		}

		// Instance exists
		addresses := providerInstance.Addresses()
		if len(addresses) == 0 {
			return nil, fail.MachineController(fmt.Errorf("machine %s has not been assigned an IP yet", providerInstance.Name()), "getting instance addresses from provider")
		}

		instances = append(instances, providerInstance)
	}

	return getMachineProvisionerOutput(instances), nil
}

// addressRetries returns how many times to poll a freshly created instance
// for its addresses.
func addressRetries(provider providerconfig.CloudProvider) int {
	if provider == providerconfig.CloudProviderVsphere {
		return maxRetrieForVsphereMachines
	}

	return maxRetrieForMachines
}

func getProvider(ctx context.Context, machine clusterv1alpha1.Machine) (cloudprovidertypes.Provider, error) {
	providerConfig, err := providerconfig.GetConfig(machine.Spec.ProviderSpec)
	if err != nil {
		return nil, fail.MachineController(err, "reading provider config")
	}

	skg := configvar.NewResolver(ctx, nil)
	prov, err := cloudprovider.ForProvider(providerConfig.CloudProvider, skg)
	if err != nil {
		return nil, fail.MachineController(err, "getting cloud provider %q", providerConfig.CloudProvider)
	}

	return prov, nil
}
