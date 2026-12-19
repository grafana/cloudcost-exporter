package client

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"google.golang.org/api/compute/v1"
	"google.golang.org/api/googleapi"
)

// ErrListInstances wraps failures of the aggregated instance list call.
var ErrListInstances = errors.New("failed to list instances")

// scopeUnreachable is the warning code the Compute Engine API puts on a
// scope of an aggregated list when it could not be read.
const scopeUnreachable = "UNREACHABLE"

// ErrNilMachineType indicates the Compute Engine API returned a nil machine
// type alongside a nil error.
var ErrNilMachineType = errors.New("machine type response was nil")

// ErrIncompleteMachineType indicates the Compute Engine API returned a
// machine type with a non-positive vCPU or memory value.
var ErrIncompleteMachineType = errors.New("machine type response has non-positive vCPU or memory")

type Compute struct {
	computeService *compute.Service
}

func newCompute(computeService *compute.Service) *Compute {
	return &Compute{
		computeService: computeService,
	}
}

func (c *Compute) getZones(project string) ([]*compute.Zone, error) {
	zones, err := c.computeService.Zones.List(project).Do()
	if err != nil {
		return nil, err
	}
	return zones.Items, nil
}

func (c *Compute) getRegions(project string) ([]*compute.Region, error) {
	if c.computeService == nil {
		return nil, fmt.Errorf("compute service not initialized")
	}
	regions, err := c.computeService.Regions.List(project).Do()
	if err != nil {
		return nil, err
	}
	return regions.Items, nil
}

// ZonalList holds the result of an aggregated list call, split by zone.
type ZonalList[T any] struct {
	// ByZone maps a zone name to the items found in it. A zone that was read
	// successfully but holds nothing is present with an empty slice.
	ByZone map[string][]T
	// Unreachable names the zones the API could not read. Their items are
	// missing from ByZone, so callers should keep what they had for them.
	Unreachable []string
}

func newZonalList[T any]() *ZonalList[T] {
	return &ZonalList[T]{ByZone: make(map[string][]T)}
}

// zoneFromScope returns the zone name of an aggregated list scope such as
// "zones/us-central1-a". The scope may carry a project prefix. The second
// result is false for regional and global scopes.
func zoneFromScope(scope string) (string, bool) {
	parts := strings.Split(scope, "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "zones" && parts[i+1] != "" {
			return parts[i+1], true
		}
	}
	return "", false
}

// addUnreachable records the zone behind an unreachable scope once.
func (l *ZonalList[T]) addUnreachable(scope string) {
	zone, ok := zoneFromScope(scope)
	if !ok {
		return
	}
	for _, z := range l.Unreachable {
		if z == zone {
			return
		}
	}
	l.Unreachable = append(l.Unreachable, zone)
}

// finish drops zones that were also reported unreachable, so a zone never
// appears as both read and unreadable when pages disagree.
func (l *ZonalList[T]) finish() *ZonalList[T] {
	for _, zone := range l.Unreachable {
		delete(l.ByZone, zone)
	}
	return l
}

// partialSuccess asks the API to return the zones it can read and list the
// others under Unreachables, instead of failing the whole aggregated call. The
// generated v1 client has no setter for returnPartialSuccess, so it is sent as
// a raw query parameter.
var partialSuccess = googleapi.QueryParameter("returnPartialSuccess", "true")

// listInstancesAggregated lists every instance of a project with one paginated
// call instead of one call per zone. Partial success is requested so one
// unreachable zone is reported in Unreachable and the other zones are kept,
// like the previous per-zone listing did.
func (c *Compute) listInstancesAggregated(ctx context.Context, project string) (*ZonalList[*MachineSpec], error) {
	result := newZonalList[*MachineSpec]()
	call := c.computeService.Instances.AggregatedList(project).Context(ctx)
	for {
		page, err := call.Do(partialSuccess)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", ErrListInstances, err.Error())
		}
		if page == nil {
			break
		}
		for _, scope := range page.Unreachables {
			result.addUnreachable(scope)
		}
		for scope, scoped := range page.Items {
			zone, ok := zoneFromScope(scope)
			if !ok {
				continue
			}
			if scoped.Warning != nil && scoped.Warning.Code == scopeUnreachable {
				result.addUnreachable(scope)
				continue
			}
			specs := result.ByZone[zone]
			if specs == nil {
				specs = make([]*MachineSpec, 0, len(scoped.Instances))
			}
			for _, instance := range scoped.Instances {
				specs = append(specs, NewMachineSpec(instance))
			}
			result.ByZone[zone] = specs
		}
		if page.NextPageToken == "" {
			break
		}
		call.PageToken(page.NextPageToken)
	}
	return result.finish(), nil
}

// getMachineType returns the machine type spec (vCPU count, memory) for a
// (project, zone, machineType) tuple. The spec is immutable for a given
// zone, so callers should cache the result. Returns ErrNilMachineType or
// ErrIncompleteMachineType if the API response doesn't have a usable spec.
func (c *Compute) getMachineType(ctx context.Context, project, zone, machineType string) (*compute.MachineType, error) {
	mt, err := c.computeService.MachineTypes.Get(project, zone, machineType).Context(ctx).Do()
	if err != nil {
		return nil, err
	}
	if mt == nil {
		return nil, ErrNilMachineType
	}
	if mt.GuestCpus <= 0 || mt.MemoryMb <= 0 {
		return nil, ErrIncompleteMachineType
	}
	return mt, nil
}

// listDisksAggregated lists every zonal disk of a project with one paginated
// call instead of one call per zone. Regional disks are not returned: they are
// reported under region scopes, which this exporter has never collected.
// Partial success is requested so one unreachable zone does not fail the call.
func (c *Compute) listDisksAggregated(ctx context.Context, project string) (*ZonalList[*compute.Disk], error) {
	result := newZonalList[*compute.Disk]()
	call := c.computeService.Disks.AggregatedList(project).Context(ctx)
	for {
		page, err := call.Do(partialSuccess)
		if err != nil {
			return nil, err
		}
		if page == nil {
			break
		}
		for _, scope := range page.Unreachables {
			result.addUnreachable(scope)
		}
		for scope, scoped := range page.Items {
			zone, ok := zoneFromScope(scope)
			if !ok {
				continue
			}
			if scoped.Warning != nil && scoped.Warning.Code == scopeUnreachable {
				result.addUnreachable(scope)
				continue
			}
			result.ByZone[zone] = append(result.ByZone[zone], scoped.Disks...)
		}
		if page.NextPageToken == "" {
			break
		}
		call.PageToken(page.NextPageToken)
	}
	return result.finish(), nil
}

func (c *Compute) listForwardingRules(ctx context.Context, project string, region string) ([]*compute.ForwardingRule, error) {
	var forwardingRules []*compute.ForwardingRule

	err := c.computeService.ForwardingRules.List(project, region).Pages(ctx, func(page *compute.ForwardingRuleList) error {
		if page == nil {
			return nil
		}
		forwardingRules = append(forwardingRules, page.Items...)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return forwardingRules, nil
}
