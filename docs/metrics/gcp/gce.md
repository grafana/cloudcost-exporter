# GCE Compute Metrics

| Metric name                                          | Metric type | Description                                                                                                                | Labels                                                                                                                                                                                                                                                                                                        |
|-------------------------------------------------------|-------------|-----------------------------------------------------------------------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| cloudcost_exporter_gcp_gce_populate_errors_total       | Counter     | Total errors during background store population. | `store`=&lt;nodes\|machine_types&gt; <br/> `project`=&lt;GCP project&gt; <br/> `operation`=&lt;list_instances\|get_machine_type&gt; |
| cloudcost_gcp_gce_instance_cpu_usd_per_core_hour       | Gauge       | The CPU cost of a standalone GCE Instance in USD/(core*h)                                                                   | `instance`=&lt;name of the compute instance&gt; <br/> `region`=&lt;GCP region code&gt; <br/> `family`=&lt;broader compute family (n1, n2, c3 ...)&gt; <br/> `machine_type`=&lt;specific machine type, e.g.: n2-standard-2&gt; <br/> `project`=&lt;GCP project, where the instance is provisioned&gt; <br/> `price_tier`=&lt;spot\|ondemand&gt; |
| cloudcost_gcp_gce_instance_memory_usd_per_gib_hour     | Gauge       | The memory cost of a standalone GCE Instance in USD/(GiB*h)                                                                 | Same labels as above.                                                                                                                                                                                                                                                                                          |
| cloudcost_gcp_gce_instance_total_usd_per_hour          | Gauge       | The compute cost (cpu and memory) of a standalone GCE Instance in USD/h: the sum of whichever of the cpu/memory metrics are currently billed. Excludes GPUs, disks, local SSD, licences, and sole tenancy. Absent for an instance whose machine type spec hasn't resolved yet. | Same labels as above.                                                                                                                                                                                                                                                                                          |

## What counts as a GCE instance here

This collector only emits metrics for Compute Engine instances that are **not** part of a GKE cluster (no `goog-k8s-cluster-name` label). "Standalone" here means that, not that the instance was necessarily created by hand: a VM provisioned by a managed service like Dataproc, Workbench, or Batch still counts as standalone and is included, as long as it lacks the GKE label. GKE-managed nodes are priced exclusively by the `gcp_gke_*` metrics documented in [gke.md](./gke.md). This split means a node's cost is never counted twice: running both `GKE` and `GCE` for the same project is safe, each instance shows up in exactly one collector's output.

## Instance Lifecycle State and Billing

Metrics are gated by the instance's Compute Engine status, per the [instance lifecycle](https://docs.cloud.google.com/compute/docs/instances/instance-lifecycle) billing table:

| Status | cpu metric | memory metric | total metric |
|---|---|---|---|
| `RUNNING` | emitted | emitted | cpu + memory |
| everything else (`PENDING`, `PROVISIONING`, `STAGING`, `STOPPING`, `STOPPED`, `SUSPENDING`, `SUSPENDED`, `TERMINATED`, `REPAIRING`, `DEPROVISIONING`) | not emitted | not emitted | not emitted, instance skipped entirely |

`SUSPENDING`/`SUSPENDED` bill the storage cost of the preserved memory snapshot, but that's treated as unbilled here since there's no snapshot-storage SKU lookup. `DEPROVISIONING` is a short lived teardown state and is also treated as unbilled. Neither is worth the added complexity for states this rare and transient; revisit if real usage shows up.

## Collection model

Instance inventory and pricing are collected by background goroutines and cached in memory, the same architecture as the GKE collector. Each scrape reads from those caches, so scrape duration doesn't depend on GCP API latency.

- **Node inventory** refreshes every 5 minutes (one `Instances.AggregatedList` call per project). This is a separate, independent store from any concurrently running `GKE` collector's own node store, so enabling both `GKE` and `GCE` for the same project duplicates these API calls. That's a known, accepted tradeoff, not a bug: it mirrors the existing duplication between GKE's own node and disk stores.
- **Machine type specs** (vCPU count, memory) needed for the total cost metric are resolved per `(project, zone, machine_type)` via `Compute.MachineTypes.Get`, cached indefinitely since a machine type's spec never changes for a given zone. The cache warms on the same 5-minute cadence as node inventory. A lookup failure (transient API error, or a key not yet warmed) only suppresses `instance_total_usd_per_hour` for that instance; the cpu/memory rate metrics don't depend on it and are unaffected. A key that fails isn't retried again for an hour, so a persistently failing machine type doesn't get re-fetched and re-logged on every 5-minute warm.
- **Pricing** refreshes on its own interval via the Cloud Billing Catalog API, same source as GKE's.

Projects are queried in parallel by the node store, and machine type lookups run per zone, both capped at 10 concurrent in-flight calls by default. Override with the `--gcp.gce.zone-concurrency` flag; the value applies to both the node store and the machine-type cache warm.

### Staleness and partial-failure behaviour

- Instance metrics may be up to 5 minutes stale.
- The first scrape after startup emits no metrics until the node store completes its initial populate. The collector logs `node store not yet populated, skipping instance metrics` and continues.
- If the aggregated list call fails for a project, that project's existing node cache is preserved.
- If the API reports a zone as unreachable, the cache entry for that zone is left untouched while the other zones of the project are refreshed; a subsequent populate that can read the zone refreshes it. Failures are logged and counted in `cloudcost_exporter_gcp_gce_populate_errors_total`.
- An instance on a machine type with no matching SKU in the pricing map (an unpriced or unrecognized machine type) is skipped entirely, no metrics are emitted for it, and the error is logged.
- An instance whose status isn't currently billed (see Instance Lifecycle State and Billing above) is skipped entirely for that scrape; it reappears once its status moves back to a billed one.
- A machine type that fails to resolve isn't retried again for an hour, so a persistent failure doesn't get re-fetched and re-logged on every 5-minute warm.
- `Collect` returns an error only for the scrape where the node store's populate-error count grew since the previous scrape, so `up`/`collector_error` fires once per incident rather than staying latched. Machine-type lookup failures don't count toward this: they're an expected, per-instance gap already handled above, not a listing outage. The running total is always available in `cloudcost_exporter_gcp_gce_populate_errors_total`.
