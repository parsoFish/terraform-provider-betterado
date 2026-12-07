//go:build all || taskagent_library_reads

package taskagent

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
	"github.com/stretchr/testify/require"
)

const taskAgentLibraryTestProjectID = "11111111-2222-3333-4444-555555555555"

// taskAgentLibraryFake is a taskagentlibrary.Client whose every call is a settable function; a call
// to one that was not set fails the test, so a test names exactly the reads it expects.
type taskAgentLibraryFake struct {
	t                      *testing.T
	listSecureFiles        func(*taskagentlibrary.ListSecureFilesArgs) (*[]taskagent.SecureFile, error)
	listTaskDefinitions    func(*taskagentlibrary.ListTaskDefinitionsArgs) (*[]taskagent.TaskDefinition, error)
	listTaskGroupRevisions func(*taskagentlibrary.ListTaskGroupRevisionsArgs) (*[]taskagent.TaskGroupRevision, error)
	listVariableGroups     func(*taskagentlibrary.ListVariableGroupsArgs) (*[]taskagent.VariableGroup, error)
}

func (f *taskAgentLibraryFake) ListSecureFiles(_ context.Context, args *taskagentlibrary.ListSecureFilesArgs) (*[]taskagent.SecureFile, error) {
	require.NotNil(f.t, f.listSecureFiles, "unexpected ListSecureFiles")
	return f.listSecureFiles(args)
}

func (f *taskAgentLibraryFake) ListTaskDefinitions(_ context.Context, args *taskagentlibrary.ListTaskDefinitionsArgs) (*[]taskagent.TaskDefinition, error) {
	require.NotNil(f.t, f.listTaskDefinitions, "unexpected ListTaskDefinitions")
	return f.listTaskDefinitions(args)
}

func (f *taskAgentLibraryFake) ListTaskGroupRevisions(_ context.Context, args *taskagentlibrary.ListTaskGroupRevisionsArgs) (*[]taskagent.TaskGroupRevision, error) {
	require.NotNil(f.t, f.listTaskGroupRevisions, "unexpected ListTaskGroupRevisions")
	return f.listTaskGroupRevisions(args)
}

func (f *taskAgentLibraryFake) ListVariableGroups(_ context.Context, args *taskagentlibrary.ListVariableGroupsArgs) (*[]taskagent.VariableGroup, error) {
	require.NotNil(f.t, f.listVariableGroups, "unexpected ListVariableGroups")
	return f.listVariableGroups(args)
}

// taskAgentLibraryClient wraps a fake in the aggregated client the data sources read from.
func taskAgentLibraryClient(fake *taskAgentLibraryFake) *client.AggregatedClient {
	return &client.AggregatedClient{TaskAgentLibraryClient: fake, Ctx: context.Background()}
}

// taskAgentLibraryConfig builds a config for a data source schema with every attribute null
// except those in set.
func taskAgentLibraryConfig(t *testing.T, ds datasource.DataSource, set map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	var resp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "schema: %v", resp.Diagnostics)
	obj, ok := resp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for name, v := range set {
		require.Contains(t, obj.AttributeTypes, name)
		vals[name] = v
	}
	return tfsdk.Config{Schema: resp.Schema, Raw: tftypes.NewValue(obj, vals)}
}

// taskAgentLibraryRead runs the data source's Read against a config.
func taskAgentLibraryRead(t *testing.T, ds datasource.DataSource, cfg tfsdk.Config) datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: cfg.Schema, Raw: tftypes.NewValue(cfg.Schema.Type().TerraformType(ctx), nil)}}
	ds.Read(ctx, datasource.ReadRequest{Config: cfg}, &resp)
	return resp
}

func taskAgentLibraryString(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

func taskAgentLibraryStringList(values ...string) tftypes.Value {
	elems := make([]tftypes.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, tftypes.NewValue(tftypes.String, v))
	}
	return tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, elems)
}

func taskAgentLibraryNumberList(values ...int64) tftypes.Value {
	elems := make([]tftypes.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, tftypes.NewValue(tftypes.Number, v))
	}
	return tftypes.NewValue(tftypes.List{ElementType: tftypes.Number}, elems)
}

// taskAgentLibraryValidateAttribute runs the attribute validators of a data source schema on the
// attribute's value in cfg, with cfg as the surrounding configuration so that cross-attribute
// validators (conflicts) see their siblings.
func taskAgentLibraryValidateAttribute(t *testing.T, ds datasource.DataSource, cfg tfsdk.Config, name string) diag.Diagnostics {
	t.Helper()
	ctx := context.Background()
	var sresp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &sresp)
	require.Contains(t, sresp.Schema.Attributes, name)

	var diags diag.Diagnostics
	attrPath := path.Root(name)
	switch a := sresp.Schema.Attributes[name].(type) {
	case schema.StringAttribute:
		var value types.String
		diags.Append(cfg.GetAttribute(ctx, attrPath, &value)...)
		for _, v := range a.Validators {
			resp := validator.StringResponse{}
			v.ValidateString(ctx, validator.StringRequest{Config: cfg, ConfigValue: value, Path: attrPath, PathExpression: path.MatchRoot(name)}, &resp)
			diags.Append(resp.Diagnostics...)
		}
	case schema.ListAttribute:
		var value types.List
		diags.Append(cfg.GetAttribute(ctx, attrPath, &value)...)
		for _, v := range a.Validators {
			resp := validator.ListResponse{}
			v.ValidateList(ctx, validator.ListRequest{Config: cfg, ConfigValue: value, Path: attrPath, PathExpression: path.MatchRoot(name)}, &resp)
			diags.Append(resp.Diagnostics...)
		}
	default:
		t.Fatalf("attribute %s is a %T: no validator runner for it", name, a)
	}
	return diags
}
