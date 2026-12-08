//go:build all || audit

package audit

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/auditstreams"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// auditStreamFake is an auditstreams.Client answered by the test. A call the
// test did not expect fails it.
type auditStreamFake struct {
	t   *testing.T
	get func(int) (*auditstreams.Stream, error)
}

func (f *auditStreamFake) GetStream(_ context.Context, id int) (*auditstreams.Stream, error) {
	require.NotNil(f.t, f.get, "unexpected Get call")
	return f.get(id)
}

func auditStreamTestAnswer(display, status string) *auditstreams.Stream {
	return &auditstreams.Stream{
		ID:             7,
		ConsumerType:   "Splunk",
		ConsumerInputs: map[string]string{"SplunkUrl": "https://splunk.example.com:8088", "SplunkEventCollectorToken": "************"},
		DisplayName:    display,
		Status:         status,
		CreatedTime:    "2026-12-07T01:02:03Z",
	}
}

func auditStreamTestNotFound() error { return azuredevops.WrappedError{StatusCode: converter.Int(404)} }

func auditStreamDataTestRead(t *testing.T, fake *auditStreamFake, streamID int64) *datasource.ReadResponse {
	t.Helper()
	fake.t = t
	var schemaResp datasource.SchemaResponse
	NewAuditStreamDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	empty := tftypes.NewValue(schemaResp.Schema.Type().TerraformType(context.Background()), nil)
	configured := tfsdk.State{Schema: schemaResp.Schema, Raw: empty}
	require.False(t, configured.Set(context.Background(), &auditStreamDataModel{
		ID: types.StringNull(), StreamID: types.Int64Value(streamID), ConsumerType: types.StringNull(), DisplayName: types.StringNull(),
		Status: types.StringNull(), StatusReason: types.StringNull(), CreatedTime: types.StringNull(), UpdatedTime: types.StringNull(),
	}).HasError())
	cfg := tfsdk.Config{Schema: schemaResp.Schema, Raw: configured.Raw}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: empty}}
	d := &AuditStreamDataSource{client: &client.AggregatedClient{AuditStreamsClient: fake, Ctx: context.Background()}}
	d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, resp)
	return resp
}

func TestAuditStreamDataSource_ReadsTheStreamById(t *testing.T) {
	answer := auditStreamTestAnswer("label", "disabledBySystem")
	answer.StatusReason = "invalid credentials"
	answer.UpdatedTime = "2026-12-08T00:00:00Z"
	resp := auditStreamDataTestRead(t, &auditStreamFake{get: func(id int) (*auditstreams.Stream, error) {
		assert.Equal(t, 7, id)
		return answer, nil
	}}, 7)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got auditStreamDataModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, "7", got.ID.ValueString())
	assert.EqualValues(t, 7, got.StreamID.ValueInt64())
	assert.Equal(t, "Splunk", got.ConsumerType.ValueString())
	assert.Equal(t, "label", got.DisplayName.ValueString())
	assert.Equal(t, "disabledBySystem", got.Status.ValueString(), "the data source reports the status as the service gives it")
	assert.Equal(t, "invalid credentials", got.StatusReason.ValueString())
	assert.Equal(t, "2026-12-07T01:02:03Z", got.CreatedTime.ValueString())
	assert.Equal(t, "2026-12-08T00:00:00Z", got.UpdatedTime.ValueString())
}

func TestAuditStreamDataSource_Failures(t *testing.T) {
	for name, get := range map[string]func(int) (*auditstreams.Stream, error){
		"not found":     func(int) (*auditstreams.Stream, error) { return nil, auditStreamTestNotFound() },
		"service error": func(int) (*auditstreams.Stream, error) { return nil, errors.New("boom") },
		"empty answer":  func(int) (*auditstreams.Stream, error) { return nil, nil },
	} {
		t.Run(name, func(t *testing.T) {
			resp := auditStreamDataTestRead(t, &auditStreamFake{get: get}, 7)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}
