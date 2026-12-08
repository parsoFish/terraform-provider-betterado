//go:build all || location

package location

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/location"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

func init() {
	// Keep the settle loops short in unit tests.
	serviceDefinitionSettleTimeout = 15 * time.Second
}

// serviceDefinitionFake is an in-memory registry behind the location client.
// staleReads is how many reads right after a write still answer with the state
// before the write.
type serviceDefinitionFake struct {
	location.Client

	mu         sync.Mutex
	current    map[string]*location.ServiceDefinition
	previous   map[string]*location.ServiceDefinition
	staleReads int
	staleLeft  int
	patches    []map[string]interface{}
	getErr     error
	patchErr   error
	deleted    []string
	previews   []*bool
}

func newServiceDefinitionFake() *serviceDefinitionFake {
	return &serviceDefinitionFake{
		current:  map[string]*location.ServiceDefinition{},
		previous: map[string]*location.ServiceDefinition{},
	}
}

func (f *serviceDefinitionFake) put(def location.ServiceDefinition) {
	key := serviceDefinitionID(*def.ServiceType, *def.Identifier)
	f.current[key] = &def
}

func (f *serviceDefinitionFake) UpdateServiceDefinitions(_ context.Context, args location.UpdateServiceDefinitionsArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.patchErr != nil {
		return f.patchErr
	}
	for _, item := range *args.ServiceDefinitions.Value {
		raw, err := json.Marshal(item)
		if err != nil {
			return err
		}
		var asMap map[string]interface{}
		if err := json.Unmarshal(raw, &asMap); err != nil {
			return err
		}
		f.patches = append(f.patches, asMap)
		var def location.ServiceDefinition
		if err := json.Unmarshal(raw, &def); err != nil {
			return err
		}
		// The service accepts these two on a write and never serves them.
		def.Status, def.InheritLevel = nil, nil
		key := serviceDefinitionID(*def.ServiceType, *def.Identifier)
		if old, ok := f.current[key]; ok {
			f.previous[key] = old
			def = serviceDefinitionFakeMerge(*old, def, asMap)
		} else {
			f.previous[key] = nil
		}
		f.current[key] = &def
		f.staleLeft = f.staleReads
	}
	return nil
}

// serviceDefinitionFakeMerge applies a PATCH the way the service does: scalars
// replace, a mapping with a null location is removed, others are upserted.
func serviceDefinitionFakeMerge(old, patch location.ServiceDefinition, raw map[string]interface{}) location.ServiceDefinition {
	merged := old
	if patch.DisplayName != nil {
		merged.DisplayName = patch.DisplayName
	}
	if patch.Description != nil {
		merged.Description = patch.Description
	}
	if patch.RelativePath != nil {
		merged.RelativePath = patch.RelativePath
	}
	if patch.Properties != nil {
		merged.Properties = patch.Properties
	}
	byMoniker := map[string]string{}
	if old.LocationMappings != nil {
		for _, m := range *old.LocationMappings {
			byMoniker[*m.AccessMappingMoniker] = *m.Location
		}
	}
	if wire, ok := raw["locationMappings"].([]interface{}); ok {
		for _, item := range wire {
			entry := item.(map[string]interface{})
			moniker := entry["accessMappingMoniker"].(string)
			if entry["location"] == nil {
				delete(byMoniker, moniker)
				continue
			}
			byMoniker[moniker] = entry["location"].(string)
		}
	}
	mappings := []location.LocationMapping{}
	for moniker, loc := range byMoniker {
		moniker, loc := moniker, loc
		mappings = append(mappings, location.LocationMapping{AccessMappingMoniker: &moniker, Location: &loc})
	}
	merged.LocationMappings = &mappings
	return merged
}

func (f *serviceDefinitionFake) GetServiceDefinition(_ context.Context, args location.GetServiceDefinitionArgs) (*location.ServiceDefinition, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.previews = append(f.previews, args.PreviewFaultIn)
	if f.getErr != nil {
		return nil, f.getErr
	}
	key := serviceDefinitionID(*args.ServiceType, *args.Identifier)
	if f.staleLeft > 0 {
		f.staleLeft--
		if old, ok := f.previous[key]; ok {
			return old, nil // nil before the first write: the JSON null the service answers
		}
	}
	return f.current[key], nil
}

func (f *serviceDefinitionFake) GetServiceDefinitions(_ context.Context, args location.GetServiceDefinitionsArgs) (*[]location.ServiceDefinition, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.getErr != nil {
		return nil, f.getErr
	}
	out := []location.ServiceDefinition{}
	for _, def := range f.current {
		if args.ServiceType == nil || *def.ServiceType == *args.ServiceType {
			out = append(out, *def)
		}
	}
	return &out, nil
}

func (f *serviceDefinitionFake) DeleteServiceDefinition(_ context.Context, args location.DeleteServiceDefinitionArgs) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := serviceDefinitionID(*args.ServiceType, *args.Identifier)
	f.deleted = append(f.deleted, key)
	f.previous[key] = f.current[key]
	delete(f.current, key)
	f.staleLeft = f.staleReads
	return nil
}

func serviceDefinitionHTTPError(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func serviceDefinitionStr(s string) *string { return &s }

func serviceDefinitionAgg(f *serviceDefinitionFake) *client.AggregatedClient {
	return &client.AggregatedClient{LocationClient: f}
}

func serviceDefinitionResourceFor(t *testing.T, f *serviceDefinitionFake) (*ServiceDefinitionResource, resource.SchemaResponse) {
	t.Helper()
	r := NewServiceDefinitionResource().(*ServiceDefinitionResource)
	var cfg resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: serviceDefinitionAgg(f)}, &cfg)
	require.False(t, cfg.Diagnostics.HasError(), "%v", cfg.Diagnostics)
	var sr resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &sr)
	require.False(t, sr.Diagnostics.HasError(), "%v", sr.Diagnostics)
	return r, sr
}

func serviceDefinitionNullModel() serviceDefinitionModel {
	mappings := mustServiceDefinitionSet(nil)
	return serviceDefinitionModel{
		ID: nullStr(), ServiceType: nullStr(), Identifier: nullStr(), DisplayName: nullStr(), Description: nullStr(),
		RelativeToSetting: nullStr(), RelativePath: nullStr(), ToolID: nullStr(), ServiceOwner: nullStr(),
		InheritLevel: nullStr(), Status: nullStr(), ParentServiceType: nullStr(), ParentIdentifier: nullStr(),
		LocationMappings: mappings, Properties: nullMap(), ResourceVersion: nullInt(), MinVersion: nullStr(), MaxVersion: nullStr(), ReleasedVersion: nullStr(),
	}
}

func serviceDefinitionRawFor(t *testing.T, sr resource.SchemaResponse, m serviceDefinitionModel) tftypes.Value {
	t.Helper()
	st := tfsdk.State{Schema: sr.Schema, Raw: tftypes.NewValue(sr.Schema.Type().TerraformType(context.Background()), nil)}
	require.False(t, st.Set(context.Background(), &m).HasError())
	return st.Raw
}

func serviceDefinitionIdentifier() uuid.UUID {
	return uuid.MustParse("11111111-2222-3333-4444-555555555555")
}

func serviceDefinitionHTTPNotFound() error { return serviceDefinitionHTTPError(http.StatusNotFound) }
