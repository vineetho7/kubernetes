/*
Copyright The Kubernetes Authors.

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

package dynamicresources

import (
	"testing"

	resourceapi "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	utilfeature "k8s.io/apiserver/pkg/util/feature"
	featuregatetesting "k8s.io/component-base/featuregate/testing"
	"k8s.io/dynamic-resource-allocation/structured"
	"k8s.io/klog/v2/ktesting"
	"k8s.io/kubernetes/pkg/features"
)

// claimWithShare returns a claim that got a share of dev-0 while
// DRAConsumableCapacity was enabled.
func claimWithShare(name string) *resourceapi.ResourceClaim {
	shareID := types.UID("share-" + name)
	return &resourceapi.ResourceClaim{
		ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: name, UID: types.UID(name)},
		Status: resourceapi.ResourceClaimStatus{
			Allocation: &resourceapi.AllocationResult{
				Devices: resourceapi.DeviceAllocationResult{
					Results: []resourceapi.DeviceRequestAllocationResult{{
						Request: "req", Driver: "driver.example.com", Pool: "pool", Device: "dev-0", ShareID: &shareID,
					}},
				},
			},
		},
	}
}

// Regression test for https://github.com/kubernetes/kubernetes/issues/145131.
// With DRAConsumableCapacity disabled, deleting one of two claims that share
// dev-0 must not make dev-0 look free, and deleting both must free it.
func TestAllocatedDevicesKeepsRemainingHold(t *testing.T) {
	featuregatetesting.SetFeatureGateDuringTest(t, utilfeature.DefaultFeatureGate, features.DRAConsumableCapacity, false)
	logger, _ := ktesting.NewTestContext(t)
	a := newAllocatedDevices(logger)
	a.onAdd(claimWithShare("claim-a"))
	a.onAdd(claimWithShare("claim-b"))
	id := structured.MakeDeviceID("driver.example.com", "pool", "dev-0")

	a.onDelete(claimWithShare("claim-a"))
	if ids, _ := a.get(); !ids.Has(id) {
		t.Errorf("device %s is held by claim-b but not in the allocated set %v", id, ids)
	}

	a.onDelete(claimWithShare("claim-b"))
	if ids, _ := a.get(); ids.Has(id) {
		t.Errorf("device %s is held by no claim but still in the allocated set %v", id, ids)
	}
	if len(a.idHolders) != 0 {
		t.Errorf("holder records left after all claims were removed: %v", a.idHolders)
	}
}

// A claim reported twice (for example add followed by an update) must be
// counted once, so removing it once frees the device.
func TestAllocatedDevicesDuplicateAddCountsOnce(t *testing.T) {
	logger, _ := ktesting.NewTestContext(t)
	a := newAllocatedDevices(logger)
	claim := claimWithShare("claim-a")
	a.onAdd(claim)
	a.onAdd(claim)
	a.onDelete(claim)
	if ids, _ := a.get(); len(ids) != 0 {
		t.Errorf("device still allocated after its only claim was removed: %v", ids)
	}
}

// Removing a claim that was never recorded must not panic.
func TestAllocatedDevicesRemoveUnknownClaim(t *testing.T) {
	logger, _ := ktesting.NewTestContext(t)
	a := newAllocatedDevices(logger)
	a.onDelete(claimWithShare("claim-x"))
	if ids, _ := a.get(); len(ids) != 0 {
		t.Errorf("unexpected allocated devices: %v", ids)
	}
}
