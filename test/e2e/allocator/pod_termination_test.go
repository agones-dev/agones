// Copyright Contributors to Agones a Series of LF Projects, LLC.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package allocator

import (
	"context"
	"testing"
	"time"

	pb "agones.dev/agones/pkg/allocation/go"
	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	helper "agones.dev/agones/test/e2e/allochelper"
	e2e "agones.dev/agones/test/e2e/framework"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/status"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/wait"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	retryInterval = 5 * time.Second
	retryTimeout  = 45 * time.Second

	// allocations is how many Allocate calls are made, retryInterval apart. 10 calls span ~45s,
	// which covers the deleted allocators' whole shutdown (deleted ~5s in, then up to
	// terminationGracePeriodSeconds = 27s by default). The fleet is sized from it so it can't run dry.
	allocations = 10

	// allocateTimeout bounds each Allocate call so a request stuck on a dead connection fails the
	// test instead of hanging until the go test timeout (#4727). It leaves room for the client
	// keepalive (10s + 5s, see allochelper.GetAllocatorClient) to detect a dead connection and
	// for the retry policy to reconnect to a live allocator.
	allocateTimeout = 30 * time.Second
)

func TestAllocatorAfterDeleteReplica(t *testing.T) {
	ctx := context.Background()
	logger := e2e.TestLogger(t)

	// initialize gRPC client, which tests the connection
	grpcClient, err := helper.GetAllocatorClient(ctx, t, framework)
	require.NoError(t, err, "Could not initialize rpc client")

	// poll and wait until all allocator pods are available
	err = wait.PollUntilContextTimeout(context.Background(), retryInterval, retryTimeout, true, func(ctx context.Context) (done bool, err error) {
		deployment, err := framework.KubeClient.AppsV1().Deployments("agones-system").Get(ctx, "agones-allocator", metav1.GetOptions{})
		if err != nil {
			return true, err
		}
		if deployment.Status.Replicas != deployment.Status.AvailableReplicas {
			logger.Infof("Waiting for agones-allocator to stabilize: %d/%d replicas available", deployment.Status.AvailableReplicas, deployment.Status.ReadyReplicas)
			return false, nil
		}
		return true, nil
	})
	require.NoError(t, err, "Failed to stabilize agones-allocator")

	// create fleet, with a GameServer for every allocation made below
	flt, err := helper.CreateFleetWithOpts(ctx, framework.Namespace, framework, func(f *agonesv1.Fleet) {
		f.Spec.Replicas = allocations
	})
	require.NoError(t, err)
	defer func() {
		if err := framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.ObjectMeta.Name, metav1.DeleteOptions{}); err != nil {
			logger.WithError(err).Warnf("Could not delete fleet %s", flt.ObjectMeta.Name)
		}
	}()
	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))

	logger.Infof("=== agones-allocator available, gRPC client initialized ===")

	// One probe into the test, delete all of the allocators except 1
	go func() {
		time.Sleep(retryInterval)

		list, err := framework.KubeClient.CoreV1().Pods("agones-system").List(
			ctx, metav1.ListOptions{LabelSelector: labels.Set{"multicluster.agones.dev/role": "allocator"}.String()})
		if assert.NoError(t, err, "Could not list allocator pods") {
			for _, pod := range list.Items[1:] {
				logger.Infof("Deleting Pod %s", pod.ObjectMeta.Name)
				err = helper.DeleteAgonesPod(ctx, pod.ObjectMeta.Name, "agones-system", framework)
				assert.NoError(t, err, "Could not delete allocator pod")
			}
		}
	}()

	request := &pb.AllocationRequest{
		Namespace:                    framework.Namespace,
		PreferredGameServerSelectors: []*pb.GameServerSelector{{MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name}}}, //nolint:staticcheck // intentionally retained for backward-compatible allocation requests
		Scheduling:                   pb.AllocationRequest_Packed,
		Metadata:                     &pb.MetaPatch{Labels: map[string]string{"gslabel": "allocatedbytest"}},
	}

	// Keep making calls till we know the draining time has passed. Every call must succeed.
	for i := range allocations {
		if i > 0 {
			time.Sleep(retryInterval)
		}

		callCtx, cancel := context.WithTimeout(ctx, allocateTimeout)
		response, err := grpcClient.Allocate(callCtx, request)
		cancel()
		logger.Infof("allocation %d/%d: err = %v (code = %v), response = %v", i+1, allocations, err, status.Code(err), response)
		require.NoError(t, err, "Failed grpc allocation request %d/%d", i+1, allocations)
		helper.ValidateAllocatorResponse(t, response)
	}
}
