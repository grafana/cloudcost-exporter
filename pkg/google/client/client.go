package client

import (
	"context"

	"cloud.google.com/go/billing/apiv1/billingpb"
	managedkafkapb "cloud.google.com/go/managedkafka/apiv1/managedkafkapb"
	"github.com/grafana/cloudcost-exporter/pkg/google/metrics"
	"google.golang.org/api/compute/v1"
	sqladmin "google.golang.org/api/sqladmin/v1beta4"
)

type Client interface {
	GetServiceName(ctx context.Context, serviceName string) (string, error)
	ExportRegionalDiscounts(ctx context.Context, m *metrics.Metrics) error
	ExportGCPCostData(ctx context.Context, serviceName string, m *metrics.Metrics) float64
	ExportBucketInfo(ctx context.Context, projects []string, m *metrics.Metrics) error
	GetPricing(ctx context.Context, serviceName string) []*billingpb.Sku
	ListBillingAccountPrices(ctx context.Context, billingAccount, displayNamePrefix string) ([]BillingAccountPrice, error)
	GetProjectBillingAccount(ctx context.Context, projectID string) (string, error)
	GetZones(project string) ([]*compute.Zone, error)
	GetRegions(project string) ([]*compute.Region, error)
	ListInstancesAggregated(ctx context.Context, project string) (*ZonalList[*MachineSpec], error)
	GetMachineType(ctx context.Context, project, zone, machineType string) (*compute.MachineType, error)
	ListDisksAggregated(ctx context.Context, project string) (*ZonalList[*compute.Disk], error)
	ListForwardingRules(ctx context.Context, project string, region string) ([]*compute.ForwardingRule, error)
	ListSQLInstances(ctx context.Context, project string) ([]*sqladmin.DatabaseInstance, error)
	ListManagedKafkaLocations(ctx context.Context, project string) ([]string, error)
	ListManagedKafkaClusters(ctx context.Context, project string, location string) ([]*managedkafkapb.Cluster, error)
}
