package graph

import (
	"context"
	"crypto/sha1" //nolint:gosec // identity hash only, not security-sensitive
	"encoding/base64"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSource = &graphSubjectDataSource{}

// graphSubjectDataSource is the terraform-plugin-framework data source for
// betterado_graph_subject. It resolves a batch of descriptors to the subjects
// (users, groups, scopes, service principals, system subjects) they name, in
// one POST Graph/SubjectLookup call.
type graphSubjectDataSource struct {
	client *client.AggregatedClient
}

// NewGraphSubjectDataSource returns a new framework data source for betterado_graph_subject.
func NewGraphSubjectDataSource() datasource.DataSource {
	return &graphSubjectDataSource{}
}

// graphSubjectDataSourceModel is the tfsdk model for the data source.
type graphSubjectDataSourceModel struct {
	ID          types.String `tfsdk:"id"`
	Descriptors types.Set    `tfsdk:"descriptors"`
	Subjects    types.Map    `tfsdk:"subjects"`
}

// graphSubjectItemModel is one resolved subject in the subjects map.
type graphSubjectItemModel struct {
	Descriptor       types.String `tfsdk:"descriptor"`
	DisplayName      types.String `tfsdk:"display_name"`
	Origin           types.String `tfsdk:"origin"`
	OriginID         types.String `tfsdk:"origin_id"`
	SubjectKind      types.String `tfsdk:"subject_kind"`
	LegacyDescriptor types.String `tfsdk:"legacy_descriptor"`
}

func graphSubjectItemAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"descriptor":        types.StringType,
		"display_name":      types.StringType,
		"origin":            types.StringType,
		"origin_id":         types.StringType,
		"subject_kind":      types.StringType,
		"legacy_descriptor": types.StringType,
	}
}

func graphSubjectItemObjectType() attr.Type {
	return types.ObjectType{AttrTypes: graphSubjectItemAttrTypes()}
}

func (d *graphSubjectDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_graph_subject"
}

func (d *graphSubjectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Resolves a batch of Azure DevOps graph descriptors to the subjects (users, groups, scopes, " +
			"service principals, including system subjects) they identify.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A hash of the requested descriptors.",
			},
			"descriptors": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The descriptors to resolve, in one batch.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"subjects": schema.MapNestedAttribute{
				Computed:    true,
				Description: "The resolved subjects, keyed by the descriptor that was requested.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"descriptor": schema.StringAttribute{
							Computed:    true,
							Description: "The descriptor of the subject.",
						},
						"display_name": schema.StringAttribute{
							Computed:    true,
							Description: "The non-unique display name of the subject.",
						},
						"origin": schema.StringAttribute{
							Computed:    true,
							Description: "The type of source provider for the origin identifier (for example `aad`, `vsts`, `msa`).",
						},
						"origin_id": schema.StringAttribute{
							Computed:    true,
							Description: "The unique identifier from the system of origin.",
						},
						"subject_kind": schema.StringAttribute{
							Computed:    true,
							Description: "The type of the subject (for example `group`, `scope`, `user`).",
						},
						"legacy_descriptor": schema.StringAttribute{
							Computed:    true,
							Description: "The identity descriptor form of the subject, as accepted by resources that take an `identity_descriptor`.",
						},
					},
				},
			},
		},
	}
}

func (d *graphSubjectDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *graphSubjectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_graph_subject data source Read: provider client not configured")
		return
	}

	var model graphSubjectDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var requested []string
	resp.Diagnostics.Append(model.Descriptors.ElementsAs(ctx, &requested, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	sort.Strings(requested)

	keys := make([]graph.GraphSubjectLookupKey, 0, len(requested))
	for i := range requested {
		keys = append(keys, graph.GraphSubjectLookupKey{Descriptor: &requested[i]})
	}

	found, err := d.client.GraphClient.LookupSubjects(d.client.Ctx, graph.LookupSubjectsArgs{
		SubjectLookup: &graph.GraphSubjectLookup{LookupKeys: &keys},
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("resolving %d graph descriptor(s): %s", len(requested), err))
		return
	}
	if found == nil {
		resp.Diagnostics.AddError("Read error", "resolving graph descriptors: the service returned no result")
		return
	}

	items := make(map[string]attr.Value, len(requested))
	var unresolved []string
	for _, descriptor := range requested {
		subject, ok := (*found)[descriptor]
		if !ok {
			unresolved = append(unresolved, descriptor)
			continue
		}
		obj, diags := types.ObjectValueFrom(ctx, graphSubjectItemAttrTypes(), flattenGraphSubject(descriptor, subject))
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items[descriptor] = obj
	}
	if len(unresolved) > 0 {
		resp.Diagnostics.AddError(
			"Descriptor not resolved",
			fmt.Sprintf("the service did not return a subject for: %s", strings.Join(unresolved, ", ")),
		)
		return
	}

	subjects, diags := types.MapValue(graphSubjectItemObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(graphSubjectID(requested))
	model.Subjects = subjects
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenGraphSubject maps the API subject to the state item. The requested
// descriptor is the fallback when the service omits the field.
func flattenGraphSubject(requested string, s graph.GraphSubject) graphSubjectItemModel {
	descriptor := types.StringValue(requested)
	if s.Descriptor != nil {
		descriptor = types.StringValue(*s.Descriptor)
	}
	return graphSubjectItemModel{
		Descriptor:       descriptor,
		DisplayName:      types.StringPointerValue(s.DisplayName),
		Origin:           types.StringPointerValue(s.Origin),
		OriginID:         types.StringPointerValue(s.OriginId),
		SubjectKind:      types.StringPointerValue(s.SubjectKind),
		LegacyDescriptor: types.StringPointerValue(s.LegacyDescriptor),
	}
}

// graphSubjectID hashes the (already sorted) descriptors into a stable id.
func graphSubjectID(sortedDescriptors []string) string {
	h := sha1.New() //nolint:gosec // identity hash only
	for _, d := range sortedDescriptors {
		_, _ = h.Write([]byte(d))
		_, _ = h.Write([]byte{0})
	}
	return base64.URLEncoding.EncodeToString(h.Sum(nil))
}
