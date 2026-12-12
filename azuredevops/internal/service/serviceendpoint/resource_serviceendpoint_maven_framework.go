package serviceendpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// serviceEndpointMavenType is the Azure DevOps endpoint type of a Maven repository connection.
const serviceEndpointMavenType = "externalmavenrepository"

// NewServiceEndpointMavenResource returns the betterado_serviceendpoint_maven resource.
func NewServiceEndpointMavenResource() resource.Resource {
	return newEndpointResource(serviceEndpointMavenSpec())
}

// NewServiceEndpointMavenDataSource returns the betterado_serviceendpoint_maven data source.
func NewServiceEndpointMavenDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointMavenSpec())
}

func serviceEndpointMavenSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "maven",
		EndpointType:    serviceEndpointMavenType,
		Description:     "Manages a Maven Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing Maven Service Connection within Azure DevOps. The token and password are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"url": rschema.StringAttribute{
				Required:    true,
				Description: "Url for the Maven Repository.",
			},
			"repository_id": rschema.StringAttribute{
				Required:    true,
				Description: "The ID of the Maven repository.",
			},
		},
		Blocks: map[string]rschema.Block{
			"authentication_token": rschema.ListNestedBlock{
				Description: "Token authentication block.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"token": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The Maven access token.",
						},
					},
				},
			},
			"authentication_basic": rschema.ListNestedBlock{
				Description: "Username/password authentication block.",
				NestedObject: rschema.NestedBlockObject{
					Attributes: map[string]rschema.Attribute{
						"username": rschema.StringAttribute{
							Required:    true,
							Description: "The Maven user name.",
						},
						"password": rschema.StringAttribute{
							Required:    true,
							Sensitive:   true,
							Description: "The Maven password.",
						},
					},
				},
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"url": dschema.StringAttribute{
				Computed:    true,
				Description: "Url for the Maven Repository.",
			},
			"repository_id": dschema.StringAttribute{
				Computed:    true,
				Description: "The ID of the Maven repository.",
			},
		},
		ConfigValidators: func() []resource.ConfigValidator {
			return []resource.ConfigValidator{seMavenExactlyOneAuthBlock{}}
		},
		Expand: func(ctx context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			wire, diags := expandTokenOrBasic(ctx, plan)
			wire.Data = map[string]string{"RepositoryId": plan.str("repository_id").ValueString()}
			return wire, diags
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedData(ep, "repository_id", "RepositoryId")

			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			return config.with("repository_id", endpointDataValue(ep, "RepositoryId")), nil
		},
	}
}

// seMavenExactlyOneAuthBlock requires exactly one authentication_token or authentication_basic
// block, in total. Absent nested blocks are empty lists, so the count is by elements rather than
// by null-ness (which is why resourcevalidator.ExactlyOneOf does not fit).
type seMavenExactlyOneAuthBlock struct{}

func (v seMavenExactlyOneAuthBlock) Description(_ context.Context) string {
	return "exactly one of authentication_token or authentication_basic must be set, once"
}

func (v seMavenExactlyOneAuthBlock) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v seMavenExactlyOneAuthBlock) ValidateResource(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var token, basic types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("authentication_token"), &token)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("authentication_basic"), &basic)...)
	if resp.Diagnostics.HasError() || token.IsUnknown() || basic.IsUnknown() {
		return
	}
	if n := len(token.Elements()) + len(basic.Elements()); n != 1 {
		resp.Diagnostics.AddError(
			"Invalid authentication configuration",
			fmt.Sprintf("Exactly one authentication_token or authentication_basic block must be set, got %d.", n),
		)
	}
}
