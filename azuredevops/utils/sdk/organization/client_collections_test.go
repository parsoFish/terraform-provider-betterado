//go:build all || organization

package organization

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type organizationRecordedRequest struct {
	Method      string
	Path        string
	Accept      string
	ContentType string
	Body        []byte
}

// organizationCollectionsTestClient serves one canned answer on a vssps-shaped address and
// records the request it received.
func organizationCollectionsTestClient(t *testing.T, status int, contentType, body string, got *organizationRecordedRequest) Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		*got = organizationRecordedRequest{Method: r.Method, Path: r.URL.Path, Accept: r.Header.Get("Accept"), ContentType: r.Header.Get("Content-Type"), Body: raw}
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(server.Close)
	connection := &azuredevops.Connection{BaseUrl: server.URL}
	return &ClientImpl{Client: *connection.GetClientByUrl(server.URL), Vssps: *connection.GetClientByUrl(server.URL), VsspsUrl: server.URL}
}

func organizationString(v string) *string { return &v }

func TestNewClient_BindsTheVsspsHost(t *testing.T) {
	impl, ok := NewClient(context.Background(), &azuredevops.Connection{BaseUrl: "https://dev.azure.com/contoso"}).(*ClientImpl)
	require.True(t, ok)
	assert.Equal(t, "https://vssps.dev.azure.com/contoso", impl.VsspsUrl)
}

func TestGetCurrentOrganization(t *testing.T) {
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusOK, "application/json", `{"id":"acc-1","name":"Pacc-1","type":"personal","status":"enabled","preferredRegion":"EAU","preferredGeography":"AU","collections":[{"id":"col-1","name":"Contoso","data":{}}],"dateCreated":"2024-06-19T08:45:08.963Z","properties":{}}`, &got)
	account, err := client.GetCurrentOrganization(context.Background())
	require.NoError(t, err)
	assert.Equal(t, http.MethodGet, got.Method)
	assert.Equal(t, "/_apis/Organization/Organizations/me", got.Path)
	assert.Equal(t, "application/json;api-version=7.1-preview.1", got.Accept)
	assert.Equal(t, "acc-1", *account.Id)
	assert.Equal(t, "personal", *account.Type)
	require.Len(t, *account.Collections, 1)
	assert.Equal(t, "Contoso", *(*account.Collections)[0].Name)

	client = organizationCollectionsTestClient(t, http.StatusOK, "application/json", `[`, &got)
	_, err = client.GetCurrentOrganization(context.Background())
	assert.Error(t, err, "a malformed account is an error")
}

func TestCollectionWrites(t *testing.T) {
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusOK, "application/json", `{"id":"col-1","name":"Fabrikam"}`, &got)

	created, err := client.CreateCollection(context.Background(), CreateCollectionArgs{Collection: &CollectionSpec{Name: organizationString("Fabrikam"), PreferredRegion: organizationString("EAU")}})
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, got.Method)
	assert.Equal(t, "/_apis/Organization/Collections", got.Path)
	assert.JSONEq(t, `{"name":"Fabrikam","preferredRegion":"EAU"}`, string(got.Body))
	assert.Equal(t, "Fabrikam", *created.Name)

	updated, err := client.UpdateCollection(context.Background(), UpdateCollectionArgs{CollectionId: organizationString("col-1"), Collection: &CollectionSpec{Owner: organizationString("owner-1")}})
	require.NoError(t, err)
	assert.Equal(t, http.MethodPatch, got.Method)
	assert.Equal(t, "/_apis/Organization/Collections/col-1", got.Path)
	assert.JSONEq(t, `{"owner":"owner-1"}`, string(got.Body), "a nil field is not sent")
	assert.Equal(t, "col-1", *updated.Id)

	require.NoError(t, client.DeleteCollection(context.Background(), DeleteCollectionArgs{CollectionId: organizationString("col-1")}))
	assert.Equal(t, http.MethodDelete, got.Method)
	assert.Equal(t, "/_apis/Organization/Collections/col-1", got.Path)
}

func TestCollectionWrites_EmptyAnswerAndArguments(t *testing.T) {
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusNoContent, "", ``, &got)
	updated, err := client.UpdateCollection(context.Background(), UpdateCollectionArgs{CollectionId: organizationString("col-1"), Collection: &CollectionSpec{Name: organizationString("x")}})
	require.NoError(t, err)
	assert.Nil(t, updated, "an empty answer is no collection")

	_, err = client.CreateCollection(context.Background(), CreateCollectionArgs{})
	assert.Error(t, err)
	_, err = client.CreateCollection(context.Background(), CreateCollectionArgs{Collection: &CollectionSpec{Name: organizationString(" ")}})
	assert.Error(t, err)
	_, err = client.UpdateCollection(context.Background(), UpdateCollectionArgs{Collection: &CollectionSpec{}})
	assert.Error(t, err)
	_, err = client.UpdateCollection(context.Background(), UpdateCollectionArgs{CollectionId: organizationString("c")})
	assert.Error(t, err)
	assert.Error(t, client.DeleteCollection(context.Background(), DeleteCollectionArgs{}))
}

func TestCollectionWrites_ServiceErrorIsReturned(t *testing.T) {
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusForbidden, "application/json", `{"message":"no"}`, &got)
	err := client.DeleteCollection(context.Background(), DeleteCollectionArgs{CollectionId: organizationString("col-1")})
	assert.Equal(t, http.StatusForbidden, azuredevops.StatusCodeOf(err))
}

func TestPropertyUpdates_SendAJsonPatch(t *testing.T) {
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusOK, "application/json", `{}`, &got)
	operations := []PropertyOperation{
		{Op: "add", Name: "test-acc-key", Value: "v"},
		{Op: "REPLACE", Name: "/other", Value: 3},
		{Op: "remove", Name: "gone", Value: "ignored"},
	}
	require.NoError(t, client.UpdateCollectionProperties(context.Background(), UpdateCollectionPropertiesArgs{CollectionId: organizationString("col-1"), Operations: &operations}))
	assert.Equal(t, http.MethodPatch, got.Method)
	assert.Equal(t, "/_apis/Organization/Collections/col-1/Properties", got.Path)
	assert.Equal(t, "application/json-patch+json;charset=utf-8", got.ContentType)
	assert.JSONEq(t, `[{"op":"add","path":"/test-acc-key","value":"v"},{"op":"replace","path":"/other","value":3},{"op":"remove","path":"/gone"}]`, string(got.Body))

	require.NoError(t, client.UpdateOrganizationProperties(context.Background(), UpdateOrganizationPropertiesArgs{OrganizationId: organizationString("acc-1"), Operations: &operations}))
	assert.Equal(t, "/_apis/Organization/Organizations/acc-1/Properties", got.Path)
}

func TestPropertyUpdates_RejectBadArguments(t *testing.T) {
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusOK, "", ``, &got)
	good := []PropertyOperation{{Op: "add", Name: "k", Value: 1}}
	empty := []PropertyOperation{}
	badOp := []PropertyOperation{{Op: "move", Name: "k"}}
	noName := []PropertyOperation{{Op: "add", Name: " "}}
	ctx := context.Background()
	assert.Error(t, client.UpdateCollectionProperties(ctx, UpdateCollectionPropertiesArgs{Operations: &good}))
	assert.Error(t, client.UpdateCollectionProperties(ctx, UpdateCollectionPropertiesArgs{CollectionId: organizationString("c")}))
	assert.Error(t, client.UpdateCollectionProperties(ctx, UpdateCollectionPropertiesArgs{CollectionId: organizationString("c"), Operations: &empty}))
	assert.Error(t, client.UpdateCollectionProperties(ctx, UpdateCollectionPropertiesArgs{CollectionId: organizationString("c"), Operations: &badOp}))
	assert.Error(t, client.UpdateOrganizationProperties(ctx, UpdateOrganizationPropertiesArgs{OrganizationId: organizationString("a"), Operations: &noName}))
	assert.Error(t, client.UpdateOrganizationProperties(ctx, UpdateOrganizationPropertiesArgs{Operations: &good}))
	assert.Empty(t, got.Method, "no request is sent for a bad argument")
}

func TestAvatarAndLogoRoutes(t *testing.T) {
	image := []byte{0x00, 0x89, 'P', 'N', 'G', 0x20}
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusOK, "image/png", string(image), &got)
	ctx := context.Background()

	avatar, err := client.GetCollectionAvatar(ctx, GetCollectionAvatarArgs{CollectionId: organizationString("col-1")})
	require.NoError(t, err)
	assert.Equal(t, image, avatar, "the image comes back byte for byte")
	assert.Equal(t, "/_apis/Organization/Collections/col-1/Avatar", got.Path)
	assert.Equal(t, "image/png;api-version=7.1-preview.1", got.Accept)

	require.NoError(t, client.SetCollectionAvatar(ctx, SetCollectionAvatarArgs{CollectionId: organizationString("col-1"), Image: &image}))
	assert.Equal(t, http.MethodPut, got.Method)
	assert.Equal(t, "image/png;charset=utf-8", got.ContentType)
	assert.Equal(t, image, got.Body)

	jpeg := "image/jpeg"
	require.NoError(t, client.SetOrganizationLogo(ctx, SetOrganizationLogoArgs{OrganizationId: organizationString("acc-1"), Image: &image, MediaType: &jpeg}))
	assert.Equal(t, "/_apis/Organization/Organizations/acc-1/Logo", got.Path)
	assert.Equal(t, "image/jpeg;charset=utf-8", got.ContentType)

	logo, err := client.GetOrganizationLogo(ctx, GetOrganizationLogoArgs{OrganizationId: organizationString("acc-1")})
	require.NoError(t, err)
	assert.Equal(t, image, logo)

	require.NoError(t, client.DeleteCollectionAvatar(ctx, DeleteCollectionAvatarArgs{CollectionId: organizationString("col-1")}))
	assert.Equal(t, http.MethodDelete, got.Method)
	assert.Equal(t, "/_apis/Organization/Collections/col-1/Avatar", got.Path)
	require.NoError(t, client.DeleteOrganizationLogo(ctx, DeleteOrganizationLogoArgs{OrganizationId: organizationString("acc-1")}))
	assert.Equal(t, "/_apis/Organization/Organizations/acc-1/Logo", got.Path)
}

func TestAvatarAndLogoRoutes_RejectBadArguments(t *testing.T) {
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusOK, "", ``, &got)
	ctx := context.Background()
	empty := []byte{}
	image := []byte{1}
	_, err := client.GetCollectionAvatar(ctx, GetCollectionAvatarArgs{})
	assert.Error(t, err)
	_, err = client.GetOrganizationLogo(ctx, GetOrganizationLogoArgs{})
	assert.Error(t, err)
	assert.Error(t, client.SetCollectionAvatar(ctx, SetCollectionAvatarArgs{Image: &image}))
	assert.Error(t, client.SetCollectionAvatar(ctx, SetCollectionAvatarArgs{CollectionId: organizationString("c")}))
	assert.Error(t, client.SetCollectionAvatar(ctx, SetCollectionAvatarArgs{CollectionId: organizationString("c"), Image: &empty}))
	assert.Error(t, client.SetOrganizationLogo(ctx, SetOrganizationLogoArgs{Image: &image}))
	assert.Error(t, client.DeleteCollectionAvatar(ctx, DeleteCollectionAvatarArgs{}))
	assert.Error(t, client.DeleteOrganizationLogo(ctx, DeleteOrganizationLogoArgs{}))
	assert.Empty(t, got.Method)
}

func TestGetOrganizationLogo_NotFoundIsReturned(t *testing.T) {
	var got organizationRecordedRequest
	client := organizationCollectionsTestClient(t, http.StatusNotFound, "text/plain", `The controller for path was not found`, &got)
	_, err := client.GetOrganizationLogo(context.Background(), GetOrganizationLogoArgs{OrganizationId: organizationString("acc-1")})
	assert.True(t, azuredevops.IsNotFound(err), "%v", err)
}
