package serviceendpoint

import (
	"context"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ServiceEndpointTypesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ServiceEndpointTypesDataSource)(nil)
)

// NewServiceEndpointTypesDataSource is the constructor for the framework provider.
func NewServiceEndpointTypesDataSource() datasource.DataSource {
	return &ServiceEndpointTypesDataSource{}
}

// ServiceEndpointTypesDataSource is the terraform-plugin-framework
// implementation of the betterado_serviceendpoint_types data source: the
// catalogue of service connection types the organisation serves.
type ServiceEndpointTypesDataSource struct {
	client *client.AggregatedClient
}

type serviceEndpointTypesDataModel struct {
	Type   types.String                `tfsdk:"type"`
	Scheme types.String                `tfsdk:"scheme"`
	Types  []serviceEndpointTypesEntry `tfsdk:"types"`
}

type serviceEndpointTypesEntry struct {
	Name                  types.String                         `tfsdk:"name"`
	DisplayName           types.String                         `tfsdk:"display_name"`
	Description           types.String                         `tfsdk:"description"`
	HelpMarkdown          types.String                         `tfsdk:"help_markdown"`
	HelpLink              *serviceEndpointTypesHelpLink        `tfsdk:"help_link"`
	EndpointURL           *serviceEndpointTypesURL             `tfsdk:"endpoint_url"`
	TrustedHosts          []types.String                       `tfsdk:"trusted_hosts"`
	InputDescriptors      []serviceEndpointTypesInput          `tfsdk:"input_descriptors"`
	AuthenticationSchemes []serviceEndpointTypesAuthentication `tfsdk:"authentication_schemes"`
	DataSources           []serviceEndpointTypesDataSource     `tfsdk:"data_sources"`
}

type serviceEndpointTypesHelpLink struct {
	Text types.String `tfsdk:"text"`
	URL  types.String `tfsdk:"url"`
}

type serviceEndpointTypesURL struct {
	DisplayName types.String `tfsdk:"display_name"`
	HelpText    types.String `tfsdk:"help_text"`
	Format      types.String `tfsdk:"format"`
}

type serviceEndpointTypesInput struct {
	ID             types.String `tfsdk:"id"`
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	InputMode      types.String `tfsdk:"input_mode"`
	IsConfidential types.Bool   `tfsdk:"is_confidential"`
	GroupName      types.String `tfsdk:"group_name"`
	DataType       types.String `tfsdk:"data_type"`
	IsRequired     types.Bool   `tfsdk:"is_required"`
	MaxLength      types.Int64  `tfsdk:"max_length"`
}

type serviceEndpointTypesAuthentication struct {
	Scheme                      types.String                `tfsdk:"scheme"`
	DisplayName                 types.String                `tfsdk:"display_name"`
	RequiresOAuth2Configuration types.Bool                  `tfsdk:"requires_oauth2_configuration"`
	InputDescriptors            []serviceEndpointTypesInput `tfsdk:"input_descriptors"`
}

type serviceEndpointTypesDataSource struct {
	Name           types.String `tfsdk:"name"`
	EndpointURL    types.String `tfsdk:"endpoint_url"`
	ResourceURL    types.String `tfsdk:"resource_url"`
	RequestVerb    types.String `tfsdk:"request_verb"`
	ResultSelector types.String `tfsdk:"result_selector"`
}

func (d *ServiceEndpointTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_serviceendpoint_types"
}

// serviceEndpointTypesInputAttributes is the attribute set of one input
// descriptor, which an endpoint type and each of its authentication schemes
// carry.
func serviceEndpointTypesInputAttributes() map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"id":              schema.StringAttribute{Computed: true, Description: "The input identifier, the key under which the value is sent."},
		"name":            schema.StringAttribute{Computed: true, Description: "The label of the input."},
		"description":     schema.StringAttribute{Computed: true, Description: "What the input is used for."},
		"input_mode":      schema.StringAttribute{Computed: true, Description: "How the value is entered (`textBox`, `passwordBox`, `checkBox`, ...)."},
		"is_confidential": schema.BoolAttribute{Computed: true, Description: "Whether the value is a secret the API never returns."},
		"group_name":      schema.StringAttribute{Computed: true, Description: "The group the input belongs to; empty when it has none."},
		"data_type":       schema.StringAttribute{Computed: true, Description: "The data type the value is validated as (`string`, `boolean`, ...)."},
		"is_required":     schema.BoolAttribute{Computed: true, Description: "Whether the input is required."},
		"max_length":      schema.Int64Attribute{Computed: true, Description: "The maximum length of the value; null when unbounded."},
	}
}

func (d *ServiceEndpointTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	inputs := func(desc string) schema.ListNestedAttribute {
		return schema.ListNestedAttribute{
			Computed:     true,
			Description:  desc,
			NestedObject: schema.NestedAttributeObject{Attributes: serviceEndpointTypesInputAttributes()},
		}
	}
	resp.Schema = schema.Schema{
		Description: "Use this data source to list the service connection types the organisation serves, with their authentication schemes and inputs: the values to use for `type` and `authorization_scheme` of `betterado_serviceendpoint_generic_v2`.",
		Attributes: map[string]schema.Attribute{
			"type": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the service connection type with this name.",
			},
			"scheme": schema.StringAttribute{
				Optional:    true,
				Description: "Only list the types that support this authentication scheme.",
			},
			"types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The service connection types, ordered by name.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":          schema.StringAttribute{Computed: true, Description: "The type name, as used for `type` of a service connection."},
						"display_name":  schema.StringAttribute{Computed: true, Description: "The display name of the type."},
						"description":   schema.StringAttribute{Computed: true, Description: "The description of the type."},
						"help_markdown": schema.StringAttribute{Computed: true, Description: "The help text shown when creating the connection."},
						"help_link": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "The link to the public documentation of the type.",
							Attributes: map[string]schema.Attribute{
								"text": schema.StringAttribute{Computed: true, Description: "The link text."},
								"url":  schema.StringAttribute{Computed: true, Description: "The link URL."},
							},
						},
						"endpoint_url": schema.SingleNestedAttribute{
							Computed:    true,
							Description: "How the URL of a connection of this type is described.",
							Attributes: map[string]schema.Attribute{
								"display_name": schema.StringAttribute{Computed: true, Description: "The label of the URL."},
								"help_text":    schema.StringAttribute{Computed: true, Description: "The help text of the URL."},
								"format":       schema.StringAttribute{Computed: true, Description: "The format of the URL."},
							},
						},
						"trusted_hosts":     schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The hosts the type is trusted to call."},
						"input_descriptors": inputs("The inputs a connection of this type takes (the keys of its `data`)."),
						"authentication_schemes": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The authentication schemes the type supports.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"scheme":                        schema.StringAttribute{Computed: true, Description: "The scheme name, as used for `authorization_scheme`."},
									"display_name":                  schema.StringAttribute{Computed: true, Description: "The display name of the scheme."},
									"requires_oauth2_configuration": schema.BoolAttribute{Computed: true, Description: "Whether the scheme requires an OAuth configuration."},
									"input_descriptors":             inputs("The inputs of the scheme (the keys of its authorization parameters)."),
								},
							},
						},
						"data_sources": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The data sources the type defines.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"name":            schema.StringAttribute{Computed: true, Description: "The data source name."},
									"endpoint_url":    schema.StringAttribute{Computed: true, Description: "The endpoint URL of the data source."},
									"resource_url":    schema.StringAttribute{Computed: true, Description: "The resource URL of the data source."},
									"request_verb":    schema.StringAttribute{Computed: true, Description: "The HTTP verb of the data source request."},
									"result_selector": schema.StringAttribute{Computed: true, Description: "The selector applied to the response."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *ServiceEndpointTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := configureServiceEndpointDataSource(req, resp); c != nil {
		d.client = c
	}
}

func (d *ServiceEndpointTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been configured.")
		return
	}
	var config serviceEndpointTypesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	args := serviceendpoint.GetServiceEndpointTypesArgs{}
	if seFeedRepoSet(config.Type) {
		args.Type = converter.String(config.Type.ValueString())
	}
	if seFeedRepoSet(config.Scheme) {
		args.Scheme = converter.String(config.Scheme.ValueString())
	}
	found, err := d.client.ServiceEndpointClient.GetServiceEndpointTypes(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Error reading service endpoint types", err.Error())
		return
	}

	config.Types = seTypesFlatten(found, config.Type.ValueString(), config.Scheme.ValueString())
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}

// seTypesFlatten converts the catalogue to state, ordered by name. The filters
// are applied again here: the result must not depend on the service honouring
// the query parameters.
func seTypesFlatten(found *[]serviceendpoint.ServiceEndpointType, typeFilter, schemeFilter string) []serviceEndpointTypesEntry {
	entries := []serviceEndpointTypesEntry{}
	if found == nil {
		return entries
	}
	for _, t := range *found {
		if typeFilter != "" && !strings.EqualFold(seTypesString(t.Name).ValueString(), typeFilter) {
			continue
		}
		auths := seTypesAuthentications(t.AuthenticationSchemes)
		if schemeFilter != "" && !seTypesHasScheme(auths, schemeFilter) {
			continue
		}
		entry := serviceEndpointTypesEntry{
			Name:                  seTypesString(t.Name),
			DisplayName:           seTypesString(t.DisplayName),
			Description:           seTypesString(t.Description),
			HelpMarkdown:          seTypesString(t.HelpMarkDown),
			TrustedHosts:          []types.String{},
			InputDescriptors:      seTypesInputs(t.InputDescriptors),
			AuthenticationSchemes: auths,
			DataSources:           seTypesDataSources(t.DataSources),
		}
		if t.HelpLink != nil {
			entry.HelpLink = &serviceEndpointTypesHelpLink{Text: seTypesString(t.HelpLink.Text), URL: seTypesString(t.HelpLink.Url)}
		}
		if t.EndpointUrl != nil {
			entry.EndpointURL = &serviceEndpointTypesURL{
				DisplayName: seTypesString(t.EndpointUrl.DisplayName),
				HelpText:    seTypesString(t.EndpointUrl.HelpText),
				Format:      seTypesString(t.EndpointUrl.Format),
			}
		}
		if t.TrustedHosts != nil {
			for _, h := range *t.TrustedHosts {
				entry.TrustedHosts = append(entry.TrustedHosts, types.StringValue(h))
			}
		}
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Name.ValueString() < entries[j].Name.ValueString() })
	return entries
}

func seTypesHasScheme(auths []serviceEndpointTypesAuthentication, scheme string) bool {
	for _, a := range auths {
		if strings.EqualFold(a.Scheme.ValueString(), scheme) {
			return true
		}
	}
	return false
}

func seTypesAuthentications(in *[]serviceendpoint.ServiceEndpointAuthenticationScheme) []serviceEndpointTypesAuthentication {
	out := []serviceEndpointTypesAuthentication{}
	if in == nil {
		return out
	}
	for _, a := range *in {
		out = append(out, serviceEndpointTypesAuthentication{
			Scheme:                      seTypesString(a.Scheme),
			DisplayName:                 seTypesString(a.DisplayName),
			RequiresOAuth2Configuration: seTypesBool(a.RequiresOAuth2Configuration),
			InputDescriptors:            seTypesInputs(a.InputDescriptors),
		})
	}
	return out
}

func seTypesInputs(in *[]forminput.InputDescriptor) []serviceEndpointTypesInput {
	out := []serviceEndpointTypesInput{}
	if in == nil {
		return out
	}
	for _, i := range *in {
		item := serviceEndpointTypesInput{
			ID:             seTypesString(i.Id),
			Name:           seTypesString(i.Name),
			Description:    seTypesString(i.Description),
			IsConfidential: seTypesBool(i.IsConfidential),
			GroupName:      seTypesString(i.GroupName),
			DataType:       types.StringValue(""),
			IsRequired:     types.BoolValue(false),
			MaxLength:      types.Int64Null(),
		}
		if i.InputMode != nil {
			item.InputMode = types.StringValue(string(*i.InputMode))
		} else {
			item.InputMode = types.StringValue("")
		}
		if v := i.Validation; v != nil {
			if v.DataType != nil {
				item.DataType = types.StringValue(string(*v.DataType))
			}
			item.IsRequired = seTypesBool(v.IsRequired)
			if v.MaxLength != nil {
				item.MaxLength = types.Int64Value(int64(*v.MaxLength))
			}
		}
		out = append(out, item)
	}
	return out
}

func seTypesDataSources(in *[]serviceendpoint.DataSource) []serviceEndpointTypesDataSource {
	out := []serviceEndpointTypesDataSource{}
	if in == nil {
		return out
	}
	for _, s := range *in {
		out = append(out, serviceEndpointTypesDataSource{
			Name:           seTypesString(s.Name),
			EndpointURL:    seTypesString(s.EndpointUrl),
			ResourceURL:    seTypesString(s.ResourceUrl),
			RequestVerb:    seTypesString(s.RequestVerb),
			ResultSelector: seTypesString(s.ResultSelector),
		})
	}
	return out
}

func seTypesString(v *string) types.String {
	if v == nil {
		return types.StringValue("")
	}
	return types.StringValue(*v)
}

func seTypesBool(v *bool) types.Bool {
	return types.BoolValue(v != nil && *v)
}
