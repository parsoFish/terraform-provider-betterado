package serviceendpoint

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// The envelope's view of the service endpoint API. A typed resource builds its
// own request and keeps only the fields it models; the envelope client sits
// between the resource and the SDK to
//
//   - add the envelope's writable fields (owner, is_disabled,
//     service_management_reference) to a create or update,
//   - capture the object the service returns, so the envelope attributes are
//     set from the write's own response (or the read's) and never from an extra
//     read that may still show the old state,
//   - wait until a freshly written endpoint reports isReady, and fail with the
//     service's own message when its operation status says it failed,
//   - ask for deep deletion when the practitioner set delete_service_principal.
//
// What a call should do travels in the context (envelopeCall), so one client
// serves every concurrent call.

var (
	// envelopeReadyTimeout bounds the wait for isReady after a write.
	envelopeReadyTimeout = 5 * time.Minute
	// envelopeReadyInterval is the pause between reads while waiting.
	envelopeReadyInterval time.Duration // zero: the retry package's default
	// envelopeVisibleTimeout bounds the wait for a written endpoint to become readable.
	envelopeVisibleTimeout = 20 * time.Second
)

const envOperationStateFailed = "failed"

// envelopeOverrides are the writable envelope values of one write; a nil
// pointer means "leave the resource's own request alone".
type envelopeOverrides struct {
	owner                      *string
	isDisabled                 *bool
	serviceManagementReference *string
}

// envelopeCall is the per-call state shared between the wrapper and the client.
type envelopeCall struct {
	mu        sync.Mutex
	overrides envelopeOverrides
	deep      bool
	endpoint  *serviceendpoint.ServiceEndpoint
	fromWrite bool
	// notReady is why a written endpoint did not become ready; the wrapper
	// reports it after the resource has stored the endpoint, so the object that
	// exists is tracked (tainted) and not orphaned.
	notReady error
}

type envelopeCallKey struct{}

func withEnvelopeCall(ctx context.Context, call *envelopeCall) context.Context {
	return context.WithValue(ctx, envelopeCallKey{}, call)
}

func envelopeCallFrom(ctx context.Context) *envelopeCall {
	call, _ := ctx.Value(envelopeCallKey{}).(*envelopeCall)
	return call
}

// capture records the endpoint a call produced. A write's response wins over a
// later read of the same call.
func (c *envelopeCall) capture(ep *serviceendpoint.ServiceEndpoint, fromWrite bool) {
	if c == nil || ep == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fromWrite && !fromWrite {
		return
	}
	c.endpoint = ep
	c.fromWrite = fromWrite || c.fromWrite
}

func (c *envelopeCall) setNotReady(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.notReady = err
}

func (c *envelopeCall) notReadyError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.notReady
}

// captured returns the endpoint the call produced, nil when none was seen.
func (c *envelopeCall) captured() *serviceendpoint.ServiceEndpoint {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.endpoint
}

// envelopeServiceEndpointClient wraps the SDK client; every method it does not
// override passes straight through.
type envelopeServiceEndpointClient struct {
	serviceendpoint.Client
}

// withEnvelopeClient returns a copy of the aggregated client whose service
// endpoint client is the envelope client; the original is not changed.
func withEnvelopeClient(agg *client.AggregatedClient) *client.AggregatedClient {
	if agg == nil || agg.ServiceEndpointClient == nil {
		return agg
	}
	if _, already := agg.ServiceEndpointClient.(*envelopeServiceEndpointClient); already {
		return agg
	}
	wrapped := *agg
	wrapped.ServiceEndpointClient = &envelopeServiceEndpointClient{Client: agg.ServiceEndpointClient}
	return &wrapped
}

// apply copies the endpoint and sets the writable envelope values.
func (o envelopeOverrides) apply(ep *serviceendpoint.ServiceEndpoint) *serviceendpoint.ServiceEndpoint {
	if ep == nil {
		return nil
	}
	out := *ep
	if o.owner != nil {
		out.Owner = o.owner
	}
	if o.isDisabled != nil {
		out.IsDisabled = o.isDisabled
	}
	if o.serviceManagementReference != nil {
		out.ServiceManagementReference = o.serviceManagementReference
	}
	return &out
}

func (c *envelopeServiceEndpointClient) CreateServiceEndpoint(ctx context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
	call := envelopeCallFrom(ctx)
	if call == nil {
		return c.Client.CreateServiceEndpoint(ctx, args)
	}
	project := envelopeProjectOf(args.Endpoint)
	args.Endpoint = call.overrides.apply(args.Endpoint)
	created, err := c.Client.CreateServiceEndpoint(ctx, args)
	if err != nil {
		return created, err
	}
	return c.finishWrite(ctx, call, created, project)
}

func (c *envelopeServiceEndpointClient) UpdateServiceEndpoint(ctx context.Context, args serviceendpoint.UpdateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
	call := envelopeCallFrom(ctx)
	if call == nil {
		return c.Client.UpdateServiceEndpoint(ctx, args)
	}
	project := envelopeProjectOf(args.Endpoint)
	args.Endpoint = call.overrides.apply(args.Endpoint)
	updated, err := c.Client.UpdateServiceEndpoint(ctx, args)
	if err != nil {
		return updated, err
	}
	return c.finishWrite(ctx, call, updated, project)
}

func (c *envelopeServiceEndpointClient) DeleteServiceEndpoint(ctx context.Context, args serviceendpoint.DeleteServiceEndpointArgs) error {
	if call := envelopeCallFrom(ctx); call != nil && call.deep {
		deep := true
		args.Deep = &deep
	}
	return c.Client.DeleteServiceEndpoint(ctx, args)
}

func (c *envelopeServiceEndpointClient) GetServiceEndpointDetails(ctx context.Context, args serviceendpoint.GetServiceEndpointDetailsArgs) (*serviceendpoint.ServiceEndpoint, error) {
	ep, err := c.Client.GetServiceEndpointDetails(ctx, args)
	if err == nil {
		envelopeCallFrom(ctx).capture(ep, false)
	}
	return ep, err
}

func (c *envelopeServiceEndpointClient) GetServiceEndpointsByNames(ctx context.Context, args serviceendpoint.GetServiceEndpointsByNamesArgs) (*[]serviceendpoint.ServiceEndpoint, error) {
	eps, err := c.Client.GetServiceEndpointsByNames(ctx, args)
	if err == nil && eps != nil && len(*eps) > 0 {
		envelopeCallFrom(ctx).capture(&(*eps)[0], false)
	}
	return eps, err
}

// finishWrite waits for the written endpoint to be ready, takes its timestamps
// from a read and records it.
func (c *envelopeServiceEndpointClient) finishWrite(ctx context.Context, call *envelopeCall, written *serviceendpoint.ServiceEndpoint, project string) (*serviceendpoint.ServiceEndpoint, error) {
	if written == nil {
		return written, nil
	}
	call.capture(written, true)
	latest, err := c.waitUntilReady(ctx, written, project)
	if err != nil {
		call.capture(latest, true)
		call.setNotReady(err)
		return latest, nil
	}
	call.capture(c.withStoredValues(ctx, latest, written, project), true)
	return latest, nil
}

// withStoredValues returns a copy of the endpoint whose creation and
// modification dates, project references (with their names) and, when the
// write's response lacks it, modifier are the ones a read returns. A write echoes the exact
// time it took, to 7 fractional digits; the service stores it at a coarser
// grain (about 3.3 ms) and every read returns the stored value, so state built
// from the write's dates would differ from the next read by a millisecond or
// two. Nothing else is taken from the read, so a stale read cannot undo what
// was written. When the endpoint cannot be read
// in time the write's dates stand and the next refresh corrects them.
func (c *envelopeServiceEndpointClient) withStoredValues(ctx context.Context, latest, written *serviceendpoint.ServiceEndpoint, project string) *serviceendpoint.ServiceEndpoint {
	out := *latest
	if latest != written {
		return &out // the wait already read it
	}
	if latest.Id == nil || project == "" {
		return &out
	}
	id := *latest.Id
	read, err := retry.UntilValue(ctx, retry.Options{
		What:      "the service endpoint to be readable for its timestamps",
		Timeout:   envelopeVisibleTimeout,
		Interval:  envelopeReadyInterval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*serviceendpoint.ServiceEndpoint, bool, error) {
		read, err := c.Client.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{EndpointId: &id, Project: &project})
		return read, err == nil && read != nil && read.Id != nil, err
	})
	if err != nil {
		if retry.IsTimeout(err) {
			tflog.Warn(ctx, "the service endpoint was not readable in time for its timestamps; the write's are used", map[string]any{"id": id.String()})
		} else if ctx.Err() == nil {
			tflog.Warn(ctx, "could not read the service endpoint back for its timestamps; the write's are used", map[string]any{"id": id.String(), "error": err.Error()})
		}
		return &out
	}
	out.CreationDate = read.CreationDate
	out.ModificationDate = read.ModificationDate
	if out.ModifiedBy == nil {
		out.ModifiedBy = read.ModifiedBy // an update's response does not name the modifier
	}
	if read.ServiceEndpointProjectReferences != nil {
		out.ServiceEndpointProjectReferences = read.ServiceEndpointProjectReferences // a write's carry no project names
	}
	return &out
}

// waitUntilReady returns the endpoint once it reports isReady (an endpoint
// that does not report it at all is taken as ready). It polls the read until
// then, bounded by envelopeReadyTimeout, and stops with the service's message
// when the operation status says the operation failed. On an error it still
// returns the latest endpoint it saw.
func (c *envelopeServiceEndpointClient) waitUntilReady(ctx context.Context, ep *serviceendpoint.ServiceEndpoint, project string) (*serviceendpoint.ServiceEndpoint, error) {
	current := ep
	verdict := func() (done bool, err error) {
		if failure := envelopeOperationFailure(current); failure != nil && !envelopeIsReady(current) {
			return false, fmt.Errorf("service endpoint %s: %w", envelopeID(current), failure)
		}
		// no way to read it again: the write's answer is all there is
		return envelopeIsReady(current) || current.Id == nil || project == "", nil
	}
	if done, err := verdict(); done || err != nil {
		return current, err
	}
	id := *current.Id
	// The first read waits: the write's answer says the endpoint is not ready yet.
	err := retry.Until(ctx, retry.Options{
		What:     fmt.Sprintf("service endpoint %s to become ready", id),
		Timeout:  envelopeReadyTimeout, // cloud endpoints are provisioned in the background
		Delay:    envelopeReadyInterval,
		Interval: envelopeReadyInterval,
	}, func(ctx context.Context) (bool, error) {
		next, err := c.Client.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &id,
			Project:    &project,
		})
		if err != nil {
			return false, fmt.Errorf("reading service endpoint %s while waiting for it to become ready: %w", id, err)
		}
		if next != nil {
			current = next
		}
		return verdict()
	})
	if err != nil {
		return current, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("timed out after %s waiting for service endpoint %s to become ready", t.Timeout, id)
		})
	}
	return current, nil
}

func envelopeIsReady(ep *serviceendpoint.ServiceEndpoint) bool {
	return ep.IsReady == nil || *ep.IsReady
}

func envelopeID(ep *serviceendpoint.ServiceEndpoint) string {
	if ep == nil || ep.Id == nil {
		return "<unknown>"
	}
	return ep.Id.String()
}

// envelopeOperationFailure returns an error carrying the service's message
// when the endpoint's operation status is a failure.
func envelopeOperationFailure(ep *serviceendpoint.ServiceEndpoint) error {
	status, err := envDecodeOperationStatus(ep.OperationStatus)
	if err != nil {
		return err
	}
	if status == nil || status.State == nil || !strings.EqualFold(*status.State, envOperationStateFailed) {
		return nil
	}
	message := "no message"
	if status.StatusMessage != nil && *status.StatusMessage != "" {
		message = *status.StatusMessage
	}
	return errors.New("the operation failed: " + message)
}

// envelopeProjectOf is the project a write targets: the first project the
// request references.
func envelopeProjectOf(ep *serviceendpoint.ServiceEndpoint) string {
	if ep == nil || ep.ServiceEndpointProjectReferences == nil {
		return ""
	}
	for _, ref := range *ep.ServiceEndpointProjectReferences {
		if ref.ProjectReference != nil && ref.ProjectReference.Id != nil && *ref.ProjectReference.Id != uuid.Nil {
			return ref.ProjectReference.Id.String()
		}
	}
	return ""
}

// providerAggregatedClient extracts the aggregated client from provider data.
func providerAggregatedClient(providerData any) (*client.AggregatedClient, bool) {
	agg, ok := providerData.(*client.AggregatedClient)
	return agg, ok && agg != nil
}
