package servicehook

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookPublisherDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookPublisherDataSource)(nil)
)

// NewServicehookPublisherDataSource returns the framework data source for
// betterado_servicehook_publisher.
func NewServicehookPublisherDataSource() datasource.DataSource {
	return &servicehookPublisherDataSource{}
}

// servicehookPublisherDataSource reads one service hooks publisher with its
// event types and input descriptors.
type servicehookPublisherDataSource struct {
	client *client.AggregatedClient
}

func (d *servicehookPublisherDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_publisher"
}

func (d *servicehookPublisherDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := publishersAttributes()
	attributes["id"] = schema.StringAttribute{
		Required:    true,
		Description: "The identifier of the publisher, for example `tfs`.",
		Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	resp.Schema = schema.Schema{
		Description: "Reads one service hooks publisher by id, with the event types it supports and the input descriptors of both. " +
			"The `rm`, `azurecontainerregistry` and `dockerhub` publishers are served by the release host, every other one by the organisation host.",
		Attributes: attributes,
	}
}

func (d *servicehookPublisherDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *servicehookPublisherDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_publisher data source: provider client not configured")
		return
	}
	var id types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	publisher, err := getPublisher(ctx, d.client, id.ValueString())
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Publisher not found", fmt.Sprintf("no service hooks publisher with id %q", id.ValueString()))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading servicehook publisher %q: %s", id.ValueString(), err))
		return
	}

	if publisher == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("the service returned no publisher %q", id.ValueString()))
		return
	}

	flattened, diags := publishersFlattenList(ctx, []servicehooks.Publisher{*publisher})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &flattened[0])...)
}

// getPublisher reads a publisher by id from the host that serves it: the
// release host for the release publishers, the organisation host for every
// other one. A publisher that host does not know is asked of the other host, so
// that a publisher served by only one of them is found either way. The host
// that serves a publisher is the one that lists its events (the organisation
// host also answers for `rm`, with none).
func getPublisher(ctx context.Context, c *client.AggregatedClient, id string) (*servicehooks.Publisher, error) {
	if c.ServiceHooksClient == nil {
		return nil, fmt.Errorf("provider has no service hooks client")
	}
	first, second := c.ServiceHooksClient, c.ServiceHooksReleaseClient
	if usesReleaseHost(id) && c.ServiceHooksReleaseClient != nil {
		first, second = c.ServiceHooksReleaseClient, c.ServiceHooksClient
	}

	args := servicehooks.GetPublisherArgs{PublisherId: &id}
	publisher, err := first.GetPublisher(ctx, args)
	if err == nil || !utils.ResponseWasNotFound(err) || second == nil {
		return publisher, err
	}
	other, otherErr := second.GetPublisher(ctx, args)
	if otherErr != nil {
		if utils.ResponseWasNotFound(otherErr) {
			return nil, err // gone on both hosts: report the first host's 404
		}
		return nil, otherErr
	}
	return other, nil
}
