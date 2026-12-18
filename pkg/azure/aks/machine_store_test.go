package aks

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/compute/armcompute/v8"
	"github.com/Azure/azure-sdk-for-go/sdk/resourcemanager/containerservice/armcontainerservice/v9"
	"github.com/Azure/go-autorest/autorest/to"
	"github.com/grafana/cloudcost-exporter/pkg/azure/client"
	mock_client "github.com/grafana/cloudcost-exporter/pkg/azure/client/mocks"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

var (
	machineStoreTestLogger *slog.Logger = slog.New(slog.NewTextHandler(os.Stdout, nil))
)

func TestPopulateMachineStore(t *testing.T) {
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()

	newFakeMachineStore := func(t *testing.T, cli client.AzureClient) *MachineStore {
		return &MachineStore{
			logger: machineStoreTestLogger,

			azClientWrapper: cli,

			MachineSizeMap: make(map[string]map[string]*armcompute.VirtualMachineSize),
			MachineMap:     make(map[string]*VirtualMachineInfo),
			machineMapLock: &sync.RWMutex{},
		}
	}

	testTable := map[string]struct {
		fakeMachineStore *MachineStore

		listClustersReturn        []*armcontainerservice.ManagedCluster
		listClustersExpectedError error

		listMachineTypesReturn        []*armcompute.VirtualMachineSize
		listMachineTypesExpectedError error

		listVMSSFromRgExpectedReturn []*armcompute.VirtualMachineScaleSet
		listVMSSFromRgExpectedErr    error

		ListVirtualMachineScaleSetsOwnedVmsExpectedReturn []*armcompute.VirtualMachineScaleSetVM
		ListVirtualMachineScaleSetsOwnedVmsExpectedErr    error

		expectedMachineMap      map[string]*VirtualMachineInfo
		expectedMachineSizesMap map[string]map[string]*armcompute.VirtualMachineSize
	}{
		"list clusters error": {
			listClustersReturn:        nil,
			listClustersExpectedError: errors.New("bad list clusters"),
			expectedMachineMap:        map[string]*VirtualMachineInfo{},
			expectedMachineSizesMap:   map[string]map[string]*armcompute.VirtualMachineSize{},
		},

		"cluster does not contain resource group": {
			listClustersReturn: []*armcontainerservice.ManagedCluster{
				{
					Name:       to.StringPtr("clusterName"),
					Location:   to.StringPtr("centralus"),
					Properties: &armcontainerservice.ManagedClusterProperties{},
				},
			},
			listClustersExpectedError: nil,

			listMachineTypesReturn: []*armcompute.VirtualMachineSize{
				{
					Name:           to.StringPtr("Standard_D4s_v3"),
					MemoryInMB:     to.Int32Ptr(100),
					NumberOfCores:  to.Int32Ptr(10),
					OSDiskSizeInMB: to.Int32Ptr(100),
				},
			},
			listMachineTypesExpectedError: nil,

			listVMSSFromRgExpectedReturn: nil,
			listVMSSFromRgExpectedErr:    nil,

			ListVirtualMachineScaleSetsOwnedVmsExpectedReturn: nil,
			ListVirtualMachineScaleSetsOwnedVmsExpectedErr:    nil,

			expectedMachineMap: map[string]*VirtualMachineInfo{},
			expectedMachineSizesMap: map[string]map[string]*armcompute.VirtualMachineSize{
				"centralus": {
					"Standard_D4s_v3": {
						Name:           to.StringPtr("Standard_D4s_v3"),
						MemoryInMB:     to.Int32Ptr(100),
						NumberOfCores:  to.Int32Ptr(10),
						OSDiskSizeInMB: to.Int32Ptr(100),
					},
				},
			},
		},

		"error getting machine types": {
			listClustersReturn: []*armcontainerservice.ManagedCluster{
				{
					Name:       to.StringPtr("clusterName"),
					Location:   to.StringPtr("centralus"),
					Properties: &armcontainerservice.ManagedClusterProperties{NodeResourceGroup: to.StringPtr("rg1")},
				},
			},
			listClustersExpectedError: nil,

			listMachineTypesReturn:        nil,
			listMachineTypesExpectedError: errors.New("bad list machine types"),

			expectedMachineMap:      map[string]*VirtualMachineInfo{},
			expectedMachineSizesMap: map[string]map[string]*armcompute.VirtualMachineSize{},
		},

		"error getting scale sets from resource group": {
			listClustersReturn: []*armcontainerservice.ManagedCluster{
				{
					Name:       to.StringPtr("clusterName"),
					Location:   to.StringPtr("centralus"),
					Properties: &armcontainerservice.ManagedClusterProperties{NodeResourceGroup: to.StringPtr("rg1")},
				},
			},
			listClustersExpectedError: nil,

			listMachineTypesReturn: []*armcompute.VirtualMachineSize{
				{
					Name:           to.StringPtr("Standard_D4s_v3"),
					MemoryInMB:     to.Int32Ptr(100),
					NumberOfCores:  to.Int32Ptr(10),
					OSDiskSizeInMB: to.Int32Ptr(100),
				},
			},
			listMachineTypesExpectedError: nil,

			listVMSSFromRgExpectedReturn: nil,
			listVMSSFromRgExpectedErr:    errors.New("bad vmss from rg"),

			expectedMachineMap: map[string]*VirtualMachineInfo{},
			expectedMachineSizesMap: map[string]map[string]*armcompute.VirtualMachineSize{
				"centralus": {
					"Standard_D4s_v3": {
						Name:           to.StringPtr("Standard_D4s_v3"),
						MemoryInMB:     to.Int32Ptr(100),
						NumberOfCores:  to.Int32Ptr(10),
						OSDiskSizeInMB: to.Int32Ptr(100),
					},
				},
			},
		},

		"error getting vm info from scale sets": {
			listClustersReturn: []*armcontainerservice.ManagedCluster{
				{
					Name:       to.StringPtr("clusterName"),
					Location:   to.StringPtr("centralus"),
					Properties: &armcontainerservice.ManagedClusterProperties{NodeResourceGroup: to.StringPtr("rg1")},
				},
			},
			listClustersExpectedError: nil,

			listMachineTypesReturn: []*armcompute.VirtualMachineSize{
				{
					Name:           to.StringPtr("Standard_D4s_v3"),
					MemoryInMB:     to.Int32Ptr(100),
					NumberOfCores:  to.Int32Ptr(10),
					OSDiskSizeInMB: to.Int32Ptr(100),
				},
			},
			listMachineTypesExpectedError: nil,

			listVMSSFromRgExpectedReturn: []*armcompute.VirtualMachineScaleSet{
				{
					Name:     to.StringPtr("vmssName"),
					Location: to.StringPtr("centralus"),
					Properties: &armcompute.VirtualMachineScaleSetProperties{
						VirtualMachineProfile: &armcompute.VirtualMachineScaleSetVMProfile{
							Priority: (*armcompute.VirtualMachinePriorityTypes)(to.StringPtr("Regular")),
							OSProfile: &armcompute.VirtualMachineScaleSetOSProfile{
								LinuxConfiguration: &armcompute.LinuxConfiguration{},
							},
						},
					},
				},
			},
			listVMSSFromRgExpectedErr: nil,

			ListVirtualMachineScaleSetsOwnedVmsExpectedReturn: nil,
			ListVirtualMachineScaleSetsOwnedVmsExpectedErr:    errors.New("bad vmss owned VMs"),

			expectedMachineMap: map[string]*VirtualMachineInfo{},
			expectedMachineSizesMap: map[string]map[string]*armcompute.VirtualMachineSize{
				"centralus": {
					"Standard_D4s_v3": {
						Name:           to.StringPtr("Standard_D4s_v3"),
						MemoryInMB:     to.Int32Ptr(100),
						NumberOfCores:  to.Int32Ptr(10),
						OSDiskSizeInMB: to.Int32Ptr(100),
					},
				},
			},
		},

		"base case": {
			listClustersReturn: []*armcontainerservice.ManagedCluster{
				{
					Name:       to.StringPtr("clusterName"),
					Location:   to.StringPtr("centralus"),
					Properties: &armcontainerservice.ManagedClusterProperties{NodeResourceGroup: to.StringPtr("rg1")},
				},
			},
			listClustersExpectedError: nil,

			listMachineTypesReturn: []*armcompute.VirtualMachineSize{
				{
					Name:           to.StringPtr("Standard_D4s_v3"),
					MemoryInMB:     to.Int32Ptr(100),
					NumberOfCores:  to.Int32Ptr(10),
					OSDiskSizeInMB: to.Int32Ptr(100),
				},
			},
			listMachineTypesExpectedError: nil,

			listVMSSFromRgExpectedReturn: []*armcompute.VirtualMachineScaleSet{
				{
					Name:     to.StringPtr("vmssName"),
					Location: to.StringPtr("centralus"),
					Properties: &armcompute.VirtualMachineScaleSetProperties{
						VirtualMachineProfile: &armcompute.VirtualMachineScaleSetVMProfile{
							Priority: (*armcompute.VirtualMachinePriorityTypes)(to.StringPtr("Regular")),
							OSProfile: &armcompute.VirtualMachineScaleSetOSProfile{
								LinuxConfiguration: &armcompute.LinuxConfiguration{},
							},
						},
					},
				},
			},
			listVMSSFromRgExpectedErr: nil,

			ListVirtualMachineScaleSetsOwnedVmsExpectedReturn: []*armcompute.VirtualMachineScaleSetVM{
				{
					Location: to.StringPtr("centralus"),
					Properties: &armcompute.VirtualMachineScaleSetVMProperties{
						InstanceView: &armcompute.VirtualMachineScaleSetVMInstanceView{
							ComputerName: to.StringPtr("vmName"),
						},
						VMID: to.StringPtr("vmId"),
					},
					SKU: &armcompute.SKU{
						Name: to.StringPtr("Standard_D4s_v3"),
					},
				},
			},
			ListVirtualMachineScaleSetsOwnedVmsExpectedErr: nil,

			expectedMachineMap: map[string]*VirtualMachineInfo{
				"vmId": {
					Name:           "vmname",
					Id:             "vmId",
					Region:         "centralus",
					OwningVMSS:     "vmssName",
					OwningCluster:  "clusterName",
					MachineTypeSku: "Standard_D4s_v3",
					MachineFamily:  "General purpose",
					Priority:       OnDemand,
					NumOfCores:     10,
					MemoryInMiB:    100,
					OsDiskSizeInMB: 100,
				},
			},
			expectedMachineSizesMap: map[string]map[string]*armcompute.VirtualMachineSize{
				"centralus": {
					"Standard_D4s_v3": {
						Name:           to.StringPtr("Standard_D4s_v3"),
						MemoryInMB:     to.Int32Ptr(100),
						NumberOfCores:  to.Int32Ptr(10),
						OSDiskSizeInMB: to.Int32Ptr(100),
					},
				},
			},
		},
	}

	for name, tc := range testTable {
		t.Run(name, func(t *testing.T) {
			azClientWrapper := mock_client.NewMockAzureClient(ctrl)

			ms := newFakeMachineStore(t, azClientWrapper)
			if name == "base case" {
				ms.MachineMap["old-vm"] = &VirtualMachineInfo{Id: "old-vm"}
				ms.MachineSizeMap["westus"] = nil
			}

			azClientWrapper.EXPECT().ListClustersInSubscription(gomock.Any()).AnyTimes().Return(tc.listClustersReturn, tc.listClustersExpectedError)
			azClientWrapper.EXPECT().ListMachineTypesByLocation(gomock.Any(), gomock.Any()).AnyTimes().Return(tc.listMachineTypesReturn, tc.listMachineTypesExpectedError)
			azClientWrapper.EXPECT().ListVirtualMachineScaleSetsFromResourceGroup(gomock.Any(), gomock.Any()).AnyTimes().Return(tc.listVMSSFromRgExpectedReturn, tc.listVMSSFromRgExpectedErr)
			azClientWrapper.EXPECT().ListVirtualMachineScaleSetsOwnedVms(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes().Return(tc.ListVirtualMachineScaleSetsOwnedVmsExpectedReturn, tc.ListVirtualMachineScaleSetsOwnedVmsExpectedErr)

			ms.PopulateMachineStore(t.Context())

			assert.Equal(t, tc.expectedMachineMap, ms.MachineMap)
			assert.Equal(t, tc.expectedMachineSizesMap, ms.MachineSizeMap)
		})
	}

}

func TestPopulateMachineStoreKeepsInventoryOnTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		azureClient := mock_client.NewMockAzureClient(gomock.NewController(t))
		previousVM := &VirtualMachineInfo{Id: "old-vm", Region: "westus"}
		store := &MachineStore{
			logger:            machineStoreTestLogger,
			azClientWrapper:   azureClient,
			MachineMap:        map[string]*VirtualMachineInfo{previousVM.Id: previousVM},
			MachineSizeMap:    map[string]map[string]*armcompute.VirtualMachineSize{"westus": {}},
			machineMapLock:    &sync.RWMutex{},
			initialPopulation: make(chan struct{}),
		}

		clusters := make([]*armcontainerservice.ManagedCluster, ConcurrentGoroutineLimit)
		for i := range clusters {
			clusters[i] = &armcontainerservice.ManagedCluster{
				Name:       to.StringPtr("cluster"),
				Location:   to.StringPtr("centralus"),
				Properties: &armcontainerservice.ManagedClusterProperties{NodeResourceGroup: to.StringPtr("rg")},
			}
		}
		scaleSet := &armcompute.VirtualMachineScaleSet{
			Name: to.StringPtr("vmss"),
			Properties: &armcompute.VirtualMachineScaleSetProperties{
				VirtualMachineProfile: &armcompute.VirtualMachineScaleSetVMProfile{OSProfile: &armcompute.VirtualMachineScaleSetOSProfile{}},
			},
		}
		listingScaleSets := make(chan struct{}, len(clusters))
		releaseScaleSets := make(chan struct{})
		listingVMs := make(chan struct{}, len(clusters))
		azureClient.EXPECT().ListClustersInSubscription(gomock.Any()).Return(clusters, nil)
		azureClient.EXPECT().ListMachineTypesByLocation(gomock.Any(), "centralus").Return(nil, nil)
		azureClient.EXPECT().ListVirtualMachineScaleSetsFromResourceGroup(gomock.Any(), "rg").Times(len(clusters)).
			DoAndReturn(func(context.Context, string) ([]*armcompute.VirtualMachineScaleSet, error) {
				listingScaleSets <- struct{}{}
				<-releaseScaleSets
				return []*armcompute.VirtualMachineScaleSet{scaleSet}, nil
			})
		azureClient.EXPECT().ListVirtualMachineScaleSetsOwnedVms(gomock.Any(), "rg", "vmss").Times(len(clusters)).
			DoAndReturn(func(ctx context.Context, _, _ string) ([]*armcompute.VirtualMachineScaleSetVM, error) {
				listingVMs <- struct{}{}
				<-ctx.Done()
				return nil, ctx.Err()
			})

		start := time.Now()
		go store.PopulateMachineStore(t.Context())
		synctest.Wait()
		assert.Len(t, listingScaleSets, len(clusters))
		assert.Equal(t, []*VirtualMachineInfo{previousVM}, store.GetListOfVmsForSubscription())
		assert.Equal(t, []string{"westus"}, store.GetRegions())
		store.PopulateMachineStore(t.Context())
		close(releaseScaleSets)
		synctest.Wait()
		assert.Len(t, listingVMs, len(clusters))

		<-store.Done()
		assert.Equal(t, 4*time.Minute, time.Since(start))
		assert.Equal(t, []*VirtualMachineInfo{previousVM}, store.GetListOfVmsForSubscription())
		assert.Equal(t, []string{"westus"}, store.GetRegions())
	})
}

func TestGetListOfVmsForSubscription(t *testing.T) {
	fakeMachineStore := &MachineStore{
		MachineMap:     make(map[string]*VirtualMachineInfo),
		machineMapLock: &sync.RWMutex{},
	}
	fakeMachineStore.MachineMap["vm1"] = &VirtualMachineInfo{
		Name: "vm1",
	}
	fakeMachineStore.MachineMap["vm2"] = &VirtualMachineInfo{
		Name: "vm2",
	}

	testTable := map[string]struct {
		expectedNames []string
	}{
		"base_case": {
			expectedNames: []string{"vm1", "vm2"},
		},
	}

	for name, tc := range testTable {
		t.Run(name, func(t *testing.T) {
			vmList := fakeMachineStore.GetListOfVmsForSubscription()
			var vmNameList []string

			for _, v := range vmList {
				vmNameList = append(vmNameList, v.Name)
			}

			assert.ElementsMatch(t, tc.expectedNames, vmNameList)
		})
	}
}

func TestGetMachineScaleSetPriority(t *testing.T) {
	testTable := map[string]struct {
		vmssObject       *armcompute.VirtualMachineScaleSet
		expectedPriority string
	}{
		"spot": {
			vmssObject: &armcompute.VirtualMachineScaleSet{
				Properties: &armcompute.VirtualMachineScaleSetProperties{
					VirtualMachineProfile: &armcompute.VirtualMachineScaleSetVMProfile{
						Priority: (*armcompute.VirtualMachinePriorityTypes)(to.StringPtr("Spot")),
					},
				},
			},
			expectedPriority: "spot",
		},
		"on demand": {
			vmssObject: &armcompute.VirtualMachineScaleSet{
				Properties: &armcompute.VirtualMachineScaleSetProperties{
					VirtualMachineProfile: &armcompute.VirtualMachineScaleSetVMProfile{
						Priority: (*armcompute.VirtualMachinePriorityTypes)(to.StringPtr("Regular")),
					},
				},
			},
			expectedPriority: "ondemand",
		},
	}

	for name, tc := range testTable {
		t.Run(name, func(t *testing.T) {
			priority := getMachineScaleSetPriority(tc.vmssObject)
			assert.Equal(t, tc.expectedPriority, priority.String())
		})
	}
}

func TestGetMachineScaleSetOperatingSystem(t *testing.T) {
	testTable := map[string]struct {
		vmssObject *armcompute.VirtualMachineScaleSet
		expectedOs MachineOperatingSystem
	}{
		"base case": {
			vmssObject: &armcompute.VirtualMachineScaleSet{
				Properties: &armcompute.VirtualMachineScaleSetProperties{
					VirtualMachineProfile: &armcompute.VirtualMachineScaleSetVMProfile{
						OSProfile: &armcompute.VirtualMachineScaleSetOSProfile{
							LinuxConfiguration: &armcompute.LinuxConfiguration{
								ProvisionVMAgent: to.BoolPtr(true),
							},
						},
					},
				},
			},
			expectedOs: Linux,
		},
		"windows case": {
			vmssObject: &armcompute.VirtualMachineScaleSet{
				Properties: &armcompute.VirtualMachineScaleSetProperties{
					VirtualMachineProfile: &armcompute.VirtualMachineScaleSetVMProfile{
						OSProfile: &armcompute.VirtualMachineScaleSetOSProfile{},
					},
				},
			},
			expectedOs: Windows,
		},
	}

	for name, tc := range testTable {
		t.Run(name, func(t *testing.T) {
			os := getMachineScaleSetOperatingSystem(tc.vmssObject)
			assert.Equal(t, tc.expectedOs, os)
		})
	}
}

func TestGetMachineName(t *testing.T) {
	fakeMachineStore := &MachineStore{
		logger: slog.Default(),
	}
	testTable := map[string]struct {
		vmObject     *armcompute.VirtualMachineScaleSetVM
		expectedName string
		expectedErr  bool
	}{
		"name exists": {
			vmObject: &armcompute.VirtualMachineScaleSetVM{
				Properties: &armcompute.VirtualMachineScaleSetVMProperties{
					InstanceView: &armcompute.VirtualMachineScaleSetVMInstanceView{
						ComputerName: to.StringPtr("aks-vmss-machine"),
					},
				},
			},
			expectedName: "aks-vmss-machine",
			expectedErr:  false,
		},
		"name is uppercase": {
			vmObject: &armcompute.VirtualMachineScaleSetVM{
				Properties: &armcompute.VirtualMachineScaleSetVMProperties{
					InstanceView: &armcompute.VirtualMachineScaleSetVMInstanceView{
						ComputerName: to.StringPtr("AKS-VMSS-machine"),
					},
				},
			},
			expectedName: "aks-vmss-machine",
			expectedErr:  false,
		},
		"instanceView nil, skipped": {
			vmObject: &armcompute.VirtualMachineScaleSetVM{
				Name: to.StringPtr("aks-nodepool1-xxxxx-vmss_0"),
				Properties: &armcompute.VirtualMachineScaleSetVMProperties{
					InstanceView: nil,
				},
			},
			expectedName: "",
			expectedErr:  true,
		},
		"ComputerName empty, skipped": {
			vmObject: &armcompute.VirtualMachineScaleSetVM{
				Name: to.StringPtr("aks-nodepool1-xxxxx-vmss_0"),
				Properties: &armcompute.VirtualMachineScaleSetVMProperties{
					InstanceView: &armcompute.VirtualMachineScaleSetVMInstanceView{},
				},
			},
			expectedName: "",
			expectedErr:  true,
		},
		"Properties nil, skipped": {
			vmObject: &armcompute.VirtualMachineScaleSetVM{
				Name: to.StringPtr("aks-nodepool1-xxxxx-vmss_0"),
			},
			expectedName: "",
			expectedErr:  true,
		},
	}

	for name, tc := range testTable {
		t.Run(name, func(t *testing.T) {
			machineName, err := fakeMachineStore.getMachineName(tc.vmObject)

			if tc.expectedErr {
				assert.NotNil(t, err)
			}

			assert.Equal(t, tc.expectedName, machineName)
		})
	}
}

func TestGetMachineFamily(t *testing.T) {
	fakeMachineStore := &MachineStore{
		logger: slog.Default(),
	}
	testTable := map[string]struct {
		skuName        string
		expectedFamily string
		expectedErr    bool
	}{
		"General Purpose": {
			skuName:        "D5v2",
			expectedFamily: "General purpose",
			expectedErr:    false,
		},
		"General Purpose - standard": {
			skuName:        "Standard_D16_v3",
			expectedFamily: "General purpose",
			expectedErr:    false,
		},
		"Memory Optimized": {
			skuName:        "M416ms_v2",
			expectedFamily: "Memory optimized",
			expectedErr:    false,
		},
		"GPU Accelerated": {
			skuName:        "NC4as_T4_v3",
			expectedFamily: "GPU accelerated",
			expectedErr:    false,
		},
	}

	for name, tc := range testTable {
		t.Run(name, func(t *testing.T) {
			machineFamily, err := fakeMachineStore.getMachineFamilyFromSku(tc.skuName)
			if tc.expectedErr {
				assert.NotNil(t, err)
			}

			assert.Equal(t, tc.expectedFamily, machineFamily)
		})
	}
}
