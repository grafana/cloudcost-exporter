package aks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/compute/armcompute/v8"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/containerservice/armcontainerservice/v9"
	"github.com/grafana/cloudcost-exporter/pkg/azure/client"
	"golang.org/x/sync/errgroup"

	"github.com/Azure/go-autorest/autorest/to"
)

const (
	ConcurrentGoroutineLimit = 10

	machineRefreshInterval = 5 * time.Minute
	machineRefreshTimeout  = 4 * time.Minute
)

var (
	ErrMachineNotFound       = errors.New("machine not found in map")
	ErrMachineFamilyNotFound = errors.New("machine family not able to be determined by SKU")
	ErrMachineTierNotFound   = errors.New("machine tier not found in VMSS object")

	// As annoying as this is, I am unable to find an API call for this
	// and performance of a map lookup will be quite faster
	// than maintaining lists of each family
	//
	// Based on this logic https://learn.microsoft.com/en-us/azure/virtual-machines/vm-naming-conventions
	MachineFamilyTypeMap map[byte]string = map[byte]string{
		'A': "General purpose",
		'B': "General purpose",
		'D': "General purpose",
		'F': "Compute optimized",
		'E': "Memory optimized",
		'M': "Memory optimized",
		'L': "Storage optimized",
		'N': "GPU accelerated",
		'H': "High performance compute",
	}
)

type VirtualMachineInfo struct {
	Name            string
	Id              string
	Region          string
	OwningVMSS      string
	OwningCluster   string
	MachineTypeSku  string
	MachineFamily   string
	OperatingSystem MachineOperatingSystem
	Priority        MachinePriority

	NumOfCores     float64
	MemoryInMiB    float64 // Note, the Azure Docs say MiB, the golang docs say MB, we're going with the Azure Docs :nervous:
	OsDiskSizeInMB float64
}

type MachineStore struct {
	logger *slog.Logger

	azClientWrapper client.AzureClient

	MachineSizeMap map[string]map[string]*armcompute.VirtualMachineSize
	MachineMap     map[string]*VirtualMachineInfo
	machineMapLock *sync.RWMutex
	refreshLock    sync.Mutex

	initialPopulationOnce sync.Once
	initialPopulation     chan struct{}
}

func NewMachineStore(parentCtx context.Context, parentLogger *slog.Logger, azClientWrapper client.AzureClient) (*MachineStore, error) {
	logger := parentLogger.With("subsystem", "machineStore")

	ms := &MachineStore{
		logger: logger,

		azClientWrapper: azClientWrapper,

		MachineSizeMap: make(map[string]map[string]*armcompute.VirtualMachineSize),
		MachineMap:     make(map[string]*VirtualMachineInfo),
		machineMapLock: &sync.RWMutex{},

		initialPopulation: make(chan struct{}),
	}

	// Populate before using
	go ms.PopulateMachineStore(parentCtx)

	return ms, nil
}

func (m *MachineStore) Done() <-chan struct{} {
	return m.initialPopulation
}

func (m *MachineStore) getVmInfoFromVmss(ctx context.Context, rgName, vmssName, cluster string, priority MachinePriority, osInfo MachineOperatingSystem, machineSizes map[string]map[string]*armcompute.VirtualMachineSize) (map[string]*VirtualMachineInfo, error) {
	vmInfo := make(map[string]*VirtualMachineInfo)

	vmsInVmssList, err := m.azClientWrapper.ListVirtualMachineScaleSetsOwnedVms(ctx, rgName, vmssName)
	if err != nil {
		m.logger.LogAttrs(ctx, slog.LevelError, "failed to get VMs from VMSS from client", slog.String("error", err.Error()))
		return nil, err
	}

	for _, v := range vmsInVmssList {
		vmName, err := m.getMachineName(v)
		if err != nil {
			continue
		}

		if v.SKU == nil || v.SKU.Name == nil {
			m.logger.LogAttrs(ctx, slog.LevelDebug, "no VM Sku found", slog.String("machineName", vmName))
			continue
		}
		vmSku := to.String(v.SKU.Name)

		vmFamily, err := m.getMachineFamilyFromSku(vmSku)
		if err != nil {
			continue
		}

		vmRegion := to.String(v.Location)
		if len(vmRegion) == 0 {
			m.logger.LogAttrs(ctx, slog.LevelDebug, "no VM region found", slog.String("machineName", vmName))
			continue
		}

		if v.Properties == nil || v.Properties.VMID == nil {
			m.logger.LogAttrs(ctx, slog.LevelDebug, "no VM ID found",
				slog.String("machineName", vmName),
				slog.String("region", vmRegion),
				slog.String("sku", vmSku),
			)
			continue
		}
		vmId := to.String(v.Properties.VMID)

		vmSizeInfo, ok := machineSizes[vmRegion][vmSku]
		if !ok {
			m.logger.LogAttrs(ctx, slog.LevelDebug, "no VM sizing info found",
				slog.String("machineName", vmName),
				slog.String("region", vmRegion),
				slog.String("sku", vmSku),
			)
			continue
		}

		m.logger.LogAttrs(ctx, slog.LevelDebug, "found machine information",
			slog.String("machineName", vmName),
			slog.String("machineId", vmId),
			slog.String("vmssName", vmssName),
			slog.String("vmssClusterName", cluster),
		)
		vmInfo[vmId] = &VirtualMachineInfo{
			Name:            vmName,
			Id:              vmId,
			Region:          vmRegion,
			OwningVMSS:      vmssName,
			OwningCluster:   cluster,
			MachineTypeSku:  vmSku,
			MachineFamily:   vmFamily,
			Priority:        priority,
			OperatingSystem: osInfo,

			NumOfCores:     float64(to.Int32(vmSizeInfo.NumberOfCores)),
			MemoryInMiB:    float64(to.Int32(vmSizeInfo.MemoryInMB)),
			OsDiskSizeInMB: float64(to.Int32(vmSizeInfo.OSDiskSizeInMB)),
		}
	}

	m.logger.LogAttrs(ctx, slog.LevelDebug, "finished collecting machine info for VMSS",
		slog.String("vmssName", vmssName),
		slog.String("cluster", cluster),
		slog.String("resourceGroup", rgName),
		slog.Int("machinesFound", len(vmInfo)),
	)
	return vmInfo, nil
}

func (m *MachineStore) getVMSSInfoFromResourceGroup(ctx context.Context, rgName, clusterName string) (map[string]*armcompute.VirtualMachineScaleSet, error) {
	m.logger.LogAttrs(ctx, slog.LevelInfo, "getting VMSS info from resource group of cluster", slog.String("resourceGroup", rgName), slog.String("cluster", clusterName))

	vmssList, err := m.azClientWrapper.ListVirtualMachineScaleSetsFromResourceGroup(ctx, rgName)
	if err != nil {
		return nil, err
	}

	vmssInfo := make(map[string]*armcompute.VirtualMachineScaleSet)
	for _, vmss := range vmssList {
		vmssName := to.String(vmss.Name)
		if len(vmssName) == 0 {
			m.logger.Error(fmt.Sprintf("unable to determine VMSS name: %+v", vmss))
			continue
		}

		vmssInfo[vmssName] = vmss
	}

	m.logger.LogAttrs(ctx, slog.LevelDebug, "finished collecting VMSS",
		slog.Int("numOfVmss", len(vmssInfo)),
		slog.String("resourceGroup", rgName),
		slog.String("cluster", clusterName),
	)
	return vmssInfo, nil
}

func (m *MachineStore) getClustersInSubscription(ctx context.Context) ([]*armcontainerservice.ManagedCluster, error) {
	m.logger.Info("fetching cluster list from subscription")

	clusterList, err := m.azClientWrapper.ListClustersInSubscription(ctx)
	if err != nil {
		return nil, err
	}

	m.logger.LogAttrs(ctx, slog.LevelDebug, "found clusters", slog.Int("numOfClusters", len(clusterList)))
	return clusterList, nil
}

func (m *MachineStore) getMachineTypesByLocation(ctx context.Context, location string) (map[string]*armcompute.VirtualMachineSize, error) {
	m.logger.LogAttrs(ctx, slog.LevelInfo, "fetching machine types in location", slog.String("location", location))

	machineSizeList, err := m.azClientWrapper.ListMachineTypesByLocation(ctx, location)
	if err != nil {
		return nil, err
	}

	machineSizes := make(map[string]*armcompute.VirtualMachineSize, len(machineSizeList))

	for _, v := range machineSizeList {
		sizeId := to.String(v.Name)

		machineSizes[sizeId] = v
		m.logger.LogAttrs(ctx, slog.LevelDebug, "found machine size",
			slog.String("machineSizeMapRegion", location),
			slog.String("sizeId", sizeId),
		)
	}

	return machineSizes, nil
}

func (m *MachineStore) GetRegions() []string {
	m.machineMapLock.RLock()
	defer m.machineMapLock.RUnlock()
	regions := make([]string, 0, len(m.MachineSizeMap))
	for region := range m.MachineSizeMap {
		regions = append(regions, region)
	}
	return regions
}

func (m *MachineStore) GetListOfVmsForSubscription() []*VirtualMachineInfo {
	m.machineMapLock.RLock()
	defer m.machineMapLock.RUnlock()

	vmi := make([]*VirtualMachineInfo, 0, len(m.MachineMap))
	for _, vmInfo := range m.MachineMap {
		vmi = append(vmi, vmInfo)
	}

	return vmi
}

func (m *MachineStore) PopulateMachineStore(ctx context.Context) {
	if !m.refreshLock.TryLock() {
		return
	}
	defer m.refreshLock.Unlock()

	ctx, cancel := context.WithTimeout(ctx, machineRefreshTimeout)
	defer cancel()

	defer m.initialPopulationOnce.Do(func() {
		if m.initialPopulation != nil {
			close(m.initialPopulation)
		}
	})

	m.logger.Info("populating machine store")

	clusterList, err := m.getClustersInSubscription(ctx)
	if err != nil {
		m.logger.LogAttrs(ctx, slog.LevelError, "error listing AKS clusters", slog.String("err", err.Error()))
		return
	}

	locationSet := make(map[string]bool)
	for _, c := range clusterList {
		locationSet[to.String(c.Location)] = true
	}

	machineSizes := make(map[string]map[string]*armcompute.VirtualMachineSize, len(locationSet))
	var refreshMapLock sync.Mutex

	machineSizesEg, nestedCtx := errgroup.WithContext(ctx)
	machineSizesEg.SetLimit(ConcurrentGoroutineLimit)

	// Populate Machine Types
	for location := range locationSet {
		machineSizesEg.Go(func() error {
			sizes, err := m.getMachineTypesByLocation(nestedCtx, location)
			if err != nil {
				return err
			}
			refreshMapLock.Lock()
			machineSizes[location] = sizes
			refreshMapLock.Unlock()
			return nil
		})
	}

	err = machineSizesEg.Wait()
	if err != nil {
		m.logger.LogAttrs(ctx, slog.LevelError, "Error populating machine sizes", slog.String("err", err.Error()))
		return
	}

	// Give pricing its first region list even if VM discovery fails.
	m.machineMapLock.Lock()
	if len(m.MachineSizeMap) == 0 {
		m.MachineSizeMap = machineSizes
	}
	m.machineMapLock.Unlock()

	vmssMaps := make([]map[string]*armcompute.VirtualMachineScaleSet, len(clusterList))
	vmssGroup, vmssCtx := errgroup.WithContext(ctx)
	vmssGroup.SetLimit(ConcurrentGoroutineLimit)

	for i, cluster := range clusterList {
		clusterName := to.String(cluster.Name)
		rgName := to.String(cluster.Properties.NodeResourceGroup)

		if len(clusterName) == 0 {
			m.logger.Error(fmt.Sprintf("cluster name not found: %+v", cluster))
			continue
		}

		if len(rgName) == 0 {
			m.logger.Error(fmt.Sprintf("resource group name not found: %+v", cluster))
			continue
		}

		vmssGroup.Go(func() error {
			vmssMap, err := m.getVMSSInfoFromResourceGroup(vmssCtx, rgName, clusterName)
			vmssMaps[i] = vmssMap
			return err
		})
	}
	if err := vmssGroup.Wait(); err != nil {
		m.logger.LogAttrs(ctx, slog.LevelError, "error listing AKS scale sets", slog.String("err", err.Error()))
		return
	}

	// List scale sets and VMs in separate groups so workers never wait for slots in their own group.
	vmInfoMap := make(map[string]*VirtualMachineInfo)
	machineInstancesEg, machineInstancesCtx := errgroup.WithContext(ctx)
	machineInstancesEg.SetLimit(ConcurrentGoroutineLimit)
	for i, vmssMap := range vmssMaps {
		cluster := clusterList[i]
		for vmssName, vmssInfo := range vmssMap {
			machineInstancesEg.Go(func() error {
				vmssVmInfo, err := m.getVmInfoFromVmss(
					machineInstancesCtx, to.String(cluster.Properties.NodeResourceGroup), vmssName, to.String(cluster.Name),
					getMachineScaleSetPriority(vmssInfo), getMachineScaleSetOperatingSystem(vmssInfo), machineSizes,
				)
				if err != nil {
					return err
				}

				refreshMapLock.Lock()
				maps.Copy(vmInfoMap, vmssVmInfo)
				refreshMapLock.Unlock()
				return nil
			})
		}
	}
	err = machineInstancesEg.Wait()
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		m.logger.LogAttrs(ctx, slog.LevelError, "Error populating Machine Store", slog.String("err", err.Error()))
		return
	}

	m.machineMapLock.Lock()
	m.MachineSizeMap = machineSizes
	m.MachineMap = vmInfoMap
	m.machineMapLock.Unlock()
	m.logger.LogAttrs(ctx, slog.LevelInfo, "machine store populated",
		slog.Int("numOfMachines", len(vmInfoMap)),
		slog.Int("numOfClusters", len(clusterList)),
	)
}

// getMachineName returns the VM's ComputerName, which Azure populates only
// once the OS is running. VMs in transitional states (provisioning, failed,
// deallocating) are skipped and picked up on the next refresh cycle; emitting
// metrics with a fallback name would cause the instance label to flap when the
// VM reaches a running state.
func (m *MachineStore) getMachineName(vm *armcompute.VirtualMachineScaleSetVM) (string, error) {
	var computerName string
	if vm.Properties != nil && vm.Properties.InstanceView != nil {
		computerName = to.String(vm.Properties.InstanceView.ComputerName)
	}
	if len(computerName) > 0 {
		return strings.ToLower(computerName), nil
	}

	m.logger.Debug("ComputerName unavailable, skipping VM until next refresh", slog.String("resourceName", to.String(vm.Name)))
	return "", fmt.Errorf("ComputerName unavailable")
}

// Based on this logic https://learn.microsoft.com/en-us/azure/virtual-machines/vm-naming-conventions
func (m *MachineStore) getMachineFamilyFromSku(sku string) (string, error) {
	sku = strings.TrimPrefix(sku, "Standard_")
	skuStartsWith := sku[0]

	family, ok := MachineFamilyTypeMap[skuStartsWith]
	if !ok {
		m.logger.Error(ErrMachineFamilyNotFound.Error())
		return "", ErrMachineFamilyNotFound
	}

	return family, nil
}

func getMachineScaleSetPriority(vmss *armcompute.VirtualMachineScaleSet) MachinePriority {
	if vmss.Properties.VirtualMachineProfile.Priority != nil && *vmss.Properties.VirtualMachineProfile.Priority == armcompute.VirtualMachinePriorityTypesSpot {
		return Spot
	}
	return OnDemand
}

func getMachineScaleSetOperatingSystem(vmss *armcompute.VirtualMachineScaleSet) MachineOperatingSystem {
	if vmss.Properties.VirtualMachineProfile.OSProfile.LinuxConfiguration != nil {
		return Linux
	}
	return Windows
}
