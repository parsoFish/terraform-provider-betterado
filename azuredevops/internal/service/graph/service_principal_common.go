package graph

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// servicePrincipalString is the value of an optional API string: null when the
// service did not return it, so an attribute it never fills reads as unset and
// not as an empty string.
func servicePrincipalString(s *string) types.String {
	if s == nil {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// servicePrincipalBool is the value of an optional API boolean: null when the
// service did not return it.
func servicePrincipalBool(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}

// servicePrincipalStorageKey returns the storage key (the service principal's
// UUID inside the organisation) of the subject with the given descriptor.
func servicePrincipalStorageKey(ctx context.Context, clients *client.AggregatedClient, descriptor *string) (types.String, error) {
	if descriptor == nil || *descriptor == "" {
		return types.StringNull(), fmt.Errorf("the service principal has no descriptor to look up the storage key of")
	}
	key, err := clients.GraphClient.GetStorageKey(ctx, graph.GetStorageKeyArgs{
		SubjectDescriptor: descriptor,
	})
	if err != nil {
		return types.StringNull(), fmt.Errorf("getting the storage key of service principal %q: %w", *descriptor, err)
	}
	if key == nil || key.Value == nil {
		return types.StringNull(), fmt.Errorf("no storage key returned for service principal %q", *descriptor)
	}
	return types.StringValue(key.Value.String()), nil
}
