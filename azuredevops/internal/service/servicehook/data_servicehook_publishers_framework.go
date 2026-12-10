package servicehook

import (
	"context"
	"crypto/sha1" //nolint:gosec // an identifier for the filters, not a security measure
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*servicehookPublishersDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*servicehookPublishersDataSource)(nil)
)

// NewServicehookPublishersDataSource returns the framework data source for
// betterado_servicehook_publishers.
func NewServicehookPublishersDataSource() datasource.DataSource {
	return &servicehookPublishersDataSource{}
}

// servicehookPublishersDataSource lists the service hooks publishers with their
// event types and input descriptors.
type servicehookPublishersDataSource struct {
	client *client.AggregatedClient
}

func (d *servicehookPublishersDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_servicehook_publishers"
}

func (d *servicehookPublishersDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the service hooks publishers, with the event types they support and the input descriptors of both. " +
			"The organisation host and the release host each serve their own publishers (`rm`, `azurecontainerregistry` and `dockerhub` " +
			"are served by the release host); the data source returns the union, ordered by id. " +
			"Setting `publisher_ids` or `publisher_inputs` runs the service's publishers query instead of the plain listing.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "An identifier of the filters the data source ran with.",
			},
			"publisher_ids": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Restrict the result to these publisher ids, for example `tfs`.",
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"publisher_inputs": schema.MapAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Filter by publisher inputs, for example `projectId`: the service evaluates the publishers' input descriptors against them.",
				Validators:  []validator.Map{mapvalidator.KeysAre(stringvalidator.LengthAtLeast(1))},
			},
			"publishers": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The publishers, ordered by id.",
				NestedObject: schema.NestedAttributeObject{Attributes: publishersAttributes()},
			},
		},
	}
}

func (d *servicehookPublishersDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *servicehookPublishersDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_servicehook_publishers data source: provider client not configured")
		return
	}
	var model publishersDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var ids []string
	if !model.PublisherIDs.IsNull() && !model.PublisherIDs.IsUnknown() {
		resp.Diagnostics.Append(model.PublisherIDs.ElementsAs(ctx, &ids, false)...)
	}
	inputs, diags := stringMapFrom(ctx, model.PublisherInputs)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	sort.Strings(ids)

	publishers, err := publishersListAll(ctx, d.client, ids, inputs)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	model.ID = types.StringValue(publishersFilterID(ids, inputs))
	model.Publishers, diags = publishersFlattenList(ctx, publishers)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// publishersListAll collects the publishers of the organisation host and of the
// release host. A publisher served by both is returned once, from the
// organisation host. With a filter it runs the publishers query on each host,
// without one it lists them. The result is ordered by publisher id.
func publishersListAll(ctx context.Context, c *client.AggregatedClient, ids []string, inputs map[string]string) ([]servicehooks.Publisher, error) {
	if c.ServiceHooksClient == nil {
		return nil, fmt.Errorf("provider has no service hooks client")
	}
	hosts := []struct {
		name   string
		client servicehooks.Client
	}{{"organisation", c.ServiceHooksClient}}
	if c.ServiceHooksReleaseClient != nil {
		hosts = append(hosts, struct {
			name   string
			client servicehooks.Client
		}{"release", c.ServiceHooksReleaseClient})
	}

	seen := map[string]struct{}{}
	var out []servicehooks.Publisher
	for _, host := range hosts {
		found, err := publishersOf(ctx, c, host.client, ids, inputs)
		if err != nil {
			return nil, fmt.Errorf("reading the publishers of the %s host: %w", host.name, err)
		}
		for _, p := range found {
			if p.Id == nil {
				continue
			}
			if _, dup := seen[*p.Id]; dup {
				continue
			}
			seen[*p.Id] = struct{}{}
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return *out[i].Id < *out[j].Id })
	return out, nil
}

func publishersOf(ctx context.Context, c *client.AggregatedClient, hooks servicehooks.Client, ids []string, inputs map[string]string) ([]servicehooks.Publisher, error) {
	if len(ids) == 0 && len(inputs) == 0 {
		listed, err := hooks.ListPublishers(ctx, servicehooks.ListPublishersArgs{})
		if err != nil {
			return nil, err
		}
		if listed == nil {
			return nil, nil
		}
		return *listed, nil
	}
	query := &servicehooks.PublishersQuery{}
	if len(ids) > 0 {
		query.PublisherIds = &ids
	}
	if len(inputs) > 0 {
		query.PublisherInputs = &inputs
	}
	result, err := hooks.QueryPublishers(ctx, servicehooks.QueryPublishersArgs{Query: query})
	if err != nil {
		return nil, err
	}
	if result == nil || result.Results == nil {
		return nil, nil
	}
	return *result.Results, nil
}

// publishersFilterID is a stable identifier for a set of filters.
func publishersFilterID(ids []string, inputs map[string]string) string {
	keys := make([]string, 0, len(inputs))
	for k := range inputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha1.New() //nolint:gosec // see the import
	fmt.Fprintf(h, "ids=%q", ids)
	for _, k := range keys {
		fmt.Fprintf(h, ";%q=%q", k, inputs[k])
	}
	return fmt.Sprintf("servicehook-publishers-%x", h.Sum(nil))
}

func publishersFlattenList(ctx context.Context, publishers []servicehooks.Publisher) ([]publishersItemModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := make([]publishersItemModel, 0, len(publishers))
	for _, p := range publishers {
		inputs, d := publishersFlattenInputDescriptors(ctx, p.InputDescriptors)
		diags.Append(d...)
		events := make([]publishersEventTypeModel, 0)
		if p.SupportedEvents != nil {
			for _, e := range *p.SupportedEvents {
				eventInputs, d := publishersFlattenInputDescriptors(ctx, e.InputDescriptors)
				diags.Append(d...)
				versions, d := types.ListValueFrom(ctx, types.StringType, publishersDerefStrings(e.SupportedResourceVersions))
				diags.Append(d...)
				events = append(events, publishersEventTypeModel{
					ID:                        publishersOptString(e.Id),
					Name:                      publishersOptString(e.Name),
					Description:               publishersOptString(e.Description),
					SupportedResourceVersions: versions,
					InputDescriptors:          eventInputs,
				})
			}
		}
		out = append(out, publishersItemModel{
			ID:                  publishersOptString(p.Id),
			Name:                publishersOptString(p.Name),
			Description:         publishersOptString(p.Description),
			ServiceInstanceType: publishersOptString(p.ServiceInstanceType),
			InputDescriptors:    inputs,
			SupportedEvents:     events,
		})
	}
	return out, diags
}
