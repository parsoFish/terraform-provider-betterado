package serviceendpoint

import (
	"context"
	"fmt"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
)

// serviceEndpointSSHType is the built-in SSH service endpoint type.
const serviceEndpointSSHType = "ssh"

// NewServiceEndpointSSHResource returns the betterado_serviceendpoint_ssh resource.
func NewServiceEndpointSSHResource() resource.Resource {
	return newEndpointResource(serviceEndpointSSHSpec())
}

// NewServiceEndpointSSHDataSource returns the betterado_serviceendpoint_ssh data source.
func NewServiceEndpointSSHDataSource() datasource.DataSource {
	return newEndpointDataSource(serviceEndpointSSHSpec())
}

func serviceEndpointSSHSpec() endpointSpec {
	return endpointSpec{
		TypeName:        "ssh",
		EndpointType:    serviceEndpointSSHType,
		Description:     "Manages an SSH Service Connection within Azure DevOps.",
		DataDescription: "Use this data source to access information about an existing SSH Service Connection within Azure DevOps. The password and private key are never returned by the API and are not exposed.",
		Attributes: map[string]rschema.Attribute{
			"host": rschema.StringAttribute{
				Required:    true,
				Description: "The SSH host.",
			},
			"username": rschema.StringAttribute{
				Required:    true,
				Description: "The SSH username.",
			},
			"port": rschema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Default:     int64default.StaticInt64(22),
				Description: "The SSH port (default: 22).",
			},
			"password": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The SSH password.",
			},
			"private_key": rschema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "The SSH private key.",
			},
		},
		DataAttributes: map[string]dschema.Attribute{
			"host": dschema.StringAttribute{
				Computed:    true,
				Description: "The SSH host.",
			},
			"port": dschema.Int64Attribute{
				Computed:    true,
				Description: "The SSH port.",
			},
			"username": dschema.StringAttribute{
				Computed:    true,
				Description: "The SSH username.",
			},
		},
		Expand: func(_ context.Context, plan endpointValues) (endpointWire, diag.Diagnostics) {
			params := map[string]string{"username": plan.str("username").ValueString()}
			if password := plan.str("password"); !password.IsNull() && password.ValueString() != "" {
				params["password"] = password.ValueString()
			}
			data := map[string]string{
				"Host": plan.str("host").ValueString(),
				"Port": strconv.FormatInt(plan.int64("port").ValueInt64(), 10),
			}
			if key := plan.str("private_key"); !key.IsNull() && key.ValueString() != "" {
				data["PrivateKey"] = key.ValueString()
			}
			return endpointWire{Scheme: "UsernamePassword", Params: params, Data: data}, nil
		},
		Refresh: func(_ context.Context, state endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			state = state.refreshedData(ep, "host", "Host").refreshedParam(ep, "username", "username")
			if raw, ok := responseData(ep, "Port"); ok {
				if port, err := strconv.ParseInt(raw, 10, 64); err == nil {
					state = state.with("port", types.Int64Value(port))
				}
			}
			return state, nil
		},
		DataFill: func(_ context.Context, config endpointValues, ep *serviceendpoint.ServiceEndpoint) (endpointValues, diag.Diagnostics) {
			var diags diag.Diagnostics
			config = config.
				with("host", endpointDataValue(ep, "Host")).
				with("username", endpointAuthParam(ep, "username")).
				with("port", types.Int64Null())
			if raw := endpointDataValue(ep, "Port").ValueString(); raw != "" {
				port, err := strconv.ParseInt(raw, 10, 64)
				if err != nil {
					diags.AddError("Error reading service endpoint",
						fmt.Sprintf("service endpoint %s has a port %q that is not a number: %v", ep.Id, raw, err))
					return config, diags
				}
				config = config.with("port", types.Int64Value(port))
			}
			return config, diags
		},
	}
}
