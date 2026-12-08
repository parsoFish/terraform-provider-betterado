//go:build (all || resource_audit_stream) && !exclude_resource_audit_stream

package acceptancetests

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// auditStreamWriteEnv opts a run in to creating an audit stream in the live
// organisation. The service starts a new stream enabled, so for a moment the
// organisation's audit log is aimed at the endpoint the stream names; the test
// names a reserved example domain and disables the stream at once, but only an
// operator may accept that, so these tests never write unless the variable is set.
const auditStreamWriteEnv = "AZDO_TEST_ORG_WRITE_AUDIT_STREAM"

func auditStreamRequireWriteOptIn(t *testing.T) {
	t.Helper()
	if os.Getenv(auditStreamWriteEnv) == "" {
		t.Skipf("%s not set: creating an audit stream in the live organisation needs an explicit operator opt-in", auditStreamWriteEnv)
	}
}

func auditStreamDirectClient() (*client.AggregatedClient, error) {
	return client.GetAzdoClient(
		azuredevops.NewAuthProviderPAT(os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN")),
		os.Getenv("AZDO_ORG_SERVICE_URL"),
	)
}

// auditStreamCheckDestroy asserts every stream of the state is gone from the
// service; it looks until the service stops returning it.
func auditStreamCheckDestroy(s *terraform.State) error {
	clients, err := auditStreamDirectClient()
	if err != nil {
		return fmt.Errorf("auditStreamCheckDestroy: building the client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_audit_stream" {
			continue
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return fmt.Errorf("auditStreamCheckDestroy: %q is not a stream id: %w", res.Primary.ID, err)
		}
		err = testutils.EventuallyGone(func() error {
			stream, getErr := clients.AuditStreamsClient.GetStream(clients.Ctx, id)
			if getErr != nil {
				if utils.ResponseWasNotFound(getErr) {
					return nil
				}
				return getErr
			}
			if stream != nil && stream.ID != 0 && stream.Status != "deleted" {
				return fmt.Errorf("audit stream %d still exists with status %q", id, stream.Status)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// auditStreamCaptureEvidence records the stream the service holds, read back
// through the API, as live evidence. The sink inputs are left out.
func auditStreamCaptureEvidence(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[node]
		if !ok {
			return nil
		}
		id, err := strconv.Atoi(res.Primary.ID)
		if err != nil {
			return nil
		}
		clients, err := auditStreamDirectClient()
		if err != nil {
			return nil
		}
		stream, err := clients.AuditStreamsClient.GetStream(clients.Ctx, id)
		if err != nil || stream == nil {
			return nil
		}
		stream.ConsumerInputs = nil
		url := strings.Replace(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"), "https://dev.azure.com/", "https://auditservice.dev.azure.com/", 1) +
			"/_apis/audit/streams/" + res.Primary.ID + "?api-version=7.1-preview.1"
		_ = testutils.CaptureLiveEvidence("acceptance-resource-audit-stream", url, stream)
		return nil
	}
}

// hclAuditStream returns HCL for a Splunk stream aimed at a made-up endpoint of
// a reserved example domain; token varies the secret input.
func hclAuditStream(name, token, status string) string {
	return fmt.Sprintf(`
resource "betterado_audit_stream" "test" {
  consumer_type = "Splunk"
  display_name  = %[1]q
  status        = %[3]q
  consumer_inputs = {
    SplunkUrl                 = "https://%[1]s.example.com:8088"
    SplunkEventCollectorToken = %[2]q
  }
  days_to_backfill = 0
}
`, name, token, status)
}

func hclAuditStreamDataSource() string {
	return `
data "betterado_audit_stream" "test" {
  stream_id = betterado_audit_stream.test.stream_id
}
`
}

// TestAccAuditStream_complete covers the stream and its data source: apply a
// disabled stream with non-default values, idempotency, an in-place update of
// the label and a secret input, the data source by id, then import. The stream
// is created by the test, named by GenerateResourceName(), points at a reserved
// example domain, is never enabled by the test, and is removed. Skipped unless
// AZDO_TEST_ORG_WRITE_AUDIT_STREAM is set.
func TestAccAuditStream_complete(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_audit_stream")
	auditStreamRequireWriteOptIn(t)

	name := testutils.GenerateResourceName()
	renamed := name + "-upd"
	token := uuid.NewString()
	rotated := uuid.NewString()
	node := "betterado_audit_stream.test"
	ds := "data.betterado_audit_stream.test"

	first := hclAuditStream(name, token, "disabledByUser")
	second := hclAuditStream(renamed, rotated, "disabledByUser") + hclAuditStreamDataSource()

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		CheckDestroy:             auditStreamCheckDestroy,
		Steps: []resource.TestStep{
			{
				Config: first,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet(node, "id"),
					resource.TestCheckResourceAttrPair(node, "stream_id", node, "id"),
					resource.TestCheckResourceAttr(node, "consumer_type", "Splunk"),
					resource.TestCheckResourceAttr(node, "display_name", name),
					resource.TestCheckResourceAttr(node, "status", "disabledByUser"),
					resource.TestCheckResourceAttr(node, "days_to_backfill", "0"),
					resource.TestCheckResourceAttr(node, "consumer_inputs.SplunkUrl", "https://"+name+".example.com:8088"),
					resource.TestCheckResourceAttr(node, "consumer_inputs.SplunkEventCollectorToken", token),
					resource.TestCheckResourceAttrSet(node, "created_time"),
					auditStreamCaptureEvidence(node),
				),
			},
			{Config: first, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				Config: second,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(node, "display_name", renamed),
					resource.TestCheckResourceAttr(node, "status", "disabledByUser"),
					resource.TestCheckResourceAttr(node, "consumer_inputs.SplunkEventCollectorToken", rotated),
					resource.TestCheckResourceAttrSet(node, "updated_time"),
					resource.TestCheckResourceAttrPair(ds, "stream_id", node, "stream_id"),
					resource.TestCheckResourceAttrPair(ds, "id", node, "id"),
					resource.TestCheckResourceAttr(ds, "consumer_type", "Splunk"),
					resource.TestCheckResourceAttr(ds, "display_name", renamed),
					resource.TestCheckResourceAttr(ds, "status", "disabledByUser"),
					resource.TestCheckResourceAttrSet(ds, "created_time"),
				),
			},
			{Config: second, PlanOnly: true, ExpectNonEmptyPlan: false},
			{
				ResourceName:      node,
				ImportState:       true,
				ImportStateVerify: true,
				// The service masks the secret input and never returns days_to_backfill.
				ImportStateVerifyIgnore: []string{"consumer_inputs", "days_to_backfill"},
			},
		},
	})
}

// TestAccAuditStream_rejectsInvalidConfiguration plans configurations the
// provider must refuse before any request is sent. It writes nothing, so it
// runs without the opt-in.
func TestAccAuditStream_rejectsInvalidConfiguration(t *testing.T) {
	testutils.SkipHeldBack(t, "betterado_audit_stream")
	name := testutils.GenerateResourceName()
	invalid := func(body string) string {
		return fmt.Sprintf(`
resource "betterado_audit_stream" "test" {
  display_name = %q
%s
}
`, name, body)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testutils.PreCheck(t, nil) },
		ProtoV6ProviderFactories: testutils.GetProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      invalid(`consumer_type = "kafka"` + "\n" + `consumer_inputs = { Url = "https://x.example.com" }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid consumer_type`),
			},
			{
				Config:      invalid(`consumer_type = "Splunk"` + "\n" + `consumer_inputs = { SplunkUrl = "https://x.example.com" }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`SplunkEventCollectorToken`),
			},
			{
				Config: invalid(`consumer_type = "Splunk"` + "\n" + `status = "disabledBySystem"` + "\n" +
					`consumer_inputs = { SplunkUrl = "https://x.example.com", SplunkEventCollectorToken = "t" }`),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid Attribute Value`),
			},
		},
	})
}
