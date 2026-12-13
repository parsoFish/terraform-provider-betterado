//go:build all || servicehook

package servicehook

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/require"
)

// TestServicehookUUIDInput_malformedSubscriptionID: the subscription ID is imported as typed and sent to
// the API as a UUID; a malformed one must come back as an error on every method that takes it.
func TestServicehookUUIDInput_malformedSubscriptionID(t *testing.T) {
	ctx := context.Background()
	resources := map[string]func() resource.Resource{
		"webhook_tfs":            NewServicehookWebhookTfsResource,
		"storage_queue_pipeline": NewServicehookStorageQueuePipelinesResource,
	}
	for name, newResource := range resources {
		t.Run(name, func(t *testing.T) {
			r := newResource()
			var sresp resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &sresp)
			var cresp resource.ConfigureResponse
			r.(resource.ResourceWithConfigure).Configure(ctx, resource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &cresp)
			require.False(t, cresp.Diagnostics.HasError())

			objType, ok := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
			require.True(t, ok)
			vals := map[string]tftypes.Value{}
			for k, typ := range objType.AttributeTypes {
				vals[k] = tftypes.NewValue(typ, nil)
			}
			vals["id"] = tftypes.NewValue(tftypes.String, "Fabrikam Hook")
			state := func() tfsdk.State {
				return tfsdk.State{Schema: sresp.Schema, Raw: tftypes.NewValue(objType, vals)}
			}

			require.NotPanics(t, func() {
				resp := &resource.ReadResponse{State: state()}
				r.Read(ctx, resource.ReadRequest{State: state()}, resp)
				require.True(t, resp.Diagnostics.HasError(), "Read")
			})
			require.NotPanics(t, func() {
				resp := &resource.DeleteResponse{State: state()}
				r.Delete(ctx, resource.DeleteRequest{State: state()}, resp)
				require.True(t, resp.Diagnostics.HasError(), "Delete")
			})
			require.NotPanics(t, func() {
				resp := &resource.ImportStateResponse{State: state()}
				r.(resource.ResourceWithImportState).ImportState(ctx, resource.ImportStateRequest{ID: "Fabrikam Hook"}, resp)
				require.True(t, resp.Diagnostics.HasError(), "ImportState")
			})
		})
	}
}
