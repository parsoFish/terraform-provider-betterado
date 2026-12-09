package permissions

// acl_permissions_datasource.go is the data source shared by the typed permissions data sources built
// on aclPermissionsSpec: it reads a principal's entry on one token and reports the permissions set on
// it, the ones it inherits and the effective result.

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

type aclPermissionsDataSource struct {
	spec   aclPermissionsSpec
	client *client.AggregatedClient
}

var _ datasource.DataSource = &aclPermissionsDataSource{}

// newACLPermissionsDataSource returns the data source of a spec.
func newACLPermissionsDataSource(spec aclPermissionsSpec) datasource.DataSource {
	return &aclPermissionsDataSource{spec: spec}
}

func (d *aclPermissionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.spec.TypeSuffix
}

func (d *aclPermissionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = d.spec.dataSourceSchema()
}

func (d *aclPermissionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type", fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *aclPermissionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	spec := d.spec
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", fmt.Sprintf("%s Read: provider client not configured", spec.typeName()))
		return
	}
	var principal types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("principal"), &principal)...)
	scope := make(map[string]string, len(spec.Scope))
	for _, s := range spec.Scope {
		text, _, d := s.read(ctx, req.Config)
		resp.Diagnostics.Append(d...)
		scope[s.Name] = text
	}
	if resp.Diagnostics.HasError() {
		return
	}
	sn, err := spec.open(ctx, d.client, scope)
	if err != nil && spec.Gone != nil && spec.Gone(err) && spec.GoneMessage != nil {
		resp.Diagnostics.AddError("Read error", spec.GoneMessage(scope))
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Read error", spec.namespaceDiagnostic(err))
		return
	}
	details, err := aclPermissionsSettledDetails(ctx, sn, principal.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("getting principal permissions: %s", err))
		return
	}
	if !details.PrincipalFound {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("no active identity exists for the principal %q", principal.ValueString()))
		return
	}
	explicit, diags := aclPermissionsMap(ctx, details.Explicit)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.State.Raw = req.Config.Raw
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), fmt.Sprintf("%s/%s", sn.GetToken(), principal.ValueString()))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("permissions"), explicit)...)
	resp.Diagnostics.Append(aclPermissionsSetComputed(ctx, &resp.State, details)...)
}

// The service is eventually consistent after an ACL write, and the replicas that answer a read do not all see it at
// the same moment, so a data source that reads straight after the resource it depends on can get the old entry. The
// data source reads until two reads in a row agree. Variables so the unit tests can shorten them.
var (
	aclPermissionsDataSettleInterval time.Duration // zero: the retry package's default
	aclPermissionsDataSettleTimeout  time.Duration // zero: the retry package's default
)

// aclPermissionsSettledDetails reads the principal's entry until two consecutive reads are the same, or the settle
// timeout passes (the last read is then returned: the entry may simply be changing).
func aclPermissionsSettledDetails(ctx context.Context, sn *securityhelper.SecurityNamespace, principal string) (*securityhelper.PrincipalACEDetails, error) {
	details, err := retry.UntilAgree(ctx, retry.Options{
		What:     fmt.Sprintf("the entry of %q to stop changing", principal),
		Timeout:  aclPermissionsDataSettleTimeout,
		Interval: aclPermissionsDataSettleInterval,
	}, func(context.Context) (*securityhelper.PrincipalACEDetails, error) {
		return sn.GetPrincipalACEDetails(principal)
	}, func(a, b *securityhelper.PrincipalACEDetails) bool { return reflect.DeepEqual(a, b) })
	if retry.IsTimeout(err) && !errors.Is(err, context.DeadlineExceeded) {
		return details, nil
	}
	return details, err
}
