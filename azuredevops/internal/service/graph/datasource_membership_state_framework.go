package graph

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	graphapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSource = &membershipStateDataSource{}

// membershipStateDataSource is the terraform-plugin-framework data source for
// betterado_membership_state: whether a subject is active or inactive.
type membershipStateDataSource struct {
	client *client.AggregatedClient
}

// NewMembershipStateDataSource returns a new framework data source for betterado_membership_state.
func NewMembershipStateDataSource() datasource.DataSource {
	return &membershipStateDataSource{}
}

type membershipStateDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	Descriptor types.String `tfsdk:"descriptor"`
	Active     types.Bool   `tfsdk:"active"`
}

func (d *membershipStateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_membership_state"
}

func (d *membershipStateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reports whether an Azure DevOps subject (user, group or scope) is active or inactive.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The descriptor of the subject (used as the data source ID).",
			},
			"descriptor": schema.StringAttribute{
				Required:    true,
				Description: "The descriptor of the subject (user, group, scope) to check the state of.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"active": schema.BoolAttribute{
				Computed:    true,
				Description: "True when the subject's membership is active.",
			},
		},
	}
}

func (d *membershipStateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *membershipStateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_membership_state data source Read: provider client not configured")
		return
	}

	var model membershipStateDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor := model.Descriptor.ValueString()
	state, err := d.client.GraphClient.GetMembershipState(d.client.Ctx, graphapi.GetMembershipStateArgs{SubjectDescriptor: &descriptor})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading membership state of %q: %s", descriptor, err))
		return
	}
	if state == nil || state.Active == nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("no membership state returned for %q", descriptor))
		return
	}

	model.ID = types.StringValue(descriptor)
	model.Active = types.BoolValue(*state.Active)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
