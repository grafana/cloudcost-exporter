package gke

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/sync/errgroup"

	"github.com/grafana/cloudcost-exporter/pkg/google/client"
)

const nodeRefreshInterval = 5 * time.Minute

type NodeStore struct {
	logger         *slog.Logger
	gcpClient      client.Client
	projects       []string
	concurrency    int
	populateErrors *prometheus.CounterVec

	mu    sync.RWMutex
	nodes map[string]map[string][]*client.MachineSpec // project → zone → instances

	populating atomic.Bool

	initialPopulationOnce sync.Once
	initialPopulation     chan struct{}
}

// NewNodeStore returns a NodeStore that refreshes node inventory in the
// background. concurrency caps in-flight per-project calls per populate;
// zero or negative values fall back to DefaultZoneCollectConcurrency.
func NewNodeStore(ctx context.Context, logger *slog.Logger, gcpClient client.Client, projects []string, concurrency int, populateErrors *prometheus.CounterVec) *NodeStore {
	if concurrency <= 0 {
		concurrency = DefaultZoneCollectConcurrency
	}
	ns := &NodeStore{
		logger:            logger.With("store", "nodes"),
		gcpClient:         gcpClient,
		projects:          projects,
		concurrency:       concurrency,
		populateErrors:    populateErrors,
		nodes:             make(map[string]map[string][]*client.MachineSpec),
		initialPopulation: make(chan struct{}),
	}
	go ns.Populate(ctx)
	return ns
}

func (ns *NodeStore) Done() <-chan struct{} {
	return ns.initialPopulation
}

func (ns *NodeStore) GetNodes(project string) []*client.MachineSpec {
	ns.mu.RLock()
	defer ns.mu.RUnlock()
	var all []*client.MachineSpec
	for _, instances := range ns.nodes[project] {
		all = append(all, instances...)
	}
	return all
}

func (ns *NodeStore) Populate(ctx context.Context) {
	// Drop overlapping populates: if a tick fires while the previous one is
	// still running (slow GCP / many projects), avoid doubling API load and
	// the last-writer race on ns.nodes.
	if !ns.populating.CompareAndSwap(false, true) {
		ns.logger.LogAttrs(ctx, slog.LevelInfo, "populate already in progress, skipping tick")
		return
	}
	defer ns.populating.Store(false)

	defer ns.initialPopulationOnce.Do(func() {
		close(ns.initialPopulation)
	})

	// One aggregated list call per project replaces the former zone listing
	// and per-zone instance listing, so the work is capped per project.
	var eg errgroup.Group
	eg.SetLimit(ns.concurrency)

	for _, project := range ns.projects {
		if ctx.Err() != nil {
			break
		}
		eg.Go(func() error {
			if ctx.Err() != nil {
				return nil
			}
			listed, err := ns.gcpClient.ListInstancesAggregated(ctx, project)
			if err != nil {
				ns.logger.LogAttrs(ctx, slog.LevelError, "failed to list instances",
					slog.String("project", project),
					slog.String("error", err.Error()))
				ns.populateErrors.WithLabelValues("nodes", project, "list_instances").Inc()
				return nil // log and continue; keep the cache and don't drop sibling projects
			}
			// An unreachable zone is missing from the result, so its cache entry
			// is left as it was until a later populate can read it.
			for _, zone := range listed.Unreachable {
				ns.logger.LogAttrs(ctx, slog.LevelError, "failed to list instances in zone",
					slog.String("project", project),
					slog.String("zone", zone),
					slog.String("error", "zone unreachable"))
				ns.populateErrors.WithLabelValues("nodes", project, "list_instances").Inc()
			}
			ns.mu.Lock()
			if ns.nodes[project] == nil {
				ns.nodes[project] = make(map[string][]*client.MachineSpec)
			}
			for zone, results := range listed.ByZone {
				ns.nodes[project][zone] = results
			}
			ns.mu.Unlock()
			return nil
		})
	}
	eg.Wait()
}
