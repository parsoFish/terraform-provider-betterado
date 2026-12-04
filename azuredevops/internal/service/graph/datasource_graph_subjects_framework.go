package graph

import (
	"context"
	"crypto/sha1" //nolint:gosec // an identifier, not a security boundary
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	graphapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSource = &graphSubjectsDataSource{}

// graphSubjectKinds are the subject kinds Graph/SubjectQuery accepts.
var graphSubjectKinds = []string{"User", "Group"}

// graphSubjectsDataSource is the terraform-plugin-framework data source for
// betterado_graph_subjects: a prefix search over users and groups.
type graphSubjectsDataSource struct {
	client *client.AggregatedClient
}

// NewGraphSubjectsDataSource returns a new framework data source for betterado_graph_subjects.
func NewGraphSubjectsDataSource() datasource.DataSource {
	return &graphSubjectsDataSource{}
}

type graphSubjectsDataSourceModel struct {
	ID              types.String `tfsdk:"id"`
	Query           types.String `tfsdk:"query"`
	ScopeDescriptor types.String `tfsdk:"scope_descriptor"`
	SubjectKind     types.Set    `tfsdk:"subject_kind"`
	Subjects        types.Set    `tfsdk:"subjects"`
}

// graphSubjectsListItemAttrTypes is the attr.Type map of one entry of subjects.
var graphSubjectsListItemAttrTypes = map[string]attr.Type{
	"descriptor":   types.StringType,
	"display_name": types.StringType,
	"origin":       types.StringType,
	"origin_id":    types.StringType,
	"subject_kind": types.StringType,
}

func (d *graphSubjectsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_graph_subjects"
}

func (d *graphSubjectsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Searches Azure DevOps users and groups by a name or principal-name prefix (Graph SubjectQuery). The service returns at most 100 subjects.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("A hash of the query and the returned subject descriptors."),
			"query": schema.StringAttribute{
				Required:    true,
				Description: "The search prefix. Matching is by prefix only.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"scope_descriptor": schema.StringAttribute{
				Optional:    true,
				Description: "The descriptor of a non-default scope (for example a project) to search in.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"subject_kind": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Restricts the search to these subject kinds: `User`, `Group`. Both are searched when unset.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(graphSubjectKinds...)),
				},
			},
			"subjects": schema.SetNestedAttribute{
				Computed:    true,
				Description: "The matching subjects.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"descriptor":   computedString("The descriptor of the subject."),
						"display_name": computedString("The display name of the subject."),
						"origin":       computedString("The type of source provider for the origin identifier (for example aad, msa, vsts)."),
						"origin_id":    computedString("The unique identifier from the system of origin."),
						"subject_kind": computedString("The kind of the subject (for example user, group)."),
					},
				},
			},
		},
	}
}

func (d *graphSubjectsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *graphSubjectsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_graph_subjects data source Read: provider client not configured")
		return
	}

	var model graphSubjectsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	query := &graphapi.GraphSubjectQuery{Query: model.Query.ValueStringPointer()}
	if !model.ScopeDescriptor.IsNull() && !model.ScopeDescriptor.IsUnknown() {
		query.ScopeDescriptor = model.ScopeDescriptor.ValueStringPointer()
	}
	var kinds []string
	if !model.SubjectKind.IsNull() && !model.SubjectKind.IsUnknown() {
		resp.Diagnostics.Append(model.SubjectKind.ElementsAs(ctx, &kinds, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		query.SubjectKind = &kinds
	}

	found, err := d.client.GraphClient.QuerySubjects(d.client.Ctx, graphapi.QuerySubjectsArgs{SubjectQuery: query})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("searching graph subjects for %q: %s", model.Query.ValueString(), err))
		return
	}

	subjects, descriptors := flattenGraphSubjects(found)
	set, diags := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: graphSubjectsListItemAttrTypes}, subjects)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue("graph-subjects#" + graphSubjectsHash(model.Query.ValueString(), model.ScopeDescriptor.ValueString(), kinds, descriptors))
	model.Subjects = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

type graphSubjectsListItemModel struct {
	Descriptor  types.String `tfsdk:"descriptor"`
	DisplayName types.String `tfsdk:"display_name"`
	Origin      types.String `tfsdk:"origin"`
	OriginID    types.String `tfsdk:"origin_id"`
	SubjectKind types.String `tfsdk:"subject_kind"`
}

// flattenGraphSubjects maps the API subjects to state items and returns the
// descriptors in the order served.
func flattenGraphSubjects(found *[]graphapi.GraphSubject) ([]graphSubjectsListItemModel, []string) {
	if found == nil {
		return []graphSubjectsListItemModel{}, nil
	}
	items := make([]graphSubjectsListItemModel, 0, len(*found))
	descriptors := make([]string, 0, len(*found))
	for _, s := range *found {
		items = append(items, graphSubjectsListItemModel{
			Descriptor:  strPtrToStringValue(s.Descriptor),
			DisplayName: strPtrToStringValue(s.DisplayName),
			Origin:      strPtrToStringValue(s.Origin),
			OriginID:    strPtrToStringValue(s.OriginId),
			SubjectKind: strPtrToStringValue(s.SubjectKind),
		})
		if s.Descriptor != nil {
			descriptors = append(descriptors, *s.Descriptor)
		}
	}
	return items, descriptors
}

// graphSubjectsHash is a stable id for one search: the inputs and the
// descriptors it returned.
func graphSubjectsHash(query, scope string, kinds, descriptors []string) string {
	h := sha1.New() //nolint:gosec // an identifier, not a security boundary
	_, _ = h.Write([]byte(strings.Join([]string{query, scope, strings.Join(kinds, ","), strings.Join(descriptors, "-")}, "|")))
	return base64.URLEncoding.EncodeToString(h.Sum(nil))
}
