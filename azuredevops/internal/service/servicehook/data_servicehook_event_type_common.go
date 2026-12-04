package servicehook

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// eventTypeFields are the attributes the event type data sources share: what
// one event type of a publisher is, and which inputs it takes.
func eventTypeFields() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"name":        schema.StringAttribute{Computed: true, Description: "The localized name of the event type."},
		"description": schema.StringAttribute{Computed: true, Description: "The localized description of the event type."},
		"supported_resource_versions": schema.ListAttribute{
			Computed: true, ElementType: types.StringType,
			Description: "The versions of the event's resource payload.",
		},
		"input_descriptors": schema.ListNestedAttribute{
			Computed:     true,
			Description:  "The inputs of the event type, such as `branch`: the keys a subscription can set in its `publisher_inputs`.",
			NestedObject: schema.NestedAttributeObject{Attributes: publishersInputDescriptorAttributes()},
		},
	}
}

// flattenEventType turns one event type of the API into the model the event
// type data sources return.
func flattenEventType(ctx context.Context, e servicehooks.EventTypeDescriptor) (publishersEventTypeModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	inputs, d := publishersFlattenInputDescriptors(ctx, e.InputDescriptors)
	diags.Append(d...)
	versions, d := types.ListValueFrom(ctx, types.StringType, publishersDerefStrings(e.SupportedResourceVersions))
	diags.Append(d...)
	return publishersEventTypeModel{
		ID:                        publishersOptString(e.Id),
		Name:                      publishersOptString(e.Name),
		Description:               publishersOptString(e.Description),
		SupportedResourceVersions: versions,
		InputDescriptors:          inputs,
	}, diags
}

// eventTypeHooksClient picks the client of the host that serves the publisher.
func eventTypeHooksClient(c *client.AggregatedClient, publisherID, datasource string) (servicehooks.Client, error) {
	if c == nil {
		return nil, fmt.Errorf("%s data source: provider client not configured", datasource)
	}
	return hooksClientFor(c, publisherID)
}
