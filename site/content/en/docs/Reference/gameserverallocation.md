---
title: "GameServerAllocation Specification"
linkTitle: "GameServerAllocation"
date: 2019-07-07T03:58:52Z
description: "A `GameServerAllocation` is used to atomically allocate a GameServer out of a set of GameServers.
              This could be a single Fleet, multiple Fleets, or a self managed group of GameServers."
weight: 30
---


Allocation is the process of selecting the optimal `GameServer` that matches the filters defined in the `GameServerAllocation` specification below, and returning its details.

A successful Alloction moves the `GameServer` to the `Allocated` state, which indicates that it is currently active, likely with players on it, and should not be removed until SDK.Shutdown() is called, or it is explicitly manually deleted.

A full `GameServerAllocation` specification is available below and in the
{{< ghlink href="/examples/gameserverallocation.yaml" >}}example folder{{< /ghlink >}} for reference:


{{< tabpane persist="header" >}}
  {{< tab header="selectors" lang="yaml" >}}
apiVersion: "allocation.agones.dev/v1"
kind: GameServerAllocation
spec:
  # GameServer selector from which to choose GameServers from.
  # Defaults to all GameServers.
  # matchLabels, matchExpressions and gameServerState can be used for filtering.
  # See: https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/ for more details on label selectors.
  # An ordered list of GameServer label selectors.
  # If the first selector is not matched, the selection attempts the second selector, and so on.
  # This is useful for things like smoke testing of new game servers.
  selectors:
    - matchLabels:
        agones.dev/fleet: green-fleet
    - matchLabels:
        agones.dev/fleet: blue-fleet
    - matchLabels:
        game: my-game
      matchExpressions:
        - {key: tier, operator: In, values: [cache]}
      # Specifies which State is the filter to be used when attempting to retrieve a GameServer
      # via Allocation. Defaults to "Ready". The only other option is "Allocated", which can be used in conjunction with
      # label/annotation selectors to retrieve an already Allocated GameServer.
      gameServerState: Ready
      # [Stage:Beta]
      # [FeatureFlag:CountsAndLists]
      counters: # selector for counter current values of a GameServer count
        rooms:
          minCount: 1 # minimum value. Defaults to 0.
          maxCount: 5 # maximum value. Defaults to max(int64)
          minAvailable: 1 # minimum available (current capacity - current count). Defaults to 0.
          maxAvailable: 10 # maximum available (current capacity - current count) Defaults to max(int64)
      lists:
        players:
          containsValue: "x6k8z" # only match GameServers who has this value in the list. Defaults to "", which is all.
          minAvailable: 1 # minimum available (current capacity - current count). Defaults to 0.
          maxAvailable: 10 # maximum available (current capacity - current count) Defaults to 0, which translates to max(int64)
  # defines how GameServers are organised across the cluster.
  # Options include:
  # "Packed" (default) is aimed at dynamic Kubernetes clusters, such as cloud providers, wherein we want to bin pack
  # resources
  # "Distributed" is aimed at static Kubernetes clusters, wherein we want to distribute resources across the entire
  # cluster
  scheduling: Packed
  # Optional custom metadata that is added to the game server at allocation
  # You can use this to tell the server necessary session data
  metadata:
    labels:
      mode: deathmatch
    annotations:
      map:  garden22
  # [Stage: Beta]
  # [FeatureFlag:CountsAndLists]
  # `Priorities` configuration alters the order in which `GameServers` are searched for matches to the configured `selectors`.
  #
  # Priority of sorting is in descending importance. I.e. The position 0 `priority` entry is checked first.
  #
  # For `Packed` strategy sorting, this priority list will be the tie-breaker within the least utilised infrastructure, to ensure optimal
  # infrastructure usage while also allowing some custom prioritisation of `GameServers`.
  #
  # For `Distributed` strategy sorting, the entire selection of `GameServers` will be sorted by this priority list to provide the
  # order that `GameServers` will be allocated by.
  # Optional.
  priorities:
  - type: Counter  # Whether a Counter or a List.
    key: rooms  # The name of the Counter or List.
    order: Ascending  # "Ascending" lists smaller available capacity first.
  # [Stage: Beta]
  # [FeatureFlag:CountsAndLists]
  # Counter actions to perform during allocation. Optional.
  counters:
    rooms:
      action: Increment # Either "Increment" or "Decrement" the Counter’s Count.
      amount: 1 # Amount is the amount to increment or decrement the Count. Must be a positive integer.
      capacity: 5 # Amount to update the maximum capacity of the Counter to this number. Min 0, Max int64.
  # List actions to perform during allocation. Optional.
  lists:
    players:
      addValues: # appends values to a List’s Values array. Any duplicate values will be ignored
        - x7un
        - 8inz
      capacity: 40 # Updates the maximum capacity of the Counter to this number. Min 0, Max 1000.
      deleteValues: # removes values from a List's Values array. Any nonexistant values are ignored.
        - alice
        - bob
  # [Stage:Alpha]
  # [FeatureFlag:WasmAllocation]
  # Wasm plugin to run against the selected GameServer as part of allocation. Optional.
  # The plugin function is passed the GameServer as JSON, and returns the GameServer as JSON with
  # any changes that should be applied as part of the allocation.
  wasm:
    # The exported function to call in the wasm module, defaults to 'allocate'
    function: 'allocate'
    # Config values to pass to the wasm program
    config:
      list: freeSessions
    from:
      url:
        # use a service, or direct URL
        url: "https://example.com/plugin.wasm"
    # Optional sha256 hash of the wasm module, to verify its integrity (recommended)
    hash: ""
  {{< /tab >}}
  {{< tab header="required & preferred (deprecated)" lang="yaml" >}}
apiVersion: "allocation.agones.dev/v1"
kind: GameServerAllocation
spec:
  # Deprecated, use field selectors instead.
  # GameServer selector from which to choose GameServers from.
  # Defaults to all GameServers.
  # matchLabels, matchExpressions and gameServerState can be used for filtering.
  # See: https://kubernetes.io/docs/concepts/overview/working-with-objects/labels/ for more details on label selectors.
  # Deprecated, use field selectors instead.
  required:
    matchLabels:
      game: my-game
    matchExpressions:
      - {key: tier, operator: In, values: [cache]}
    # Specifies which State is the filter to be used when attempting to retrieve a GameServer
    # via Allocation. Defaults to "Ready". The only other option is "Allocated", which can be used in conjunction with
    # label/annotation selectors to retrieve an already Allocated GameServer.
    gameServerState: Ready
  # Deprecated, use field selectors instead.
  # An ordered list of preferred GameServer label selectors
  # that are optional to be fulfilled, but will be searched before the `required` selector.
  # If the first selector is not matched, the selection attempts the second selector, and so on.
  # If any of the preferred selectors are matched, the required selector is not considered.
  # This is useful for things like smoke testing of new game servers.
  # This also support matchExpressions and gameServerState.
  preferred:
    - matchLabels:
        agones.dev/fleet: green-fleet
    - matchLabels:
        agones.dev/fleet: blue-fleet
  # defines how GameServers are organised across the cluster.
  # Options include:
  # "Packed" (default) is aimed at dynamic Kubernetes clusters, such as cloud providers, wherein we want to bin pack
  # resources
  # "Distributed" is aimed at static Kubernetes clusters, wherein we want to distribute resources across the entire
  # cluster
  scheduling: Packed
  # Optional custom metadata that is added to the game server at allocation
  # You can use this to tell the server necessary session data
  metadata:
    labels:
      mode: deathmatch
    annotations:
      map:  garden22
  {{< /tab >}}
{{< /tabpane >}}

The `spec` field is the actual `GameServerAllocation` specification, and it is composed as follows:

- Deprecated, use `selectors` instead. If `selectors` is set, this field will be ignored.
  `required` is a [GameServerSelector][gameserverselector]
  (matchLabels. matchExpressions and gameServerState) from which to choose GameServers from.
- Deprecated, use `selectors` instead. If `selectors` is set, this field will be ignored.
  `preferred` is an ordered list of preferred [GameServerSelector][gameserverselector]
  that are _optional_ to be fulfilled, but will be searched before the `required` selector.
  If the first selector is not matched, the selection attempts the second selector, and so on.
  If any of the `preferred` selectors are matched, the `required` selector is not considered.
  This is useful for things like smoke testing of new game servers.
- `selectors` is an ordered list of [GameServerSelector][gameserverselector].
  If the first selector is not matched, the selection attempts the second selector, and so on.
  This is useful for things like smoke testing of new game servers.
- `matchLabels` is a map of {key,value} pairs. A single {key,value} in the matchLabels map is equivalent to an element
  of matchExpressions, whose key field is "key", the operator is "In", and the values array contains only "value".
  The requirements are ANDed. Optional.
- `matchExpressions` is a list of label selector requirements. The requirements are ANDed. Optional.
- `gameServerState` GameServerState specifies which State is the filter to be used when attempting to retrieve a
  GameServer via Allocation. Defaults to "Ready". The only other option is "Allocated", which can be used in
  conjunction with label/annotation selectors to retrieve an already Allocated GameServer.
- `counters` (Beta, "CountsAndLists" feature flag) enables filtering based on game server Counter status, such as
  the minimum and maximum number of active rooms. This helps in selecting game servers based on their current activity
  or capacity. Optional.
- `lists` (Beta, "CountsAndLists" feature flag) enables filtering based on game server List status, such as allowing
    for inclusion or exclusion of specific players. Optional.
- `scheduling` defines how GameServers are organised across the cluster, in this case specifically when allocating
  `GameServers` for usage.
  "Packed" (default) is aimed at dynamic Kubernetes clusters, such as cloud providers, wherein we want to bin pack
  resources. "Distributed" is aimed at static Kubernetes clusters, wherein we want to distribute resources across the entire
  cluster. See [Scheduling and Autoscaling]({{< ref "/docs/Advanced/scheduling-and-autoscaling.md" >}}) for more details.
- `metadata` is an optional list of custom labels and/or annotations that will be used to patch
  the game server's metadata in the moment of allocation. This can be used to tell the server necessary session data
- `priorities` (Beta, requires `CountsAndLists` feature flag) alters the priority by which game `GameServers` are allocated by available capacity.
- `counters` (Beta, "CountsAndLists" feature flag) Counter actions to perform during allocation.
- `lists` (Beta, "CountsAndLists" feature flag) List actions to perform during allocation.
- `wasm` (Alpha, "WasmAllocation" feature flag) Wasm action to run against the selected `GameServer` as part of
  allocation. See [Wasm Actions](#wasm-actions) below for more details. Optional.

Once created the `GameServerAllocation` will have a `status` field consisting of the following:

- `State` is the current state of a GameServerAllocation, e.g. `Allocated`, or `UnAllocated`
- `GameServerName` is the name of the game server attached to this allocation, once the `state` is `Allocated`
- `Ports` is a list of the ports that the game server makes available. See [the GameServer Reference]({{< ref "/docs/Reference/gameserver.md" >}}) for more details.
- `Address` is the primary network address where the game server can be reached.
- `Addresses` is an array of all network addresses where the game server can be reached. It is a copy of the [`Node.Status.addresses`][addresses] field for the node the `GameServer` is scheduled on.
- `NodeName` is the name of the node that the gameserver is running on.
- `Source` is "local" unless this allocation is from a remote cluster, in which case `Source` is the endpoint of the remote agones-allocator. See [Multi-cluster Allocation]({{< ref "/docs/Advanced/multi-cluster-allocation.md" >}}) for more details.
- `Metadata` conststs of:
  - `Labels` containing the labels of the game server at allocation time.
  - `Annotations` containing the annotations of the underlying game server at allocation time.
- `Counters` (Beta, "CountsAndLists" feature flag) is a map of [CounterStatus][counterstatus] of the game server at allocation time.
- `Lists` (Beta, "CountsAndLists" feature flag) is a map of [ListStatus][liststatus] of the game server at allocation time.

{{% alert title="Info" color="info" %}}

For performance reasons, the query cache for a `GameServerAllocation` is _eventually consistent_.

Usually, the cache is populated practically immediately on `GameServer` change, but under high load of the Kubernetes
control plane, it may take some time for updates to `GameServer` selectable features to be populated into the cache
(although this doesn't affect the atomicity of the Allocation operation).

{{% /alert %}}

## Actions

A `GameServerAllocation` can change the `GameServer` that it allocates with actions, which are applied in this order:
`metadata`, `counters`, `lists`, and then `wasm`. All of the changes are made in the same update that allocates the
`GameServer`.

### Wasm Actions

{{< alpha title="Wasm Allocation" gate="WasmAllocation" >}}

A Wasm action runs custom logic against the `GameServer` that has been selected for allocation, as part of
the same update that allocates it. For example, a `GameServer` that hosts multiple game sessions can use a Wasm action
to choose which of its sessions to allocate, and to tell the caller which one it chose.

Agones uses the [Extism](https://extism.org/) WebAssembly plugin framework to load and execute Wasm modules. Wasm
modules are sandboxed, with no network or file system access, and can be written in any language that compiles to
WebAssembly and has an
[Extism PDK](https://extism.org/docs/concepts/pdk), such as Go, Rust, or C++.

For a step-by-step walkthrough, see
[Quickstart: Allocate a Game Server with a Wasm Action]({{< relref "../Getting Started/create-wasm-allocation.md" >}}).

#### Wasm Configuration

The Wasm module is loaded from either a `url`, or a `service` in the cluster, and runs within the Agones allocation
process:

- `function` is the exported function to call in the Wasm module. Defaults to `allocate`.
- `config` is a map of config values that are passed to the Wasm module. Optional.
- `from.url` is where the Wasm module is loaded from, and is one of:
  - `url`: a URL to download the Wasm module from, such as `https://example.com/plugin.wasm`.
  - `service`: a Kubernetes Service in the cluster that serves the Wasm module, with its `namespace`, `name`, and
    optional `path` and `port`.

  Either can be used with an optional `caBundle`, a PEM encoded CA bundle used to validate the server's TLS
  certificate.
- `hash` is the sha256 hash of the Wasm module, used to verify its integrity. Optional, but recommended.

```yaml
wasm:
  function: allocate
  config:
    list: freeSessions
  from:
    url:
      service:
        namespace: default
        name: wasm-server
        path: /plugin.wasm
        port: 80
  hash: 'a1b2c3d4e5f6...'  # sha256 hash of the Wasm module
```

#### Wasm Function Specification

The function is passed the selected `GameServer` as JSON, after the `metadata`, `counters` and `lists` changes in the
`GameServerAllocation` have been applied to it, and must return the `GameServer` as JSON with any further changes it
wants to make. The returned `GameServer` is what is saved, so the function should return the whole `GameServer` that
it was passed, and not only the fields it changed. The `config` values are available to the function through the
Extism PDK's config functions, such as `pdk.GetConfig()` in Go.

The function must return `0` to succeed. Any other return code, or an error set through the Extism PDK, fails the
allocation.

There are some limits to what the function can change:

- The `GameServer` is always `Allocated`. Any change to its state is ignored.
- The `name`, `namespace`, `uid`, `resourceVersion`, `generation` and creation and deletion details of the `GameServer`
  cannot be changed, so it is always the same `GameServer` that was selected for allocation.

If the Wasm module cannot be loaded, its hash does not match, the function fails, or it does not return a valid
`GameServer`, then the allocation fails with an error, and the `GameServer` is not changed. A Wasm action error fails
the allocation straight away: it is not retried on another `GameServer`.

A Wasm module has 15 seconds to download, and each call to the function has 5 seconds to complete, after which it is
stopped and the allocation fails.

Since the allocation and the changes from the Wasm action are applied to the `GameServer` in a single update, they happen
together or not at all. Any information the caller needs from the Wasm action, such as which session was allocated, can be
stored in the `GameServer` labels or annotations, as these are returned in the `GameServerAllocation` `status`.

Wasm modules are cached in memory once they have been loaded, so they are not loaded again for each allocation. The
cache holds the modules for up to `agones.allocator.wasmCacheSize` (default `10`) different `from` and `hash`
combinations. To roll out a new version of a Wasm module, change its `url` or `hash`, as a module that is replaced at
the same location without a `hash` is not loaded again until it is removed from the cache, or Agones restarts.

See the {{< ghlink href="examples/allocation-wasm/" >}}allocation-wasm example{{< /ghlink >}} for a Wasm module, written in
Go, that allocates a single session on a multi-session `GameServer`.

#### Allocator Service

A Wasm action can also be used when allocating through the
[Allocator Service]({{< relref "../Advanced/allocator-service.md" >}}), with the `wasm` field of the allocation
request. It has the same fields as the `GameServerAllocation`. For example, with REST:

```json
{
  "namespace": "default",
  "gameServerSelectors": [{"matchLabels": {"agones.dev/fleet": "simple-game-server"}}],
  "wasm": {
    "function": "allocate",
    "config": {"list": "freeSessions"},
    "from": {"url": {"url": "https://example.com/plugin.wasm"}}
  }
}
```

#### Security Considerations

When the `WasmAllocation` feature gate is enabled, anyone who can allocate a `GameServer` can choose which Wasm module
is run, and where it is downloaded from:

- The Wasm module is downloaded by Agones from inside the cluster, from any URL or Service in the allocation.
- The Wasm module runs within the Agones allocation process. It is sandboxed, and is stopped after 5 seconds, but has no
  other limits on the memory and CPU it uses.
- Allocations that use many different Wasm modules can push the modules in use by other allocations out of the cache.

Only give access to allocation to trusted services, through
[RBAC](https://kubernetes.io/docs/reference/access-authn-authz/rbac/) on `gameserverallocations` for `GameServerAllocation`, and the
client certificates of the [Allocator Service]({{< relref "../Advanced/allocator-service.md" >}}). Use a `hash` to make
sure the Wasm module that runs is the one you expect.

## Allocation Batching

To provide high throughput for allocation requests, Agones batches allocations together. This allows Agones to perform multiple allocations without having to wait for each one to be committed to the Kubernetes API server before starting the next one.

The batching process works as follows:

1. When an allocation request is received, it is added to a pending queue.
2. The allocator waits for a short period (`500ms` by default) to allow more requests to arrive and be processed as a batch.
3. The allocator then processes the batch of requests by selecting available `GameServers` from its local cache.
4. Each selected `GameServer` is immediately removed from the local cache to ensure it is not allocated multiple times within the same batch.
5. The actual update to the `GameServer` status in the Kubernetes API is performed concurrently by a pool of workers.

### Configuration

You can configure the batching behavior using the following Helm configuration options:

- `agones.controller.allocationBatchWaitTime`: The wait time between each allocation batch when performing allocations in controller mode (default `500ms`).
- `agones.allocator.allocationBatchWaitTime`: The wait time between each allocation batch when performing allocations via the [Allocator Service]({{< ref "/docs/Advanced/allocator-service.md" >}}) (default `500ms`).

### Trade-offs

- Higher `allocationBatchWaitTime`:
  - **Pros**: Potentially higher throughput under very high load, as more requests are processed in a single batch, reducing the frequency of cache refreshes.
  - **Cons**: Increases the minimum latency for each allocation request, as it will always wait for at least this period before being processed.
- Lower `allocationBatchWaitTime`:
  - **Pros**: Lower latency for allocation requests.
  - **Cons**: Higher CPU usage for the Agones controller/allocator due to more frequent batch processing loops and cache refreshes under load.

While Agones will do a small series of retries when an allocatable `GameServer` is not available in its cache,
depending on your game requirements, it may be worth implementing your own more extend retry mechanism for
Allocation requests for high load scenarios.

Each `GameServerAllocation` will allocate from a single [namespace][namespace]. The namespace can be specified outside of
the spec, either with the `--namespace` flag when using the command line / `kubectl` or
[in the url]({{% ref "/docs/Guides/access-api.md#allocate-a-gameserver-from-a-fleet-named-simple-game-server-with-gameserverallocation"  %}})
when using an API call. If not specified when using the command line, the [namespace][namespace] will be automatically set to `default`.

## Next Steps:

- Check out the [Allocator Service]({{< ref "/docs/Advanced/allocator-service.md" >}}) as a richer alternative to `GameServerAllocation`.

[gameserverselector]: {{% ref "/docs/Reference/agones_crd_api_reference.html#allocation.agones.dev/v1.GameServerSelector"  %}}
[namespace]: https://kubernetes.io/docs/concepts/overview/working-with-objects/namespaces
[addresses]: {{% k8s-api-version href="#nodeaddress-v1-core" %}}
[counterstatus]: {{% ref "/docs/Reference/agones_crd_api_reference.html#agones.dev/v1.CounterStatus" %}}
[liststatus]: {{% ref "/docs/Reference/agones_crd_api_reference.html#agones.dev/v1.ListStatus" %}}
