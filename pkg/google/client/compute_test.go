package client

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/api/compute/v1"
	"google.golang.org/api/option"
)

func TestCompute_GetMachineType(t *testing.T) {
	tests := map[string]struct {
		handler    http.HandlerFunc
		wantErr    error
		wantRawErr bool // a non-sentinel error, asserted without errors.Is
	}{
		"valid response": {
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"guestCpus": 2, "memoryMb": 4096}`)) //nolint:errcheck
			},
		},
		"transport error passes through unwrapped": {
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusNotFound)
			},
			wantRawErr: true,
		},
		"nil body": {
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`null`)) //nolint:errcheck
			},
			wantErr: ErrNilMachineType,
		},
		"incomplete response, zero GuestCpus": {
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"guestCpus": 0, "memoryMb": 4096}`)) //nolint:errcheck
			},
			wantErr: ErrIncompleteMachineType,
		},
		"incomplete response, zero MemoryMb": {
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"guestCpus": 2, "memoryMb": 0}`)) //nolint:errcheck
			},
			wantErr: ErrIncompleteMachineType,
		},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(test.handler)
			defer server.Close()

			svc, err := compute.NewService(t.Context(), option.WithoutAuthentication(), option.WithEndpoint(server.URL))
			require.NoError(t, err)

			c := newCompute(svc)
			mt, err := c.getMachineType(t.Context(), "project", "zone", "machine-type")

			if test.wantRawErr {
				require.Error(t, err)
				assert.False(t, errors.Is(err, ErrNilMachineType))
				assert.False(t, errors.Is(err, ErrIncompleteMachineType))
				assert.Nil(t, mt)
				return
			}

			if test.wantErr != nil {
				require.Error(t, err)
				assert.True(t, errors.Is(err, test.wantErr))
				assert.Nil(t, mt)
				return
			}

			require.NoError(t, err)
			require.NotNil(t, mt)
			assert.Equal(t, int64(2), mt.GuestCpus)
			assert.Equal(t, int64(4096), mt.MemoryMb)
		})
	}
}

func TestZoneFromScope(t *testing.T) {
	tests := map[string]struct {
		scope string
		want  string
		ok    bool
	}{
		"zone scope":           {scope: "zones/us-central1-a", want: "us-central1-a", ok: true},
		"zone with project":    {scope: "projects/p/zones/us-east1-b", want: "us-east1-b", ok: true},
		"region scope":         {scope: "regions/us-central1"},
		"global scope":         {scope: "global"},
		"empty":                {scope: ""},
		"zones without a name": {scope: "zones/"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok := zoneFromScope(test.scope)
			assert.Equal(t, test.ok, ok)
			assert.Equal(t, test.want, got)
		})
	}
}

func newAggregatedTestCompute(t *testing.T, handler http.HandlerFunc) *Compute {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	svc, err := compute.NewService(t.Context(), option.WithoutAuthentication(), option.WithEndpoint(server.URL))
	require.NoError(t, err)
	return newCompute(svc)
}

func testInstance(name, zone string) *compute.Instance {
	return &compute.Instance{
		Name:        name,
		Zone:        "projects/p/zones/" + zone,
		MachineType: "projects/p/zones/" + zone + "/machineTypes/n1-standard-1",
		Scheduling:  &compute.Scheduling{ProvisioningModel: "STANDARD"},
	}
}

func TestCompute_ListInstancesAggregated(t *testing.T) {
	t.Run("groups instances by zone and keeps empty zones", func(t *testing.T) {
		c := newAggregatedTestCompute(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/projects/p/aggregated/instances", r.URL.Path)
			assert.Equal(t, "true", r.URL.Query().Get("returnPartialSuccess"), "one unreachable zone must not fail the whole listing")
			_ = json.NewEncoder(w).Encode(&compute.InstanceAggregatedList{Items: map[string]compute.InstancesScopedList{
				"zones/us-central1-a": {Instances: []*compute.Instance{testInstance("a1", "us-central1-a"), testInstance("a2", "us-central1-a")}},
				"zones/us-central1-b": {Warning: &compute.InstancesScopedListWarning{Code: "NO_RESULTS_ON_PAGE"}},
			}})
		})

		got, err := c.listInstancesAggregated(t.Context(), "p")
		require.NoError(t, err)
		require.Len(t, got.ByZone, 2)
		require.Len(t, got.ByZone["us-central1-a"], 2)
		assert.Equal(t, "a1", got.ByZone["us-central1-a"][0].Instance)
		assert.Equal(t, "us-central1-a", got.ByZone["us-central1-a"][0].Zone)
		emptyZone, present := got.ByZone["us-central1-b"]
		assert.True(t, present, "a zone without instances must still be reported so its cache can be cleared")
		assert.Empty(t, emptyZone)
		assert.Empty(t, got.Unreachable)
	})

	t.Run("follows page tokens and merges a zone split over pages", func(t *testing.T) {
		calls := 0
		c := newAggregatedTestCompute(t, func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.URL.Query().Get("pageToken") == "" {
				_ = json.NewEncoder(w).Encode(&compute.InstanceAggregatedList{
					NextPageToken: "next",
					Items: map[string]compute.InstancesScopedList{
						"zones/us-central1-a": {Instances: []*compute.Instance{testInstance("a1", "us-central1-a")}},
					},
				})
				return
			}
			assert.Equal(t, "next", r.URL.Query().Get("pageToken"))
			_ = json.NewEncoder(w).Encode(&compute.InstanceAggregatedList{Items: map[string]compute.InstancesScopedList{
				"zones/us-central1-a": {Instances: []*compute.Instance{testInstance("a2", "us-central1-a")}},
				"zones/us-east1-b":    {Instances: []*compute.Instance{testInstance("b1", "us-east1-b")}},
			}})
		})

		got, err := c.listInstancesAggregated(t.Context(), "p")
		require.NoError(t, err)
		assert.Equal(t, 2, calls)
		assert.Len(t, got.ByZone["us-central1-a"], 2)
		assert.Len(t, got.ByZone["us-east1-b"], 1)
	})

	t.Run("reports unreachable zones and withholds their data", func(t *testing.T) {
		c := newAggregatedTestCompute(t, func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(&compute.InstanceAggregatedList{
				Unreachables: []string{"zones/us-east1-b"},
				Items: map[string]compute.InstancesScopedList{
					"zones/us-central1-a": {Instances: []*compute.Instance{testInstance("a1", "us-central1-a")}},
					"zones/us-east1-b":    {Warning: &compute.InstancesScopedListWarning{Code: "UNREACHABLE"}},
					"zones/us-east1-c":    {Warning: &compute.InstancesScopedListWarning{Code: "UNREACHABLE"}},
				},
			})
		})

		got, err := c.listInstancesAggregated(t.Context(), "p")
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"us-east1-b", "us-east1-c"}, got.Unreachable)
		assert.Len(t, got.ByZone, 1)
		assert.Contains(t, got.ByZone, "us-central1-a")
	})

	t.Run("an API error is returned wrapped", func(t *testing.T) {
		c := newAggregatedTestCompute(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		})

		got, err := c.listInstancesAggregated(t.Context(), "p")
		require.ErrorIs(t, err, ErrListInstances)
		assert.Nil(t, got)
	})
}

func TestCompute_ListDisksAggregated(t *testing.T) {
	t.Run("collects zonal disks and ignores regional scopes", func(t *testing.T) {
		c := newAggregatedTestCompute(t, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/projects/p/aggregated/disks", r.URL.Path)
			assert.Equal(t, "true", r.URL.Query().Get("returnPartialSuccess"), "one unreachable zone must not fail the whole listing")
			_ = json.NewEncoder(w).Encode(&compute.DiskAggregatedList{Items: map[string]compute.DisksScopedList{
				"zones/us-central1-a": {Disks: []*compute.Disk{{Name: "d1"}, {Name: "d2"}}},
				"zones/us-central1-b": {Warning: &compute.DisksScopedListWarning{Code: "NO_RESULTS_ON_PAGE"}},
				"regions/us-central1": {Disks: []*compute.Disk{{Name: "regional"}}},
			}})
		})

		got, err := c.listDisksAggregated(t.Context(), "p")
		require.NoError(t, err)
		require.Len(t, got.ByZone["us-central1-a"], 2)
		assert.Contains(t, got.ByZone, "us-central1-b")
		assert.Empty(t, got.ByZone["us-central1-b"])
		assert.NotContains(t, got.ByZone, "us-central1")
		assert.Len(t, got.ByZone, 2)
	})

	t.Run("follows page tokens", func(t *testing.T) {
		c := newAggregatedTestCompute(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("pageToken") == "" {
				_ = json.NewEncoder(w).Encode(&compute.DiskAggregatedList{
					NextPageToken: "next",
					Items:         map[string]compute.DisksScopedList{"zones/us-central1-a": {Disks: []*compute.Disk{{Name: "d1"}}}},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(&compute.DiskAggregatedList{
				Items: map[string]compute.DisksScopedList{"zones/us-central1-a": {Disks: []*compute.Disk{{Name: "d2"}}}},
			})
		})

		got, err := c.listDisksAggregated(t.Context(), "p")
		require.NoError(t, err)
		assert.Len(t, got.ByZone["us-central1-a"], 2)
	})

	t.Run("reports unreachable zones and withholds their data", func(t *testing.T) {
		c := newAggregatedTestCompute(t, func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(&compute.DiskAggregatedList{
				Unreachables: []string{"zones/us-east1-b"},
				Items: map[string]compute.DisksScopedList{
					"zones/us-central1-a": {Disks: []*compute.Disk{{Name: "d1"}}},
					"zones/us-east1-b":    {Warning: &compute.DisksScopedListWarning{Code: "UNREACHABLE"}},
				},
			})
		})

		got, err := c.listDisksAggregated(t.Context(), "p")
		require.NoError(t, err)
		assert.Equal(t, []string{"us-east1-b"}, got.Unreachable)
		assert.NotContains(t, got.ByZone, "us-east1-b")
	})

	t.Run("an API error is returned", func(t *testing.T) {
		c := newAggregatedTestCompute(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		})

		got, err := c.listDisksAggregated(t.Context(), "p")
		require.Error(t, err)
		assert.Nil(t, got)
	})
}
