package extensionmanagement

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/extensionmgmtdata"
)

var (
	_ datasource.DataSource              = (*extensionAuthorizationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*extensionAuthorizationDataSource)(nil)
)

// extensionAuthorizationDataSource is the implementation of the
// betterado_extension_authorization data source.
type extensionAuthorizationDataSource struct {
	client *client.AggregatedClient
}

// NewExtensionAuthorizationDataSource returns the betterado_extension_authorization data source.
func NewExtensionAuthorizationDataSource() datasource.DataSource {
	return &extensionAuthorizationDataSource{}
}

type extensionAuthorizationModel struct {
	ID             types.String `tfsdk:"id"`
	PublisherName  types.String `tfsdk:"publisher_name"`
	ExtensionName  types.String `tfsdk:"extension_name"`
	RegistrationID types.String `tfsdk:"registration_id"`
	Scopes         types.List   `tfsdk:"scopes"`
}

func (d *extensionAuthorizationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_extension_authorization"
}

func (d *extensionAuthorizationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the OAuth scopes an installed Azure DevOps extension is authorised for. Only extensions that carry a registration id (installed from the Marketplace) have an authorization.",
		Attributes: map[string]schema.Attribute{
			"id":              schema.StringAttribute{Computed: true, Description: "The registration id the service returned."},
			"publisher_name":  extensionDataRequiredSegment("The publisher of the installed extension."),
			"extension_name":  extensionDataRequiredSegment("The name of the installed extension."),
			"registration_id": extensionDataRequiredSegment("The registration id of the extension, as `registration_id` of an installed extension."),
			"scopes": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The OAuth scopes the extension is authorised for; empty when it holds none.",
			},
		},
	}
}

func (d *extensionAuthorizationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := extensionDataSourceConfigure(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *extensionAuthorizationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model extensionAuthorizationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	api, ok := extensionDataSourceAPI(d.client, resp)
	if !ok {
		return
	}
	publisher, extension, registration := model.PublisherName.ValueString(), model.ExtensionName.ValueString(), model.RegistrationID.ValueString()
	auth, err := api.GetAuthorization(ctx, &extensionmgmtdata.AuthorizationArgs{
		ExtensionArgs:  extensionmgmtdata.ExtensionArgs{PublisherName: &publisher, ExtensionName: &extension},
		RegistrationID: &registration,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading extension authorization",
			fmt.Sprintf("Reading the authorization %s of %s/%s. Error: %v", registration, publisher, extension, err))
		return
	}
	id := registration
	scopes := []attr.Value{}
	if auth != nil {
		if auth.Id != nil {
			id = auth.Id.String()
		}
		if auth.Scopes != nil {
			for _, scope := range *auth.Scopes {
				scopes = append(scopes, types.StringValue(scope))
			}
		}
	}
	list, diags := types.ListValue(types.StringType, scopes)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	model.ID = types.StringValue(id)
	model.Scopes = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
