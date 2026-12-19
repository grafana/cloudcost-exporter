package gke

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	billingv1 "cloud.google.com/go/billing/apiv1"
	"cloud.google.com/go/billing/apiv1/billingpb"
	"github.com/grafana/cloudcost-exporter/pkg/google/client"
	"github.com/grafana/cloudcost-exporter/pkg/google/storeutil"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	computev1 "google.golang.org/api/compute/v1"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/grafana/cloudcost-exporter/pkg/utils"
)

var logger = slog.New(slog.NewTextHandler(os.Stdout, nil))

func TestCollector_Collect(t *testing.T) {
	tests := map[string]struct {
		config          *Config
		testServer      *httptest.Server
		expectedMetrics []*utils.MetricResult
	}{
		"Handle http error": {
			config: &Config{
				Projects: "testing",
			},
			testServer: httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			})),
			expectedMetrics: []*utils.MetricResult{},
		},
		"Parse our regular response": {
			config: &Config{
				Projects: "testing,testing-1",
			},
			expectedMetrics: []*utils.MetricResult{

				{
					FqName: "cloudcost_gcp_gke_instance_cpu_usd_per_core_hour",
					Labels: map[string]string{
						"family":       "n1",
						"instance":     "test-n1",
						"machine_type": "n1-slim",
						"price_tier":   "ondemand",
						"project":      "testing",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_memory_usd_per_gib_hour",
					Labels: map[string]string{
						"family":       "n1",
						"instance":     "test-n1",
						"machine_type": "n1-slim",
						"price_tier":   "ondemand",
						"project":      "testing",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_cpu_usd_per_core_hour",
					Labels: map[string]string{
						"family":       "n2",
						"instance":     "test-n2",
						"machine_type": "n2-slim",
						"price_tier":   "ondemand",
						"project":      "testing",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_memory_usd_per_gib_hour",
					Labels: map[string]string{
						"family":       "n2",
						"instance":     "test-n2",
						"machine_type": "n2-slim",
						"price_tier":   "ondemand",
						"project":      "testing",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_cpu_usd_per_core_hour",
					Labels: map[string]string{
						"family":       "n1",
						"instance":     "test-n1-spot",
						"machine_type": "n1-slim",
						"price_tier":   "spot",
						"project":      "testing",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_memory_usd_per_gib_hour",
					Labels: map[string]string{
						"family":       "n1",
						"instance":     "test-n1-spot",
						"machine_type": "n1-slim",
						"price_tier":   "spot",
						"project":      "testing",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_cpu_usd_per_core_hour",
					Labels: map[string]string{
						"family":       "n2",
						"instance":     "test-n2-us-east1",
						"machine_type": "n2-slim",
						"price_tier":   "ondemand",
						"project":      "testing",
						"region":       "us-east1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_memory_usd_per_gib_hour",
					Labels: map[string]string{
						"family":       "n2",
						"instance":     "test-n2-us-east1",
						"machine_type": "n2-slim",
						"price_tier":   "ondemand",
						"project":      "testing",
						"region":       "us-east1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_persistent_volume_usd_per_hour",
					Labels: map[string]string{
						"cluster_name":     "test",
						"namespace":        "cloudcost-exporter",
						"persistentvolume": "test-disk",
						"region":           "us-central1",
						"project":          "testing",
						"storage_class":    "pd-standard",
						"disk_type":        "boot_disk",
						"use_status":       inUseDisk,
					},
					Value:      0,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_persistent_volume_usd_per_hour",
					Labels: map[string]string{
						"cluster_name":     "test",
						"namespace":        "cloudcost-exporter",
						"persistentvolume": "test-ssd-disk",
						"region":           "us-east4",
						"project":          "testing",
						"storage_class":    "pd-ssd",
						"disk_type":        "persistent_volume",
						"use_status":       idleDisk,
					},
					Value:      0.15359342915811086,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_persistent_volume_usd_per_hour",
					Labels: map[string]string{
						"cluster_name":     "test",
						"namespace":        "cloudcost-exporter",
						"persistentvolume": "test-ssd-disk",
						"region":           "us-east4",
						"project":          "testing-1",
						"storage_class":    "pd-ssd",
						"disk_type":        "persistent_volume",
						"use_status":       idleDisk,
					},
					Value:      0.15359342915811086,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_persistent_volume_usd_per_hour",
					Labels: map[string]string{
						"cluster_name":     "test",
						"namespace":        "cloudcost-exporter",
						"persistentvolume": "test-disk",
						"region":           "us-central1",
						"project":          "testing-1",
						"storage_class":    "pd-standard",
						"disk_type":        "boot_disk",
						"use_status":       inUseDisk,
					},
					Value:      0,
					MetricType: prometheus.GaugeValue,
				},
				{

					FqName: "cloudcost_gcp_gke_instance_cpu_usd_per_core_hour",
					Labels: map[string]string{
						"family":       "n1",
						"instance":     "test-n1",
						"machine_type": "n1-slim",
						"price_tier":   "ondemand",
						"project":      "testing-1",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_memory_usd_per_gib_hour",
					Labels: map[string]string{
						"family":       "n1",
						"instance":     "test-n1",
						"machine_type": "n1-slim",
						"price_tier":   "ondemand",
						"project":      "testing-1",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_cpu_usd_per_core_hour",
					Labels: map[string]string{
						"family":       "n2",
						"instance":     "test-n2",
						"machine_type": "n2-slim",
						"price_tier":   "ondemand",
						"project":      "testing-1",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_memory_usd_per_gib_hour",
					Labels: map[string]string{
						"family":       "n2",
						"instance":     "test-n2",
						"machine_type": "n2-slim",
						"price_tier":   "ondemand",
						"project":      "testing-1",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_cpu_usd_per_core_hour",
					Labels: map[string]string{
						"family":       "n1",
						"instance":     "test-n1-spot",
						"machine_type": "n1-slim",
						"price_tier":   "spot",
						"project":      "testing-1",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_memory_usd_per_gib_hour",
					Labels: map[string]string{
						"family":       "n1",
						"instance":     "test-n1-spot",
						"machine_type": "n1-slim",
						"price_tier":   "spot",
						"project":      "testing-1",
						"region":       "us-central1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_cpu_usd_per_core_hour",
					Labels: map[string]string{
						"family":       "n2",
						"instance":     "test-n2-us-east1",
						"machine_type": "n2-slim",
						"price_tier":   "ondemand",
						"project":      "testing-1",
						"region":       "us-east1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
				{
					FqName: "cloudcost_gcp_gke_instance_memory_usd_per_gib_hour",
					Labels: map[string]string{
						"family":       "n2",
						"instance":     "test-n2-us-east1",
						"machine_type": "n2-slim",
						"price_tier":   "ondemand",
						"project":      "testing-1",
						"region":       "us-east1",
						"cluster_name": "test",
					},
					Value:      1,
					MetricType: prometheus.GaugeValue,
				},
			},
			testServer: httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var buf interface{}
				switch r.URL.Path {
				case "/projects/testing/aggregated/instances", "/projects/testing-1/aggregated/instances":
					buf = &computev1.InstanceAggregatedList{
						Items: map[string]computev1.InstancesScopedList{"zones/us-central1-a": {Instances: []*computev1.Instance{
							{
								Name:        "test-n1",
								MachineType: "abc/n1-slim",
								Zone:        "testing/us-central1-a",
								Scheduling: &computev1.Scheduling{
									ProvisioningModel: "test",
								},
								Labels: map[string]string{
									client.GkeClusterLabel: "test",
								},
							},
							{
								Name:        "test-n2",
								MachineType: "abc/n2-slim",
								Zone:        "testing/us-central1-a",
								Scheduling: &computev1.Scheduling{
									ProvisioningModel: "test",
								},
								Labels: map[string]string{
									client.GkeClusterLabel: "test",
								},
							},
							{
								Name:        "test-n1-spot",
								MachineType: "abc/n1-slim",
								Zone:        "testing/us-central1-a",
								Scheduling: &computev1.Scheduling{
									ProvisioningModel: "SPOT",
								},
								Labels: map[string]string{
									client.GkeClusterLabel: "test",
								},
							},
							{
								// Add in an instance that does not have a machine type that would exist in the pricing map.
								// This test replicates and fixes https://github.com/grafana/cloudcost-exporter/issues/335
								Name:        "test-n1-spot",
								MachineType: "abc/n8-slim",
								Zone:        "testing/us-central1-a",
								Scheduling: &computev1.Scheduling{
									ProvisioningModel: "SPOT",
								},
								Labels: map[string]string{
									client.GkeClusterLabel: "test",
								},
							},
							{
								Name:        "test-n2-us-east1",
								MachineType: "abc/n2-slim",
								Zone:        "testing/us-east1-a",
								Scheduling: &computev1.Scheduling{
									ProvisioningModel: "test",
								},
								Labels: map[string]string{
									client.GkeClusterLabel: "test",
								},
							},
						}}},
					}
				case "/projects/testing/zones", "/projects/testing-1/zones":
					// New resolves the regions to price from the zone list once at startup.
					buf = &computev1.ZoneList{Items: []*computev1.Zone{{Name: "us-central1-a"}}}
				case "/projects/testing/aggregated/disks", "/projects/testing-1/aggregated/disks":
					buf = &computev1.DiskAggregatedList{
						Items: map[string]computev1.DisksScopedList{"zones/us-central1-a": {Disks: []*computev1.Disk{
							{
								Name: "test-disk",
								Zone: "testing/us-central1-a",
								Labels: map[string]string{
									client.GkeClusterLabel: "test",
									BootDiskLabel:          "",
								},
								Description: `{"kubernetes.io/created-for/pvc/namespace":"cloudcost-exporter"}`,
								Type:        "pd-standard",
								Users:       []string{"node-1"},
							},
							{
								Name: "test-ssd-disk",
								Zone: "testing/us-east4",
								Labels: map[string]string{
									client.GkeClusterLabel: "test",
								},
								Description: `{"kubernetes.io/created-for/pvc/namespace":"cloudcost-exporter"}`,
								Type:        "pd-ssd",
								SizeGb:      600,
							},
							{
								// Introduce a duplicated disk to ensure the duplicate doesn't cause an issue emitting metrics
								Name: "test-ssd-disk",
								Zone: "testing/us-east4",
								Labels: map[string]string{
									client.GkeClusterLabel: "test",
									BootDiskLabel:          "",
								},
								Description: `{"kubernetes.io/created-for/pvc/namespace":"cloudcost-exporter"}`,
								Type:        "pd-ssd",
								SizeGb:      600,
							},
						}}},
					}
				default:
					fmt.Println(r.URL.Path)
				}
				_ = json.NewEncoder(w).Encode(buf)
			})),
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			computeService, err := computev1.NewService(t.Context(), option.WithoutAuthentication(), option.WithEndpoint(test.testServer.URL))
			require.NoError(t, err)
			l, err := net.Listen("tcp", "localhost:0")
			require.NoError(t, err)
			gsrv := grpc.NewServer()
			defer gsrv.Stop()
			billingpb.RegisterCloudCatalogServer(gsrv, &client.FakeCloudCatalogServer{})
			go func() {
				if err := gsrv.Serve(l); err != nil {
					t.Errorf("Failed to serve: %v", err)
				}
			}()

			cloudCatalogClient, err := billingv1.NewCloudCatalogClient(t.Context(),
				option.WithEndpoint(l.Addr().String()),
				option.WithoutAuthentication(),
				option.WithGRPCDialOption(grpc.WithTransportCredentials(insecure.NewCredentials())),
			)
			require.NoError(t, err)

			gcpClient := client.NewMock("testing", 0, nil, nil, cloudCatalogClient, computeService, nil, nil)
			collector, err := New(t.Context(), test.config, logger, gcpClient)
			require.NoError(t, err)
			require.NotNil(t, collector)

			// Wait for background stores to complete their initial population before collecting.
			<-collector.nodeStore.Done()
			<-collector.diskStore.Done()

			ch := make(chan prometheus.Metric)
			go func() {
				require.NoError(t, collector.Collect(t.Context(), ch))
				close(ch)
			}()

			var metrics []*utils.MetricResult
			for metric := range ch {
				metrics = append(metrics, utils.ReadMetrics(metric))
			}
			if len(metrics) == 0 {
				return
			}
			assert.ElementsMatch(t, metrics, test.expectedMetrics)
		})
	}
}

// concurrentGCPClient tracks the peak number of aggregated list calls in flight
// during NodeStore.Populate and DiskStore.Populate.
type concurrentGCPClient struct {
	client.Client

	mu                 sync.Mutex
	currentConcurrency int
	peakConcurrency    int
}

func (c *concurrentGCPClient) track() {
	c.mu.Lock()
	c.currentConcurrency++
	if c.currentConcurrency > c.peakConcurrency {
		c.peakConcurrency = c.currentConcurrency
	}
	c.mu.Unlock()

	time.Sleep(10 * time.Millisecond)

	c.mu.Lock()
	c.currentConcurrency--
	c.mu.Unlock()
}

func (c *concurrentGCPClient) ListInstancesAggregated(_ context.Context, _ string) (*client.ZonalList[*client.MachineSpec], error) {
	c.track()
	return &client.ZonalList[*client.MachineSpec]{}, nil
}

func (c *concurrentGCPClient) ListDisksAggregated(_ context.Context, _ string) (*client.ZonalList[*computev1.Disk], error) {
	c.track()
	return &client.ZonalList[*computev1.Disk]{}, nil
}

func testPopulateErrorsCounter() *prometheus.CounterVec {
	return storeutil.NewPopulateErrorsCounter(subsystem)
}

// newSeededNodeStore returns a NodeStore without starting a populate goroutine.
// Passing nil for lgr uses the package-default logger. The helper always applies
// the same .With("store", "nodes") wrapping as NewNodeStore so log-content
// assertions exercise that attribute.
func newSeededNodeStore(t *testing.T, lgr *slog.Logger, gcpClient client.Client, projects []string, seed map[string]map[string][]*client.MachineSpec, counter *prometheus.CounterVec) *NodeStore {
	t.Helper()
	if lgr == nil {
		lgr = logger
	}
	if seed == nil {
		seed = make(map[string]map[string][]*client.MachineSpec)
	}
	if counter == nil {
		counter = storeutil.NewPopulateErrorsCounter(subsystem)
	}
	return &NodeStore{
		logger:            lgr.With("store", "nodes"),
		gcpClient:         gcpClient,
		projects:          projects,
		concurrency:       DefaultZoneCollectConcurrency,
		populateErrors:    counter,
		nodes:             seed,
		initialPopulation: make(chan struct{}),
	}
}

func newSeededDiskStore(t *testing.T, lgr *slog.Logger, gcpClient client.Client, projects []string, seed map[string]map[string][]*Disk, counter *prometheus.CounterVec) *DiskStore {
	t.Helper()
	if lgr == nil {
		lgr = logger
	}
	if seed == nil {
		seed = make(map[string]map[string][]*Disk)
	}
	if counter == nil {
		counter = storeutil.NewPopulateErrorsCounter(subsystem)
	}
	return &DiskStore{
		logger:            lgr.With("store", "disks"),
		gcpClient:         gcpClient,
		projects:          projects,
		concurrency:       DefaultZoneCollectConcurrency,
		populateErrors:    counter,
		disks:             seed,
		initialPopulation: make(chan struct{}),
	}
}

func makeProjects(n int) []string {
	projects := make([]string, n)
	for i := range n {
		projects[i] = fmt.Sprintf("proj-%d", i)
	}
	return projects
}

func TestNodeStore_Populate_ConcurrencyLimit(t *testing.T) {
	// Projects > limit so the cap is actually exercised.
	fakeClient := &concurrentGCPClient{}
	ns := newSeededNodeStore(t, nil, fakeClient, makeProjects(DefaultZoneCollectConcurrency+3), nil, nil)

	ns.Populate(t.Context())

	assert.LessOrEqual(t, fakeClient.peakConcurrency, DefaultZoneCollectConcurrency,
		"peak goroutine concurrency must not exceed DefaultZoneCollectConcurrency")
}

func TestDiskStore_Populate_ConcurrencyLimit(t *testing.T) {
	// Projects > limit so the cap is actually exercised.
	fakeClient := &concurrentGCPClient{}
	ds := newSeededDiskStore(t, nil, fakeClient, makeProjects(DefaultZoneCollectConcurrency+3), nil, nil)

	ds.Populate(t.Context())

	assert.LessOrEqual(t, fakeClient.peakConcurrency, DefaultZoneCollectConcurrency,
		"peak goroutine concurrency must not exceed DefaultZoneCollectConcurrency")
}

// Guards the gke.Config.ZoneConcurrency plumbing: an explicit value passed to
// NewNodeStore must cap the populate concurrency, not the default.
func TestNewNodeStore_HonorsConcurrencyArg(t *testing.T) {
	const customLimit = 3

	fakeClient := &concurrentGCPClient{}
	ns := NewNodeStore(t.Context(), logger, fakeClient, makeProjects(customLimit+5), customLimit, testPopulateErrorsCounter())
	<-ns.Done()

	assert.LessOrEqual(t, fakeClient.peakConcurrency, customLimit,
		"peak goroutine concurrency must not exceed the supplied concurrency arg")
}

// Same guard for NewDiskStore.
func TestNewDiskStore_HonorsConcurrencyArg(t *testing.T) {
	const customLimit = 3

	fakeClient := &concurrentGCPClient{}
	ds := NewDiskStore(t.Context(), logger, fakeClient, makeProjects(customLimit+5), customLimit, testPopulateErrorsCounter())
	<-ds.Done()

	assert.LessOrEqual(t, fakeClient.peakConcurrency, customLimit,
		"peak goroutine concurrency must not exceed the supplied concurrency arg")
}

func TestCollector_Collect_EmitsBothNodeAndDiskMetrics(t *testing.T) {
	const (
		numNodes = 10
		numDisks = 10
		region   = "us-central1"
		project  = "p1"
	)

	pm := &PricingMap{
		compute: map[string]*FamilyPricing{
			region: {Family: map[string]*PriceTiers{
				"n1": {OnDemand: Prices{Cpu: 1, Ram: 1}},
			}},
		},
		storage: map[string]*StoragePricing{
			region: {Storage: map[string]*StoragePrices{
				"pd-standard": {ProvisionedSpaceGiB: 1},
			}},
		},
	}

	nodes := make([]*client.MachineSpec, numNodes)
	for i := range numNodes {
		nodes[i] = &client.MachineSpec{
			Instance:    fmt.Sprintf("node-%d", i),
			Region:      region,
			Family:      "n1",
			MachineType: "n1-slim",
			PriceTier:   "ondemand",
			Labels:      map[string]string{client.GkeClusterLabel: "cluster1"},
		}
	}
	nodeStore := newSeededNodeStore(t, nil, nil, []string{project}, map[string]map[string][]*client.MachineSpec{project: {"zone-a": nodes}}, nil)
	close(nodeStore.initialPopulation)

	disks := make([]*Disk, numDisks)
	for i := range numDisks {
		disks[i] = NewDisk(&computev1.Disk{
			Name:   fmt.Sprintf("disk-%d", i),
			Zone:   "projects/p/zones/us-central1-a",
			Labels: map[string]string{client.GkeRegionLabel: region},
			Type:   "projects/p/zones/us-central1-a/diskTypes/pd-standard",
			SizeGb: 10,
		}, project)
	}
	diskStore := newSeededDiskStore(t, nil, nil, []string{project}, map[string]map[string][]*Disk{project: {"zone-a": disks}}, nil)
	close(diskStore.initialPopulation)

	collector := &Collector{
		projects:   []string{project},
		pricingMap: pm,
		nodeStore:  nodeStore,
		diskStore:  diskStore,
		logger:     logger,
	}

	const totalNodeMetrics = numNodes * 2
	const totalDiskMetrics = numDisks
	ch := make(chan prometheus.Metric, totalNodeMetrics+totalDiskMetrics)
	require.NoError(t, collector.Collect(t.Context(), ch))
	close(ch)

	var nodeCount, diskCount int
	for m := range ch {
		if strings.Contains(m.Desc().String(), "persistent_volume") {
			diskCount++
		} else {
			nodeCount++
		}
	}
	assert.Equal(t, totalNodeMetrics, nodeCount, "expected %d node metrics", totalNodeMetrics)
	assert.Equal(t, totalDiskMetrics, diskCount, "expected %d disk metrics", totalDiskMetrics)
}

// programmableGCPClient returns configurable aggregated results for testing
// partial- and total-failure paths.
type programmableGCPClient struct {
	client.Client

	instances   map[string][]*client.MachineSpec // zone name -> instances
	disks       map[string][]*computev1.Disk     // zone name -> disks
	unreachable []string                         // zones the API reports as unreachable
	err         error                            // returned by every aggregated call when set
}

func (p *programmableGCPClient) ListInstancesAggregated(_ context.Context, _ string) (*client.ZonalList[*client.MachineSpec], error) {
	if p.err != nil {
		return nil, p.err
	}
	return &client.ZonalList[*client.MachineSpec]{ByZone: p.instances, Unreachable: p.unreachable}, nil
}

func (p *programmableGCPClient) ListDisksAggregated(_ context.Context, _ string) (*client.ZonalList[*computev1.Disk], error) {
	if p.err != nil {
		return nil, p.err
	}
	return &client.ZonalList[*computev1.Disk]{ByZone: p.disks, Unreachable: p.unreachable}, nil
}

func TestNodeStore_Populate_UnreachableZone_KeepsCacheForThatZone(t *testing.T) {
	fake := &programmableGCPClient{
		instances:   map[string][]*client.MachineSpec{"zone-ok": {{Instance: "node-ok"}}},
		unreachable: []string{"zone-bad"},
	}
	seed := map[string]map[string][]*client.MachineSpec{"p1": {
		"zone-ok":  {{Instance: "old-node"}},
		"zone-bad": {{Instance: "stale-node"}},
	}}
	ns := newSeededNodeStore(t, nil, fake, []string{"p1"}, seed, nil)

	ns.Populate(t.Context())

	var names []string
	for _, n := range ns.GetNodes("p1") {
		names = append(names, n.Instance)
	}
	assert.ElementsMatch(t, []string{"node-ok", "stale-node"}, names,
		"the readable zone is refreshed and the unreachable zone keeps its cached nodes")
}

func TestNodeStore_Populate_ListError_PreservesStaleCache(t *testing.T) {
	fake := &programmableGCPClient{err: fmt.Errorf("transient gcp error")}
	seed := map[string]map[string][]*client.MachineSpec{"p1": {"stale-zone": {{Instance: "stale-node"}}}}
	ns := newSeededNodeStore(t, nil, fake, []string{"p1"}, seed, nil)

	ns.Populate(t.Context())

	got := ns.GetNodes("p1")
	require.Len(t, got, 1, "stale cache should be preserved when the list call fails")
	assert.Equal(t, "stale-node", got[0].Instance)
}

// A zone that is read successfully and holds nothing must clear its cached
// nodes, otherwise deleted instances would keep emitting cost metrics.
func TestNodeStore_Populate_EmptyZoneClearsCache(t *testing.T) {
	fake := &programmableGCPClient{instances: map[string][]*client.MachineSpec{"zone-a": {}}}
	seed := map[string]map[string][]*client.MachineSpec{"p1": {"zone-a": {{Instance: "deleted-node"}}}}
	ns := newSeededNodeStore(t, nil, fake, []string{"p1"}, seed, nil)

	ns.Populate(t.Context())

	assert.Empty(t, ns.GetNodes("p1"))
}

func TestDiskStore_Populate_UnreachableZone_KeepsCacheForThatZone(t *testing.T) {
	fake := &programmableGCPClient{
		disks:       map[string][]*computev1.Disk{"zone-ok": {{Name: "disk-ok"}}},
		unreachable: []string{"zone-bad"},
	}
	seed := map[string]map[string][]*Disk{"p1": {
		"zone-ok":  {NewDisk(&computev1.Disk{Name: "old-disk"}, "p1")},
		"zone-bad": {NewDisk(&computev1.Disk{Name: "stale-disk"}, "p1")},
	}}
	ds := newSeededDiskStore(t, nil, fake, []string{"p1"}, seed, nil)

	ds.Populate(t.Context())

	var names []string
	for _, d := range ds.GetDisks("p1") {
		names = append(names, d.Name())
	}
	assert.ElementsMatch(t, []string{"disk-ok", "stale-disk"}, names,
		"the readable zone is refreshed and the unreachable zone keeps its cached disks")
}

func TestDiskStore_Populate_ListError_PreservesStaleCache(t *testing.T) {
	fake := &programmableGCPClient{err: fmt.Errorf("transient gcp error")}
	seed := map[string]map[string][]*Disk{"p1": {"stale-zone": {NewDisk(&computev1.Disk{Name: "stale-disk"}, "p1")}}}
	ds := newSeededDiskStore(t, nil, fake, []string{"p1"}, seed, nil)

	ds.Populate(t.Context())

	got := ds.GetDisks("p1")
	require.Len(t, got, 1, "stale cache should be preserved when the list call fails")
	assert.Equal(t, "stale-disk", got[0].Name())
}

func TestDiskStore_Populate_EmptyZoneClearsCache(t *testing.T) {
	fake := &programmableGCPClient{disks: map[string][]*computev1.Disk{"zone-a": {}}}
	seed := map[string]map[string][]*Disk{"p1": {"zone-a": {NewDisk(&computev1.Disk{Name: "deleted-disk"}, "p1")}}}
	ds := newSeededDiskStore(t, nil, fake, []string{"p1"}, seed, nil)

	ds.Populate(t.Context())

	assert.Empty(t, ds.GetDisks("p1"))
}

// One project failing must not stop its siblings from being refreshed.
func TestNodeStore_Populate_FailedProjectDoesNotBlockSiblings(t *testing.T) {
	fake := &perProjectGCPClient{
		instances: map[string][]*client.MachineSpec{"p-ok": {{Instance: "node-ok"}}},
		errs:      map[string]error{"p-bad": fmt.Errorf("transient gcp error")},
	}
	ns := newSeededNodeStore(t, nil, fake, []string{"p-bad", "p-ok"}, nil, nil)

	ns.Populate(t.Context())

	assert.Empty(t, ns.GetNodes("p-bad"))
	got := ns.GetNodes("p-ok")
	require.Len(t, got, 1)
	assert.Equal(t, "node-ok", got[0].Instance)
}

// perProjectGCPClient answers per project, for tests that mix a failing project
// with a healthy one.
type perProjectGCPClient struct {
	client.Client

	instances map[string][]*client.MachineSpec // project -> instances, all in zone-a
	errs      map[string]error                 // project -> error
}

func (p *perProjectGCPClient) ListInstancesAggregated(_ context.Context, project string) (*client.ZonalList[*client.MachineSpec], error) {
	if err, ok := p.errs[project]; ok {
		return nil, err
	}
	return &client.ZonalList[*client.MachineSpec]{ByZone: map[string][]*client.MachineSpec{"zone-a": p.instances[project]}}, nil
}

// blockingGCPClient blocks every aggregated list call until release is closed;
// saturation closes once limit calls are in flight, enabling deterministic
// ctx-cancel tests.
type blockingGCPClient struct {
	client.Client

	callCount  atomic.Int64
	saturation chan struct{}
	release    chan struct{}
	limit      int64
	returnErr  error
	once       sync.Once
}

func (b *blockingGCPClient) signalSaturation() {
	if b.callCount.Add(1) == b.limit {
		b.once.Do(func() { close(b.saturation) })
	}
}

func (b *blockingGCPClient) ListInstancesAggregated(_ context.Context, _ string) (*client.ZonalList[*client.MachineSpec], error) {
	b.signalSaturation()
	<-b.release
	if b.returnErr != nil {
		return nil, b.returnErr
	}
	return &client.ZonalList[*client.MachineSpec]{}, nil
}

func (b *blockingGCPClient) ListDisksAggregated(_ context.Context, _ string) (*client.ZonalList[*computev1.Disk], error) {
	b.signalSaturation()
	<-b.release
	if b.returnErr != nil {
		return nil, b.returnErr
	}
	return &client.ZonalList[*computev1.Disk]{}, nil
}

func newBlockingClient() *blockingGCPClient {
	return &blockingGCPClient{
		saturation: make(chan struct{}),
		release:    make(chan struct{}),
		limit:      DefaultZoneCollectConcurrency,
	}
}

// runCancelledPopulate saturates populate, cancels the context, releases the
// in-flight calls and reports how many calls were made in total.
func runCancelledPopulate(t *testing.T, fake *blockingGCPClient, populate func(context.Context)) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	populateDone := make(chan struct{})
	go func() {
		populate(ctx)
		close(populateDone)
	}()

	select {
	case <-fake.saturation:
	case <-time.After(2 * time.Second):
		close(fake.release)
		t.Fatal("timed out waiting for in-flight calls to saturate")
	}

	cancel()
	close(fake.release)

	select {
	case <-populateDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Populate did not return after context cancellation")
	}
}

func TestNodeStore_Populate_HonorsContextCancellation(t *testing.T) {
	// Projects > limit so iterations queue on the limiter; cancellation must unblock them.
	fake := newBlockingClient()
	ns := newSeededNodeStore(t, nil, fake, makeProjects(DefaultZoneCollectConcurrency*3), nil, nil)

	runCancelledPopulate(t, fake, ns.Populate)

	assert.Equal(t, int64(DefaultZoneCollectConcurrency), fake.callCount.Load(),
		"context cancellation should prevent additional project calls beyond the in-flight batch")
}

func TestDiskStore_Populate_HonorsContextCancellation(t *testing.T) {
	fake := newBlockingClient()
	ds := newSeededDiskStore(t, nil, fake, makeProjects(DefaultZoneCollectConcurrency*3), nil, nil)

	runCancelledPopulate(t, fake, ds.Populate)

	assert.Equal(t, int64(DefaultZoneCollectConcurrency), fake.callCount.Load(),
		"context cancellation should prevent additional project calls beyond the in-flight batch")
}

// A tick that fires while a previous populate is still running must be dropped,
// not stacked. Without the in-flight guard the two populates would race on
// ns.nodes and double the GCP API load.
func TestNodeStore_Populate_SkipsConcurrentInvocation(t *testing.T) {
	fake := newBlockingClient()

	var logBuf bytes.Buffer
	captureLogger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ns := newSeededNodeStore(t, captureLogger, fake, makeProjects(DefaultZoneCollectConcurrency*2), nil, nil)

	firstDone := make(chan struct{})
	go func() {
		ns.Populate(t.Context())
		close(firstDone)
	}()

	select {
	case <-fake.saturation:
	case <-time.After(2 * time.Second):
		close(fake.release)
		t.Fatal("timed out waiting for first populate to saturate")
	}

	secondDone := make(chan struct{})
	go func() {
		ns.Populate(t.Context())
		close(secondDone)
	}()
	select {
	case <-secondDone:
	case <-time.After(500 * time.Millisecond):
		close(fake.release)
		t.Fatal("overlapping populate did not return quickly; in-flight guard missing")
	}

	assert.Contains(t, logBuf.String(), "populate already in progress",
		"overlapping populate should log a skip")
	assert.Contains(t, logBuf.String(), `store=nodes`,
		"log must carry the store=nodes attribute applied by NewNodeStore")

	close(fake.release)
	<-firstDone
}

func TestDiskStore_Populate_SkipsConcurrentInvocation(t *testing.T) {
	fake := newBlockingClient()

	var logBuf bytes.Buffer
	captureLogger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ds := newSeededDiskStore(t, captureLogger, fake, makeProjects(DefaultZoneCollectConcurrency*2), nil, nil)

	firstDone := make(chan struct{})
	go func() {
		ds.Populate(t.Context())
		close(firstDone)
	}()

	select {
	case <-fake.saturation:
	case <-time.After(2 * time.Second):
		close(fake.release)
		t.Fatal("timed out waiting for first populate to saturate")
	}

	secondDone := make(chan struct{})
	go func() {
		ds.Populate(t.Context())
		close(secondDone)
	}()
	select {
	case <-secondDone:
	case <-time.After(500 * time.Millisecond):
		close(fake.release)
		t.Fatal("overlapping populate did not return quickly; in-flight guard missing")
	}

	assert.Contains(t, logBuf.String(), "populate already in progress",
		"overlapping populate should log a skip")
	assert.Contains(t, logBuf.String(), `store=disks`,
		"log must carry the store=disks attribute applied by NewDiskStore")

	close(fake.release)
	<-firstDone
}

func TestNodeStore_Populate_IncrementsCounter_OnListInstancesError(t *testing.T) {
	counter := testPopulateErrorsCounter()
	fake := &programmableGCPClient{err: fmt.Errorf("instances api down")}
	ns := newSeededNodeStore(t, nil, fake, []string{"p1"}, nil, counter)

	ns.Populate(t.Context())

	assert.Equal(t, float64(1), testutil.ToFloat64(counter.WithLabelValues("nodes", "p1", "list_instances")))
}

func TestNodeStore_Populate_IncrementsCounter_PerUnreachableZone(t *testing.T) {
	counter := testPopulateErrorsCounter()
	fake := &programmableGCPClient{unreachable: []string{"zone-a", "zone-b"}}
	ns := newSeededNodeStore(t, nil, fake, []string{"p1"}, nil, counter)

	ns.Populate(t.Context())

	assert.Equal(t, float64(2), testutil.ToFloat64(counter.WithLabelValues("nodes", "p1", "list_instances")))
}

func TestDiskStore_Populate_IncrementsCounter_OnListDisksError(t *testing.T) {
	counter := testPopulateErrorsCounter()
	fake := &programmableGCPClient{err: fmt.Errorf("disks api down")}
	ds := newSeededDiskStore(t, nil, fake, []string{"p1"}, nil, counter)

	ds.Populate(t.Context())

	assert.Equal(t, float64(1), testutil.ToFloat64(counter.WithLabelValues("disks", "p1", "list_disks")))
}

func TestDiskStore_Populate_IncrementsCounter_PerUnreachableZone(t *testing.T) {
	counter := testPopulateErrorsCounter()
	fake := &programmableGCPClient{unreachable: []string{"zone-a", "zone-b"}}
	ds := newSeededDiskStore(t, nil, fake, []string{"p1"}, nil, counter)

	ds.Populate(t.Context())

	assert.Equal(t, float64(2), testutil.ToFloat64(counter.WithLabelValues("disks", "p1", "list_disks")))
}
