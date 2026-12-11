// Copyright Contributors to Agones a Series of LF Projects, LLC.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	pb "agones.dev/agones/pkg/allocation/go"
	agonesv1 "agones.dev/agones/pkg/apis/agones/v1"
	multiclusterv1 "agones.dev/agones/pkg/apis/multicluster/v1"
	"agones.dev/agones/pkg/util/runtime"
	helper "agones.dev/agones/test/e2e/allochelper"
	e2e "agones.dev/agones/test/e2e/framework"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/wrapperspb"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/apimachinery/pkg/util/wait"
)

const (
	agonesSystemNamespace          = "agones-system"
	allocatorServiceName           = "agones-allocator"
	allocatorTLSName               = "allocator-tls"
	tlsCrtTag                      = "tls.crt"
	tlsKeyTag                      = "tls.key"
	allocatorReqURLFmt             = "%s:%d"
	allocatorClientSecretName      = "allocator-client.default"
	allocatorClientSecretNamespace = "default"
)

func TestAllocatorWithDeprecatedRequired(t *testing.T) {
	ctx := context.Background()

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	var flt *agonesv1.Fleet
	var err error

	flt, err = helper.CreateFleet(ctx, framework.Namespace, framework)
	require.NoError(t, err)
	defer framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck

	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))
	request := &pb.AllocationRequest{
		Namespace:                    framework.Namespace,                                                                                      //nolint:staticcheck // intentionally retained for backward-compatible allocation requests
		RequiredGameServerSelector:   &pb.GameServerSelector{MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name}},     //nolint:staticcheck // intentionally retained for backward-compatible allocation requests
		PreferredGameServerSelectors: []*pb.GameServerSelector{{MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name}}}, //nolint:staticcheck // intentionally retained for backward-compatible allocation requests
		Scheduling:                   pb.AllocationRequest_Packed,
		Metadata:                     &pb.MetaPatch{Labels: map[string]string{"gslabel": "allocatedbytest"}},
	}

	var response *pb.AllocationResponse
	// wait for the allocation system to come online
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		// create the grpc client each time, as we may end up looking at an old cert
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		dialOpts, err := helper.CreateRemoteClusterDialOptions(ctx, allocatorClientSecretNamespace, allocatorClientSecretName, tlsCA, framework)
		require.NoError(c, err)

		conn, err := grpc.NewClient(requestURL, dialOpts...)
		require.NoError(c, err, "failing grpc.NewClient")
		defer conn.Close() //nolint:errcheck

		grpcClient := pb.NewAllocationServiceClient(conn)
		response, err = grpcClient.Allocate(ctx, request)
		require.NoError(c, err, "failing Allocate request")
		helper.ValidateAllocatorResponse(t, response)

		// let's do a re-allocation
		//nolint:staticcheck // SA1019: covers the deprecated PreferredGameServerSelectors field
		request.PreferredGameServerSelectors[0].GameServerState = pb.GameServerSelector_ALLOCATED
		allocatedResponse, err := grpcClient.Allocate(ctx, request)
		require.NoError(c, err)
		require.Equal(c, response.GetGameServerName(), allocatedResponse.GetGameServerName())
		helper.ValidateAllocatorResponse(t, allocatedResponse)
	}, 5*time.Minute, 2*time.Second)
}

func TestAllocatorWithSelectors(t *testing.T) {
	ctx := context.Background()

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	var flt *agonesv1.Fleet
	var err error

	flt, err = helper.CreateFleet(ctx, framework.Namespace, framework)
	require.NoError(t, err)
	defer framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck

	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))
	request := &pb.AllocationRequest{
		Namespace:           framework.Namespace,
		GameServerSelectors: []*pb.GameServerSelector{{MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name}}},
		Scheduling:          pb.AllocationRequest_Packed,
		Metadata:            &pb.MetaPatch{Labels: map[string]string{"gslabel": "allocatedbytest", "blue-frog.fred_thing": "test.dog_fred-blue"}},
	}

	var response *pb.AllocationResponse
	// wait for the allocation system to come online
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		// create the grpc client each time, as we may end up looking at an old cert
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		dialOpts, err := helper.CreateRemoteClusterDialOptions(ctx, allocatorClientSecretNamespace, allocatorClientSecretName, tlsCA, framework)
		require.NoError(c, err)

		conn, err := grpc.NewClient(requestURL, dialOpts...)
		require.NoError(c, err, "failing grpc.NewClient")
		defer conn.Close() //nolint:errcheck

		grpcClient := pb.NewAllocationServiceClient(conn)
		response, err = grpcClient.Allocate(ctx, request)
		require.NoError(c, err, "failing Allocate request")
		helper.ValidateAllocatorResponse(t, response)

		// let's do a re-allocation
		request.GameServerSelectors[0].GameServerState = pb.GameServerSelector_ALLOCATED
		allocatedResponse, err := grpcClient.Allocate(ctx, request)
		assert.NoError(c, err)
		assert.Equal(c, response.GetGameServerName(), allocatedResponse.GetGameServerName())
		helper.ValidateAllocatorResponse(t, allocatedResponse)
		assert.Equal(c, flt.ObjectMeta.Name, allocatedResponse.GetMetadata().GetLabels()[agonesv1.FleetNameLabel])

	}, 5*time.Minute, 2*time.Second)
}

func TestAllocatorWithMatchExpressions(t *testing.T) {
	ctx := context.Background()

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	flt, err := helper.CreateFleetWithOpts(ctx, framework.Namespace, framework, func(f *agonesv1.Fleet) {
		if f.Spec.Template.ObjectMeta.Labels == nil {
			f.Spec.Template.ObjectMeta.Labels = make(map[string]string)
		}
		f.Spec.Template.ObjectMeta.Labels["tier"] = "staging"
	})
	require.NoError(t, err)
	defer framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck
	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))

	// Allocate using matchExpressions (In operator) — should succeed.
	request := &pb.AllocationRequest{
		Namespace: framework.Namespace,
		GameServerSelectors: []*pb.GameServerSelector{{
			MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name},
			MatchExpressions: []*pb.LabelMatchExpressions{
				{Key: "tier", Operator: pb.LabelMatchExpressions_In, Values: []string{"staging", "production"}},
			},
		}},
		Scheduling: pb.AllocationRequest_Packed,
		Metadata:   &pb.MetaPatch{Labels: map[string]string{"gslabel": "allocatedbytest"}},
	}

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		dialOpts, err := helper.CreateRemoteClusterDialOptions(ctx, allocatorClientSecretNamespace, allocatorClientSecretName, tlsCA, framework)
		require.NoError(c, err)

		conn, err := grpc.NewClient(requestURL, dialOpts...)
		require.NoError(c, err, "failing grpc.NewClient")
		defer conn.Close() //nolint:errcheck

		grpcClient := pb.NewAllocationServiceClient(conn)
		response, err := grpcClient.Allocate(ctx, request)
		require.NoError(c, err, "failing Allocate request")
		helper.ValidateAllocatorResponse(t, response)
		require.Equal(t, "staging", response.GetMetadata().GetLabels()["tier"])
		require.Equal(t, "allocatedbytest", response.GetMetadata().GetLabels()["gslabel"])

		// Attempt allocation with NotIn on the same label value — should find no match.
		noMatchRequest := &pb.AllocationRequest{
			Namespace: framework.Namespace,
			GameServerSelectors: []*pb.GameServerSelector{{
				MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name},
				MatchExpressions: []*pb.LabelMatchExpressions{
					{Key: "tier", Operator: pb.LabelMatchExpressions_NotIn, Values: []string{"staging"}},
				},
			}},
		}
		noMatchResponse, err := grpcClient.Allocate(ctx, noMatchRequest)
		require.Nil(c, noMatchResponse)
		st, ok := status.FromError(err)
		require.True(c, ok)
		require.Equal(c, codes.ResourceExhausted, st.Code())
	}, 5*time.Minute, 2*time.Second)
}

func TestRestAllocatorWithDeprecatedRequired(t *testing.T) {
	ctx := context.Background()

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	flt, err := helper.CreateFleet(ctx, framework.Namespace, framework)
	require.NoError(t, err)
	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))
	defer framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck

	request := &pb.AllocationRequest{
		Namespace:                    framework.Namespace,                                                                                      //nolint:staticcheck // intentionally retained for backward-compatible allocation requests
		RequiredGameServerSelector:   &pb.GameServerSelector{MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name}},     //nolint:staticcheck // intentionally retained for backward-compatible allocation requests
		PreferredGameServerSelectors: []*pb.GameServerSelector{{MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name}}}, //nolint:staticcheck // intentionally retained for backward-compatible allocation requests
		Scheduling:                   pb.AllocationRequest_Packed,
		Metadata:                     &pb.MetaPatch{Labels: map[string]string{"gslabel": "allocatedbytest"}},
	}
	tlsCfg, err := helper.GetTLSConfig(ctx, allocatorClientSecretNamespace, allocatorClientSecretName, tlsCA, framework)
	require.NoError(t, err)
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
		},
	}
	jsonRes, err := json.Marshal(request)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, "https://"+requestURL+"/gameserverallocation", bytes.NewBuffer(jsonRes))
	require.NoError(t, err, "failed to create rest request")

	// wait for the allocation system to come online
	err = wait.PollUntilContextTimeout(context.Background(), 2*time.Second, 5*time.Minute, true, func(_ context.Context) (bool, error) {
		resp, err := client.Do(req)
		if err != nil {
			logrus.WithError(err).Info("failed Allocate rest request")
			return false, nil
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			logrus.WithError(err).Info("failed to read Allocate response body")
			return false, nil
		}
		defer resp.Body.Close() //nolint:errcheck
		var response pb.AllocationResponse
		err = json.Unmarshal(body, &response)
		if err != nil {
			logrus.WithError(err).Info("failed to unmarshal Allocate response")
			return false, nil
		}
		helper.ValidateAllocatorResponse(t, &response)
		return true, nil
	})

	assert.NoError(t, err)
}

func TestAllocatorWithCountersAndLists(t *testing.T) {
	if !runtime.FeatureEnabled(runtime.FeatureCountsAndLists) {
		t.Skip("FeatureCountsAndLists is not enabled")
		return
	}
	ctx := context.Background()

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	var flt *agonesv1.Fleet
	var err error
	flt, err = helper.CreateFleetWithOpts(ctx, framework.Namespace, framework, func(f *agonesv1.Fleet) {
		f.Spec.Template.Spec.Counters = map[string]agonesv1.CounterStatus{
			"players": {
				Capacity: 10,
			},
		}
		f.Spec.Template.Spec.Lists = map[string]agonesv1.ListStatus{
			"rooms": {
				Capacity: 10,
			},
		}
	})
	require.NoError(t, err)
	defer framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck
	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))

	request := &pb.AllocationRequest{
		Namespace: framework.Namespace,
		GameServerSelectors: []*pb.GameServerSelector{{
			MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name},
			Counters: map[string]*pb.CounterSelector{
				"players": {
					MinAvailable: 1,
				},
			},
			Lists: map[string]*pb.ListSelector{
				"rooms": {
					MinAvailable: 1,
				},
			},
		}},
		Counters: map[string]*pb.CounterAction{
			"players": {
				Action: wrapperspb.String(agonesv1.GameServerPriorityIncrement),
				Amount: wrapperspb.Int64(1),
			},
		},
		Lists: map[string]*pb.ListAction{
			"rooms": {
				AddValues:    []string{"1"},
				DeleteValues: []string{"2"}, // This action is ignored. (Value does not exist.)
			},
		},
	}
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		dialOpts, err := helper.CreateRemoteClusterDialOptions(ctx, allocatorClientSecretNamespace, allocatorClientSecretName, tlsCA, framework)
		require.NoError(c, err)
		conn, err := grpc.NewClient(requestURL, dialOpts...)
		require.NoError(c, err, "failing grpc.NewClient")
		defer conn.Close() //nolint:errcheck

		grpcClient := pb.NewAllocationServiceClient(conn)
		response, err := grpcClient.Allocate(ctx, request)
		require.NoError(c, err)
		assert.Contains(c, response.GetCounters(), "players")
		assert.Equal(c, int64(10), response.GetCounters()["players"].GetCapacity().GetValue())
		assert.Equal(c, int64(1), response.GetCounters()["players"].GetCount().GetValue())
		assert.Contains(c, response.GetLists(), "rooms")
		assert.Equal(c, int64(10), response.GetLists()["rooms"].GetCapacity().GetValue())
		assert.Equal(c, request.GetLists()["rooms"].GetAddValues(), response.GetLists()["rooms"].GetValues())
		assert.NotEqual(c, request.GetLists()["rooms"].GetDeleteValues(), response.GetLists()["rooms"].GetValues())
	}, 5*time.Minute, 2*time.Second)
}

func TestRestAllocatorWithCountersAndLists(t *testing.T) {
	if !runtime.FeatureEnabled(runtime.FeatureCountsAndLists) {
		t.Skip("FeatureCountsAndLists is not enabled")
		return
	}
	ctx := context.Background()

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	var flt *agonesv1.Fleet
	var err error
	flt, err = helper.CreateFleetWithOpts(ctx, framework.Namespace, framework, func(f *agonesv1.Fleet) {
		f.Spec.Template.Spec.Counters = map[string]agonesv1.CounterStatus{
			"players": {
				Capacity: 10,
			},
		}
		f.Spec.Template.Spec.Lists = map[string]agonesv1.ListStatus{
			"rooms": {
				Values:   []string{"one", "two", "three"},
				Capacity: 10,
			},
		}
	})
	require.NoError(t, err)
	defer framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck
	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))

	request := &pb.AllocationRequest{
		Namespace: framework.Namespace,
		GameServerSelectors: []*pb.GameServerSelector{{
			MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name},
			Counters: map[string]*pb.CounterSelector{
				"players": {
					MinAvailable: 1,
				},
			},
			Lists: map[string]*pb.ListSelector{
				"rooms": {
					MinAvailable: 1,
				},
			},
		}},
		Counters: map[string]*pb.CounterAction{
			"players": {
				Action: wrapperspb.String(agonesv1.GameServerPriorityIncrement),
				Amount: wrapperspb.Int64(1),
			},
		},
		Lists: map[string]*pb.ListAction{
			"rooms": {
				AddValues:    []string{"1"},
				DeleteValues: []string{"three", "one"},
			},
		},
	}
	err = wait.PollUntilContextTimeout(context.Background(), 2*time.Second, 5*time.Minute, true, func(ctx context.Context) (bool, error) {
		tlsCfg, err := helper.GetTLSConfig(ctx, allocatorClientSecretNamespace, allocatorClientSecretName, tlsCA, framework)
		require.NoError(t, err)
		client := &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: tlsCfg,
			},
		}
		jsonRes, err := protojson.Marshal(request)
		require.NoError(t, err)
		req, err := http.NewRequest(http.MethodPost, "https://"+requestURL+"/gameserverallocation", bytes.NewBuffer(jsonRes))
		require.NoError(t, err)
		resp, err := client.Do(req)
		if err != nil {
			return false, nil
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return false, nil
		}
		defer resp.Body.Close() //nolint:errcheck
		if resp.StatusCode != http.StatusOK {
			return false, nil
		}
		var response pb.AllocationResponse
		err = protojson.Unmarshal(body, &response)
		if err != nil {
			return false, nil
		}
		assert.Contains(t, response.GetCounters(), "players")
		assert.Equal(t, int64(10), response.GetCounters()["players"].GetCapacity().GetValue())
		assert.Equal(t, int64(1), response.GetCounters()["players"].GetCount().GetValue())
		assert.Contains(t, response.GetLists(), "rooms")
		assert.Equal(t, int64(10), response.GetLists()["rooms"].GetCapacity().GetValue())
		assert.Contains(t, response.GetLists()["rooms"].GetValues(), request.GetLists()["rooms"].GetAddValues()[0])
		assert.NotContains(t, response.GetLists()["rooms"].GetValues(), request.GetLists()["rooms"].GetDeleteValues()[0])
		assert.NotContains(t, response.GetLists()["rooms"].GetValues(), request.GetLists()["rooms"].GetDeleteValues()[1])
		return true, nil
	})
	require.NoError(t, err)
}

func TestRestAllocatorWithSelectors(t *testing.T) {
	ctx := context.Background()

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	flt, err := helper.CreateFleet(ctx, framework.Namespace, framework)
	require.NoError(t, err)
	defer framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck
	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))

	request := &pb.AllocationRequest{
		Namespace:           framework.Namespace,
		GameServerSelectors: []*pb.GameServerSelector{{MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name}}},
		Scheduling:          pb.AllocationRequest_Packed,
		Metadata:            &pb.MetaPatch{Labels: map[string]string{"gslabel": "allocatedbytest", "blue-frog.fred_thing": "test.dog_fred-blue"}},
	}
	tlsCfg, err := helper.GetTLSConfig(ctx, allocatorClientSecretNamespace, allocatorClientSecretName, tlsCA, framework)
	require.NoError(t, err)
	client := &http.Client{
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
		},
	}
	jsonRes, err := json.Marshal(request)
	require.NoError(t, err)
	req, err := http.NewRequest(http.MethodPost, "https://"+requestURL+"/gameserverallocation", bytes.NewBuffer(jsonRes))
	require.NoError(t, err, "failed to create rest request")

	// wait for the allocation system to come online
	var response pb.AllocationResponse
	err = wait.PollUntilContextTimeout(context.Background(), 2*time.Second, 5*time.Minute, true, func(_ context.Context) (bool, error) {
		resp, err := client.Do(req)
		if err != nil {
			logrus.WithError(err).Info("failed Allocate rest request")
			return false, nil
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			logrus.WithError(err).Info("failed to read Allocate response body")
			return false, nil
		}
		defer resp.Body.Close() //nolint:errcheck
		err = json.Unmarshal(body, &response)
		if err != nil {
			logrus.WithError(err).Info("failed to unmarshal Allocate response")
			return false, nil
		}
		helper.ValidateAllocatorResponse(t, &response)
		return true, nil
	})
	require.NoError(t, err)

	gs, err := framework.AgonesClient.AgonesV1().GameServers(framework.Namespace).Get(ctx, response.GetGameServerName(), metav1.GetOptions{})
	require.NoError(t, err)
	assert.Equal(t, agonesv1.GameServerStateAllocated, gs.Status.State)
	assert.Equal(t, "allocatedbytest", gs.ObjectMeta.Labels["gslabel"])
	assert.Equal(t, "test.dog_fred-blue", gs.ObjectMeta.Labels["blue-frog.fred_thing"])
}

// Tests multi-cluster allocation by reusing the same cluster but across namespace.
// Multi-cluster is represented as two namespaces A and B in the same cluster.
// Namespace A received the allocation request, but because namespace B has the highest priority, A will forward the request to B.
func TestAllocatorCrossNamespace(t *testing.T) {
	ctx := context.Background()

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	// Create namespaces A and B
	namespaceA := framework.Namespace // let's reuse an existing one
	helper.CopyDefaultAllocatorClientSecret(ctx, t, namespaceA, framework)

	namespaceB := fmt.Sprintf("allocator-b-%s", uuid.NewUUID())
	err := framework.CreateNamespace(namespaceB)
	require.NoError(t, err)
	defer func() {
		if derr := framework.DeleteNamespace(namespaceB); derr != nil {
			t.Error(derr)
		}
	}()

	policyName := fmt.Sprintf("a-to-b-%s", uuid.NewUUID())
	p := &multiclusterv1.GameServerAllocationPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name:      policyName,
			Namespace: namespaceA,
		},
		Spec: multiclusterv1.GameServerAllocationPolicySpec{
			Priority: 1,
			Weight:   1,
			ConnectionInfo: multiclusterv1.ClusterConnectionInfo{
				SecretName:          allocatorClientSecretName,
				Namespace:           namespaceB,
				AllocationEndpoints: []string{ip},
				ServerCA:            tlsCA,
			},
		},
	}
	helper.CreateAllocationPolicy(ctx, t, framework, p)

	// Create a fleet in namespace B. Allocation should not happen in A according to policy
	flt, err := helper.CreateFleet(ctx, namespaceB, framework)
	require.NoError(t, err)
	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))
	defer framework.AgonesClient.AgonesV1().Fleets(namespaceB).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck

	request := &pb.AllocationRequest{
		Namespace: namespaceA,
		// Enable multi-cluster setting
		MultiClusterSetting: &pb.MultiClusterSetting{Enabled: true},
		GameServerSelectors: []*pb.GameServerSelector{{MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name}}},
	}

	// wait for the allocation system to come online
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		// create the grpc client each time, as we may end up looking at an old cert
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		dialOpts, err := helper.CreateRemoteClusterDialOptions(ctx, namespaceA, allocatorClientSecretName, tlsCA, framework)
		require.NoError(c, err)

		conn, err := grpc.NewClient(requestURL, dialOpts...)
		require.NoError(c, err, "failing grpc.NewClient")
		defer conn.Close() //nolint:errcheck

		grpcClient := pb.NewAllocationServiceClient(conn)
		response, err := grpcClient.Allocate(ctx, request)
		require.NoError(c, err, "failing Allocate request")
		helper.ValidateAllocatorResponse(t, response)
	}, 5*time.Minute, 2*time.Second)
}

func TestAllocatorWithWasm(t *testing.T) {
	if !runtime.FeatureEnabled(runtime.FeatureWasmAllocation) {
		t.SkipNow()
	}
	ctx := context.Background()
	listName := "freeSessions"
	sessions := []string{"session-1", "session-2", "session-3"}

	ip, port := helper.GetAllocatorEndpoint(ctx, t, framework)
	requestURL := fmt.Sprintf(allocatorReqURLFmt, ip, port)
	tlsCA := helper.RefreshAllocatorTLSCerts(ctx, t, ip, framework)

	server := createWasmServer(ctx, t, filepath.Join("..", "..", "examples", "allocation-wasm", "plugin.wasm"))

	flt, err := helper.CreateFleetWithOpts(ctx, framework.Namespace, framework, func(f *agonesv1.Fleet) {
		f.Spec.Template.Spec.Lists = map[string]agonesv1.ListStatus{
			listName: {Values: sessions, Capacity: int64(len(sessions))},
		}
	})
	require.NoError(t, err)
	defer framework.AgonesClient.AgonesV1().Fleets(framework.Namespace).Delete(ctx, flt.Name, metav1.DeleteOptions{}) //nolint:errcheck
	framework.AssertFleetCondition(t, flt, e2e.FleetReadyCount(flt.Spec.Replicas))

	request := &pb.AllocationRequest{
		Namespace: framework.Namespace,
		GameServerSelectors: []*pb.GameServerSelector{{
			MatchLabels: map[string]string{agonesv1.FleetNameLabel: flt.ObjectMeta.Name},
		}},
		Wasm: &pb.WasmPolicy{
			Config: map[string]string{"list": listName},
			From: &pb.WasmFrom{Url: &pb.URLConfiguration{
				Service: &pb.URLConfiguration_ServiceReference{
					Namespace: server.service.ObjectMeta.Namespace,
					Name:      server.service.ObjectMeta.Name,
					Path:      wrapperspb.String(server.path),
					Port:      wrapperspb.Int32(server.port),
				},
			}},
			Hash: server.hash,
		},
	}

	require.EventuallyWithT(t, func(c *assert.CollectT) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		dialOpts, err := helper.CreateRemoteClusterDialOptions(ctx, allocatorClientSecretNamespace, allocatorClientSecretName, tlsCA, framework)
		require.NoError(c, err)

		conn, err := grpc.NewClient(requestURL, dialOpts...)
		require.NoError(c, err, "failing grpc.NewClient")
		defer conn.Close() //nolint:errcheck

		grpcClient := pb.NewAllocationServiceClient(conn)
		response, err := grpcClient.Allocate(ctx, request)
		require.NoError(c, err, "failing Allocate request")
		helper.ValidateAllocatorResponse(t, response)
		// the session that the plugin allocated is returned, and it is no longer in the list.
		session := response.GetMetadata().GetAnnotations()["session"]
		require.Contains(c, sessions, session)
		require.NotContains(c, response.GetLists()[listName].GetValues(), session)
		require.Len(c, response.GetLists()[listName].GetValues(), len(sessions)-1)
	}, 5*time.Minute, 2*time.Second)
}
