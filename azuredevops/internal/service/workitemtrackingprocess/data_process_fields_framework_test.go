//go:build all || workitemtrackingprocess

package workitemtrackingprocess

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/witprocessfield"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type processFieldsFakeClient struct {
	fields *[]workitemtrackingprocess.FieldModel
	err    error
	seen   *witprocessfield.ListProcessFieldsArgs
}

func (f *processFieldsFakeClient) ListProcessFields(_ context.Context, args *witprocessfield.ListProcessFieldsArgs) (*[]workitemtrackingprocess.FieldModel, error) {
	f.seen = args
	return f.fields, f.err
}

func (f *processFieldsFakeClient) GetProcessField(context.Context, *witprocessfield.GetProcessFieldArgs) (*workitemtrackingprocess.FieldModel, error) {
	return nil, errors.New("not used")
}

func TestUnitProcessFieldsDataSource_ListsFields(t *testing.T) {
	title := workitemtrackingprocess.FieldTypeValues.String
	identity := workitemtrackingprocess.FieldTypeValues.Identity
	fake := &processFieldsFakeClient{fields: &[]workitemtrackingprocess.FieldModel{
		{Id: strPtr("System.Title"), Name: strPtr("Title"), Type: &title, IsIdentity: boolPtr(false), IsLocked: boolPtr(false), Url: strPtr("u/title")},
		{Id: strPtr("System.AssignedTo"), Name: strPtr("Assigned To"), Type: &identity, Description: strPtr("who"), IsIdentity: boolPtr(true), IsLocked: boolPtr(true)},
	}}
	ds := configureDS(t, NewProcessFieldsDataSource(), &client.AggregatedClient{WitProcessFieldClient: fake})

	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(testProcessID)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.NotNil(t, fake.seen)
	assert.Equal(t, testProcessID, fake.seen.ProcessId.String())

	var model processFieldsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, testProcessID, model.ID.ValueString())
	elems := model.Fields.Elements()
	require.Len(t, elems, 2)

	first := elems[0].(types.Object).Attributes()
	assert.Equal(t, "System.Title", first["reference_name"].(types.String).ValueString())
	assert.Equal(t, "string", first["type"].(types.String).ValueString())
	assert.False(t, first["is_identity"].(types.Bool).ValueBool())
	assert.False(t, first["is_locked"].(types.Bool).ValueBool())
	assert.True(t, first["description"].(types.String).IsNull(), "an absent description stays null")

	second := elems[1].(types.Object).Attributes()
	assert.Equal(t, "System.AssignedTo", second["reference_name"].(types.String).ValueString())
	assert.True(t, second["is_identity"].(types.Bool).ValueBool())
	assert.True(t, second["is_locked"].(types.Bool).ValueBool())
	assert.Equal(t, "who", second["description"].(types.String).ValueString())
}

func TestUnitProcessFieldsDataSource_EmptyCatalogue(t *testing.T) {
	fake := &processFieldsFakeClient{fields: &[]workitemtrackingprocess.FieldModel{}}
	ds := configureDS(t, NewProcessFieldsDataSource(), &client.AggregatedClient{WitProcessFieldClient: fake})
	resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(testProcessID)})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model processFieldsDataSourceModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.False(t, model.Fields.IsNull())
	assert.Empty(t, model.Fields.Elements())
}

func TestUnitProcessFieldsDataSource_Errors(t *testing.T) {
	cases := map[string]struct {
		process string
		err     error
		summary string
	}{
		"process not found": {testProcessID, notFoundErr(), "Not found"},
		"other error":       {testProcessID, errors.New("boom"), "Read error"},
		"malformed process": {"nope", nil, "Invalid process id"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ds := configureDS(t, NewProcessFieldsDataSource(), &client.AggregatedClient{WitProcessFieldClient: &processFieldsFakeClient{err: tc.err}})
			resp := runDataSourceRead(t, ds, map[string]tftypes.Value{"process_id": strCfg(tc.process)})
			assert.Equal(t, []string{tc.summary}, errorSummaries(resp))
		})
	}
}
