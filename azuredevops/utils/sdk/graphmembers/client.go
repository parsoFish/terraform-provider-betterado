// Package graphmembers is a small client for the Graph "Members" and
// "MemberLookup" routes of the vssps host. The vendored Graph SDK carries the
// models (AadGraphMember, PagedGraphMembers) but no methods for these routes.
package graphmembers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
)

const (
	// membersListLocationID is Graph/Members (list), resource version 2.
	membersListLocationID = "8b9ecdb2-b752-485a-8418-cc15cf12ee07"
	// memberGetLocationID is Graph/Members/{memberDescriptor}, resource version 2.
	memberGetLocationID = "b9af63a7-5db6-4af8-aae7-387f775ea9c6"
	// memberLookupLocationID is Graph/MemberLookup (POST), resource version 1.
	memberLookupLocationID = "3d74d524-ae3d-4d24-a9a7-f8a5cf82347a"

	membersAPIVersion      = "7.1-preview.2"
	memberLookupAPIVersion = "7.1-preview.1"

	continuationHeader = "X-MS-ContinuationToken"
)

// Member is a graph member. The AAD variant is a superset of the base
// GraphMember, so one type carries both: the AAD-only fields are nil for
// members of other origins.
type Member = graph.AadGraphMember

// PagedMembers is one page of the members list.
type PagedMembers struct {
	Members *[]Member
	// ContinuationToken is empty on the last page.
	ContinuationToken string
}

// Client reads graph members.
type Client interface {
	GetMember(ctx context.Context, args *GetMemberArgs) (*Member, error)
	ListMembers(ctx context.Context, args *ListMembersArgs) (*PagedMembers, error)
	LookupMembers(ctx context.Context, args *LookupMembersArgs) (*map[string]Member, error)
}

// ClientImpl is the HTTP implementation of Client.
type ClientImpl struct {
	Client azuredevops.Client
}

// NewClient returns a client bound to the Graph resource area of the connection.
func NewClient(ctx context.Context, connection *azuredevops.Connection) Client {
	c := connection.GetClientByUrl(connection.BaseUrl)
	return &ClientImpl{Client: *c}
}

// NewAreaClient returns a client bound to the Graph resource area (the vssps
// host) of the connection.
func NewAreaClient(ctx context.Context, connection *azuredevops.Connection) (Client, error) {
	c, err := connection.GetClientByResourceAreaId(ctx, graph.ResourceAreaId)
	if err != nil {
		return nil, err
	}
	return &ClientImpl{Client: *c}, nil
}

// GetMemberArgs are the arguments of GetMember.
type GetMemberArgs struct {
	MemberDescriptor *string
}

// GetMember reads one member by descriptor.
func (client *ClientImpl) GetMember(ctx context.Context, args *GetMemberArgs) (*Member, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.MemberDescriptor == nil || *args.MemberDescriptor == "" {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.MemberDescriptor"}
	}
	routeValues := map[string]string{"memberDescriptor": *args.MemberDescriptor}
	locationID := uuid.MustParse(memberGetLocationID)
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, membersAPIVersion, routeValues, nil, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	var member Member
	if err := client.Client.UnmarshalBody(resp, &member); err != nil {
		return nil, err
	}
	return &member, nil
}

// ListMembersArgs are the arguments of ListMembers.
type ListMembersArgs struct {
	// SubjectTypes narrows the result to these subject subtypes (aad, msa, svc, ...).
	SubjectTypes *[]string
	// ContinuationToken resumes after the previous page.
	ContinuationToken *string
	// ScopeDescriptor lists the members of a project or collection scope.
	ScopeDescriptor *string
}

// ListMembers reads one page of members.
func (client *ClientImpl) ListMembers(ctx context.Context, args *ListMembersArgs) (*PagedMembers, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	queryParams := url.Values{}
	if args.SubjectTypes != nil && len(*args.SubjectTypes) > 0 {
		queryParams.Add("subjectTypes", strings.Join(*args.SubjectTypes, ","))
	}
	if args.ContinuationToken != nil && *args.ContinuationToken != "" {
		queryParams.Add("continuationToken", *args.ContinuationToken)
	}
	if args.ScopeDescriptor != nil && *args.ScopeDescriptor != "" {
		queryParams.Add("scopeDescriptor", *args.ScopeDescriptor)
	}
	locationID := uuid.MustParse(membersListLocationID)
	resp, err := client.Client.Send(ctx, http.MethodGet, locationID, membersAPIVersion, nil, queryParams, nil, "", "application/json", nil)
	if err != nil {
		return nil, err
	}
	members := []Member{}
	if err := client.Client.UnmarshalCollectionBody(resp, &members); err != nil {
		return nil, err
	}
	return &PagedMembers{Members: &members, ContinuationToken: resp.Header.Get(continuationHeader)}, nil
}

// LookupMembersArgs are the arguments of LookupMembers.
type LookupMembersArgs struct {
	Descriptors *[]string
}

// LookupMembers resolves a batch of descriptors to members. The result is
// keyed by descriptor; descriptors the service did not resolve (a null entry)
// are absent.
func (client *ClientImpl) LookupMembers(ctx context.Context, args *LookupMembersArgs) (*map[string]Member, error) {
	if args == nil {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args"}
	}
	if args.Descriptors == nil || len(*args.Descriptors) == 0 {
		return nil, &azuredevops.ArgumentNilError{ArgumentName: "args.Descriptors"}
	}
	keys := make([]graph.GraphSubjectLookupKey, 0, len(*args.Descriptors))
	for _, d := range *args.Descriptors {
		descriptor := d
		keys = append(keys, graph.GraphSubjectLookupKey{Descriptor: &descriptor})
	}
	body, err := json.Marshal(graph.GraphSubjectLookup{LookupKeys: &keys})
	if err != nil {
		return nil, err
	}
	locationID := uuid.MustParse(memberLookupLocationID)
	resp, err := client.Client.Send(ctx, http.MethodPost, locationID, memberLookupAPIVersion, nil, nil, bytes.NewReader(body), "application/json", "application/json", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	return parseLookupBody(raw)
}

// parseLookupBody reads the lookup response: a map keyed by descriptor, either
// bare or wrapped in the collection envelope {"count":N,"value":{...}}. A null
// entry is dropped.
func parseLookupBody(raw []byte) (*map[string]Member, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("decoding member lookup response: %w", err)
	}
	if wrapped, ok := entries["value"]; ok {
		if _, hasCount := entries["count"]; hasCount {
			entries = nil
			if err := json.Unmarshal(wrapped, &entries); err != nil {
				return nil, fmt.Errorf("decoding member lookup response value: %w", err)
			}
		}
	}
	out := make(map[string]Member, len(entries))
	for descriptor, entry := range entries {
		if bytes.Equal(bytes.TrimSpace(entry), []byte("null")) {
			continue
		}
		var member Member
		if err := json.Unmarshal(entry, &member); err != nil {
			return nil, fmt.Errorf("decoding member %q: %w", descriptor, err)
		}
		out[descriptor] = member
	}
	return &out, nil
}
