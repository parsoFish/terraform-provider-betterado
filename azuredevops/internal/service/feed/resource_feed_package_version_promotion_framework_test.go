//go:build all || feed

package feed

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/packagepromotion"
)

const (
	promoFeedID    = "11111111-1111-1111-1111-111111111111"
	promoProjectID = "22222222-2222-2222-2222-222222222222"
	promoViewID    = "33333333-3333-3333-3333-333333333333"
	promoOtherView = "44444444-4444-4444-4444-444444444444"
)

// promoFakePromotion records the writes the resource sends.
type promoFakePromotion struct {
	added, removed []packagepromotion.ViewArgs
	addErr         error
	removeErr      error
}

func (f *promoFakePromotion) AddToView(_ context.Context, a packagepromotion.ViewArgs) error {
	f.added = append(f.added, a)
	return f.addErr
}

func (f *promoFakePromotion) RemoveFromView(_ context.Context, a packagepromotion.ViewArgs) error {
	f.removed = append(f.removed, a)
	return f.removeErr
}

type promoFixture struct {
	r    *feedPackageVersionPromotionResource
	feed *azdosdkmocks.MockFeedClient
	prom *promoFakePromotion
}

func newPromoFixture(t *testing.T) *promoFixture {
	t.Helper()
	feedPromotionPollInterval = time.Millisecond
	feedPromotionPollTimeout = 200 * time.Millisecond
	ctrl := gomock.NewController(t)
	f := &promoFixture{feed: azdosdkmocks.NewMockFeedClient(ctrl), prom: &promoFakePromotion{}}
	f.r = &feedPackageVersionPromotionResource{client: &client.AggregatedClient{
		FeedClient: f.feed, PackagePromotionClient: f.prom, Ctx: context.Background(),
	}}
	return f
}

func promoStatus(code int) error {
	return azuredevops.WrappedError{StatusCode: converter.Int(code), Message: converter.String("status")}
}

func promoView(id, name string) feedapi.FeedView {
	u := uuid.MustParse(id)
	return feedapi.FeedView{Id: &u, Name: &name}
}

func promoViews() *[]feedapi.FeedView {
	return &[]feedapi.FeedView{promoView(promoOtherView, "Local"), promoView(promoViewID, "Release")}
}

// promoPackages builds the GetPackages answer for one npm package with one
// version that is a member of the given views.
func promoPackages(name, version string, deleted bool, views ...feedapi.FeedView) *[]feedapi.Package {
	return &[]feedapi.Package{{
		Name: &name, NormalizedName: &name,
		Versions: &[]feedapi.MinimalPackageVersion{{Version: &version, IsDeleted: &deleted, Views: &views}},
	}}
}

func promoObject(t *testing.T, r resource.Resource, v map[string]string) (tfsdk.State, tfsdk.Plan) {
	t.Helper()
	ctx := context.Background()
	sResp := resource.SchemaResponse{}
	r.Schema(ctx, resource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError(), "schema: %v", sResp.Diagnostics)
	typ := sResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		if s, ok := v[name]; ok && s != "" {
			vals[name] = tftypes.NewValue(at, s)
		} else if s == "?" {
			vals[name] = tftypes.NewValue(at, tftypes.UnknownValue)
		} else {
			vals[name] = tftypes.NewValue(at, nil)
		}
	}
	raw := tftypes.NewValue(typ, vals)
	return tfsdk.State{Schema: sResp.Schema, Raw: raw}, tfsdk.Plan{Schema: sResp.Schema, Raw: raw}
}

func promoInputs() map[string]string {
	return map[string]string{
		"feed_id": promoFeedID, "project_id": promoProjectID, "protocol": "npm",
		"package_name": "left-pad", "package_version": "1.3.0", "view": "Release",
	}
}

func promoPlanned() map[string]string {
	in := promoInputs()
	in["id"], in["view_id"] = "?", "?"
	return in
}

func promoStored() map[string]string {
	in := promoInputs()
	in["id"] = promoProjectID + "/" + promoFeedID + "/npm/left-pad/1.3.0/Release"
	in["view_id"] = promoViewID
	return in
}

func (f *promoFixture) create(t *testing.T, in map[string]string) *resource.CreateResponse {
	t.Helper()
	st, plan := promoObject(t, f.r, in)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: st.Schema, Raw: tftypes.NewValue(st.Schema.Type().TerraformType(context.Background()), nil)}}
	f.r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	return resp
}

func (f *promoFixture) read(t *testing.T, in map[string]string) (*resource.ReadResponse, feedPackageVersionPromotionModel) {
	t.Helper()
	st, _ := promoObject(t, f.r, in)
	resp := &resource.ReadResponse{State: st}
	f.r.Read(context.Background(), resource.ReadRequest{State: st}, resp)
	var m feedPackageVersionPromotionModel
	if !resp.State.Raw.IsNull() {
		require.False(t, resp.State.Get(context.Background(), &m).HasError())
	}
	return resp, m
}

func (f *promoFixture) del(t *testing.T, in map[string]string) *resource.DeleteResponse {
	t.Helper()
	st, _ := promoObject(t, f.r, in)
	resp := &resource.DeleteResponse{State: st}
	f.r.Delete(context.Background(), resource.DeleteRequest{State: st}, resp)
	return resp
}

func TestFeedPackageVersionPromotion_Schema(t *testing.T) {
	sResp := resource.SchemaResponse{}
	(&feedPackageVersionPromotionResource{}).Schema(context.Background(), resource.SchemaRequest{}, &sResp)
	require.False(t, sResp.Diagnostics.HasError())
	require.False(t, sResp.Schema.ValidateImplementation(context.Background()).HasError())
	for _, name := range []string{"feed_id", "protocol", "package_name", "package_version", "view"} {
		assert.True(t, sResp.Schema.Attributes[name].IsRequired(), name)
	}
	assert.True(t, sResp.Schema.Attributes["project_id"].IsOptional())
	assert.True(t, sResp.Schema.Attributes["view_id"].IsComputed())
	assert.True(t, sResp.Schema.Attributes["id"].IsComputed())
}

func TestFeedPackageVersionPromotion_Create_waitsForStaleRead(t *testing.T) {
	f := newPromoFixture(t)
	f.feed.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).Return(promoViews(), nil)
	gomock.InOrder(
		// First two reads still show the version without the view (stale).
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(promoPackages("left-pad", "1.3.0", false, promoView(promoOtherView, "Local")), nil).Times(2),
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(promoPackages("left-pad", "1.3.0", false, promoView(promoOtherView, "Local"), promoView(promoViewID, "Release")), nil),
	)

	resp := f.create(t, promoPlanned())
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	require.Len(t, f.prom.added, 1)
	assert.Equal(t, packagepromotion.ViewArgs{
		Protocol: "npm", Project: promoProjectID, FeedID: promoFeedID, PackageName: "left-pad", Version: "1.3.0", ViewID: promoViewID,
	}, f.prom.added[0], "the write sends the resolved view id")

	var m feedPackageVersionPromotionModel
	require.False(t, resp.State.Get(context.Background(), &m).HasError())
	assert.Equal(t, promoViewID, m.ViewID.ValueString())
	assert.Equal(t, promoProjectID+"/"+promoFeedID+"/npm/left-pad/1.3.0/Release", m.ID.ValueString())
	assert.Equal(t, "Release", m.View.ValueString(), "view keeps what the configuration wrote")
}

func TestFeedPackageVersionPromotion_Create_acceptsViewID(t *testing.T) {
	f := newPromoFixture(t)
	in := promoPlanned()
	in["view"] = promoViewID
	delete(in, "project_id")
	f.feed.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetFeedViewsArgs) (*[]feedapi.FeedView, error) {
		assert.Nil(t, a.Project, "an organisation-scoped feed sends no project")
		return promoViews(), nil
	})
	f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(promoPackages("left-pad", "1.3.0", false, promoView(promoViewID, "Release")), nil)

	resp := f.create(t, in)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, promoViewID, f.prom.added[0].ViewID)
}

func TestFeedPackageVersionPromotion_Create_timesOutWhenViewNeverAppears(t *testing.T) {
	f := newPromoFixture(t)
	f.feed.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).Return(promoViews(), nil)
	f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(promoPackages("left-pad", "1.3.0", false), nil).AnyTimes()

	resp := f.create(t, promoPlanned())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	assert.True(t, resp.State.Raw.IsNull(), "no state is recorded for an unconfirmed write")
}

func TestFeedPackageVersionPromotion_Create_unknownView(t *testing.T) {
	f := newPromoFixture(t)
	in := promoPlanned()
	in["view"] = "Nightly"
	f.feed.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).Return(promoViews(), nil)

	resp := f.create(t, in)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Nightly")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "Release")
	assert.Empty(t, f.prom.added)
}

func TestFeedPackageVersionPromotion_Create_packageVersionNotPublished(t *testing.T) {
	f := newPromoFixture(t)
	f.prom.addErr = promoStatus(404)
	f.feed.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).Return(promoViews(), nil)

	resp := f.create(t, promoPlanned())
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Package version not found", resp.Diagnostics.Errors()[0].Summary())
}

func TestFeedPackageVersionPromotion_Create_writeErrorIsReturned(t *testing.T) {
	f := newPromoFixture(t)
	f.prom.addErr = errors.New("boom")
	f.feed.EXPECT().GetFeedViews(gomock.Any(), gomock.Any()).Return(promoViews(), nil)

	resp := f.create(t, promoPlanned())
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestFeedPackageVersionPromotion_Read(t *testing.T) {
	member := promoPackages("left-pad", "1.3.0", false, promoView(promoViewID, "Release"))

	t.Run("member keeps state and fills view_id on import", func(t *testing.T) {
		f := newPromoFixture(t)
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(member, nil)
		in := promoStored()
		delete(in, "view_id") // as after ImportState
		resp, m := f.read(t, in)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, promoViewID, m.ViewID.ValueString())
		assert.Equal(t, "left-pad", m.PackageName.ValueString())
	})

	gone := map[string]struct {
		packages *[]feedapi.Package
		err      error
	}{
		"feed deleted outside Terraform":     {err: promoStatus(404)},
		"package gone":                       {packages: &[]feedapi.Package{}},
		"version gone":                       {packages: promoPackages("left-pad", "9.9.9", false, promoView(promoViewID, "Release"))},
		"version deleted":                    {packages: promoPackages("left-pad", "1.3.0", true, promoView(promoViewID, "Release"))},
		"removed from the view":              {packages: promoPackages("left-pad", "1.3.0", false, promoView(promoOtherView, "Local"))},
		"other view with same name is a new": {packages: promoPackages("left-pad", "1.3.0", false, promoView(promoOtherView, "Release"))},
	}
	for name, c := range gone {
		t.Run(name+" removes the resource", func(t *testing.T) {
			f := newPromoFixture(t)
			f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(c.packages, c.err)
			resp, _ := f.read(t, promoStored())
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull())
		})
	}

	t.Run("any other error is returned, never read as gone", func(t *testing.T) {
		for _, err := range []error{promoStatus(500), promoStatus(403), errors.New("network")} {
			f := newPromoFixture(t)
			f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(nil, err)
			resp, _ := f.read(t, promoStored())
			require.True(t, resp.Diagnostics.HasError(), "%v", err)
			assert.False(t, resp.State.Raw.IsNull())
		}
	})
}

func TestFeedPackageVersionPromotion_Read_pagesThroughPackages(t *testing.T) {
	f := newPromoFixture(t)
	page1 := make([]feedapi.Package, feedPromotionPackagesPageSize)
	for i := range page1 {
		n := "other"
		page1[i] = feedapi.Package{Name: &n}
	}
	gomock.InOrder(
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(&page1, nil),
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, a feedapi.GetPackagesArgs) (*[]feedapi.Package, error) {
			assert.Equal(t, feedPromotionPackagesPageSize, *a.Skip)
			return promoPackages("left-pad", "1.3.0", false, promoView(promoViewID, "Release")), nil
		}),
	)
	resp, _ := f.read(t, promoStored())
	require.False(t, resp.Diagnostics.HasError())
	assert.False(t, resp.State.Raw.IsNull())
}

func TestFeedPackageVersionPromotion_Delete(t *testing.T) {
	member := promoPackages("left-pad", "1.3.0", false, promoView(promoViewID, "Release"))
	notMember := promoPackages("left-pad", "1.3.0", false, promoView(promoOtherView, "Local"))

	t.Run("removes and waits for a stale read to catch up", func(t *testing.T) {
		f := newPromoFixture(t)
		gomock.InOrder(
			f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(member, nil),    // is it a member
			f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(member, nil),    // stale after the write
			f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(notMember, nil), // caught up
		)
		resp := f.del(t, promoStored())
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		require.Len(t, f.prom.removed, 1)
		assert.Equal(t, promoViewID, f.prom.removed[0].ViewID)
	})

	t.Run("already gone is success without a write", func(t *testing.T) {
		f := newPromoFixture(t)
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(notMember, nil)
		resp := f.del(t, promoStored())
		require.False(t, resp.Diagnostics.HasError())
		assert.Empty(t, f.prom.removed)
	})

	t.Run("feed already deleted is success", func(t *testing.T) {
		f := newPromoFixture(t)
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(nil, promoStatus(404))
		resp := f.del(t, promoStored())
		require.False(t, resp.Diagnostics.HasError())
		assert.Empty(t, f.prom.removed)
	})

	t.Run("404 on the write is success", func(t *testing.T) {
		f := newPromoFixture(t)
		f.prom.removeErr = promoStatus(404)
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(member, nil)
		resp := f.del(t, promoStored())
		require.False(t, resp.Diagnostics.HasError())
	})

	t.Run("a failed write is returned", func(t *testing.T) {
		f := newPromoFixture(t)
		f.prom.removeErr = promoStatus(500)
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(member, nil)
		resp := f.del(t, promoStored())
		require.True(t, resp.Diagnostics.HasError())
	})

	t.Run("a lookup error is returned", func(t *testing.T) {
		f := newPromoFixture(t)
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(nil, promoStatus(500))
		resp := f.del(t, promoStored())
		require.True(t, resp.Diagnostics.HasError())
		assert.Empty(t, f.prom.removed)
	})

	t.Run("times out when the version never leaves the view", func(t *testing.T) {
		f := newPromoFixture(t)
		f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(member, nil).AnyTimes()
		resp := f.del(t, promoStored())
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "timed out")
	})
}

func TestFeedPackageVersionPromotion_ImportState(t *testing.T) {
	cases := map[string]struct {
		id      string
		project string
		name    string
		wantErr bool
	}{
		"project scoped":       {id: promoProjectID + "/" + promoFeedID + "/npm/left-pad/1.3.0/Release", project: promoProjectID, name: "left-pad"},
		"org scoped":           {id: promoFeedID + "/nuget/Acme.Lib/1.0.0/Release", name: "Acme.Lib"},
		"scoped npm has slash": {id: promoFeedID + "/npm/@acme/widget/2.0.0/Release", name: "@acme/widget"},
		"maven":                {id: promoFeedID + "/maven/com.acme:core/1.0/Release", name: "com.acme:core"},
		"too short":            {id: promoFeedID + "/npm/left-pad", wantErr: true},
		"feed not a uuid":      {id: "feed/npm/left-pad/1.0.0/Release", wantErr: true},
		"unknown protocol":     {id: promoFeedID + "/cargo/left-pad/1.0.0/Release", wantErr: true},
		"empty view":           {id: promoFeedID + "/npm/left-pad/1.0.0/", wantErr: true},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newPromoFixture(t)
			st, _ := promoObject(t, f.r, nil)
			resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: st.Schema, Raw: tftypes.NewValue(st.Schema.Type().TerraformType(context.Background()), nil)}}
			f.r.ImportState(context.Background(), resource.ImportStateRequest{ID: c.id}, resp)
			if c.wantErr {
				require.True(t, resp.Diagnostics.HasError())
				return
			}
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var m feedPackageVersionPromotionModel
			require.False(t, resp.State.Get(context.Background(), &m).HasError())
			assert.Equal(t, c.name, m.PackageName.ValueString())
			assert.Equal(t, c.project, m.ProjectID.ValueString())
			assert.Equal(t, "Release", m.View.ValueString())
			assert.Equal(t, c.id, m.ID.ValueString())
		})
	}
}

func TestFeedPackageVersionPromotion_ValidateConfig(t *testing.T) {
	cases := map[string]struct {
		protocol, name string
		wantErr        bool
	}{
		"maven ok":            {"maven", "com.acme:core", false},
		"maven missing colon": {"maven", "core", true},
		"npm scoped ok":       {"npm", "@acme/widget", false},
		"npm scoped bad":      {"npm", "@acme", true},
		"npm plain ok":        {"npm", "left-pad", false},
		"nuget anything":      {"nuget", "Acme.Lib", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := newPromoFixture(t)
			in := promoInputs()
			in["protocol"], in["package_name"] = c.protocol, c.name
			st, _ := promoObject(t, f.r, in)
			resp := &resource.ValidateConfigResponse{}
			f.r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: st.Schema, Raw: st.Raw}}, resp)
			assert.Equal(t, c.wantErr, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestFeedPackageVersionPromotion_LookupMatchesNormalisedNames(t *testing.T) {
	f := newPromoFixture(t)
	name, norm, ver, normVer := "Acme.Lib", "acme.lib", "1.0.0.0", "1.0.0"
	pkgs := &[]feedapi.Package{{Name: &name, NormalizedName: &norm, Versions: &[]feedapi.MinimalPackageVersion{{Version: &ver, NormalizedVersion: &normVer, Views: &[]feedapi.FeedView{promoView(promoViewID, "Release")}}}}}
	f.feed.EXPECT().GetPackages(gomock.Any(), gomock.Any()).Return(pkgs, nil)
	l, err := feedPromotionLookupVersion(context.Background(), f.feed, feedPromotionKey{feedID: promoFeedID, protocol: "nuget", packageName: "acme.LIB", version: "1.0.0"})
	require.NoError(t, err)
	assert.True(t, l.found)
	assert.NotNil(t, l.view(promoViewID, ""))
	assert.NotNil(t, l.view("", "release"))
	assert.Nil(t, l.view(promoOtherView, "Release"), "a view id never falls back to the name")
}
