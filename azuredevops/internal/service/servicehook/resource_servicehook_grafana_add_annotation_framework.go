package servicehook

import (
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// NewServicehookGrafanaAddAnnotationResource returns
// betterado_servicehook_grafana_add_annotation: a subscription whose consumer
// is Grafana and whose action adds an annotation to a dashboard when a release
// deployment completes.
func NewServicehookGrafanaAddAnnotationResource() resource.Resource {
	return newConsumerActionResource(consumerActionSpec{
		TypeSuffix:  "grafana_add_annotation",
		ConsumerID:  "grafana",
		ActionID:    "addAnnotation",
		Description: "Manages a service hooks subscription that adds an annotation to a Grafana dashboard when a release deployment completes.",
		EventTypes:  []string{"ms.vss-release.deployment-completed-event"},
		Inputs: []consumerActionInput{
			httpURLInput("url", "url", "The URL through which Grafana can be accessed to post the annotation."),
			{
				Attr:        "api_token",
				Key:         "apiToken",
				Description: "The Grafana API token that lets Azure DevOps post annotations onto dashboards.",
				Required:    true,
				Sensitive:   true,
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "tags",
				Key:         "tags",
				Description: "The tags, comma separated, that the annotation is added with.",
				Required:    true,
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "annotation_deployment_duration_window",
				Key:         "annotationDeploymentDurationWindow",
				Description: "When true the annotation spans the time from the start of the deployment to its completion; otherwise it only marks the completion.",
				Bool:        true,
			},
			{
				Attr:        "text",
				Key:         "text",
				Description: "A custom description of the annotation. When unset the service describes the release and its status. Hypertext links are allowed.",
				Validators:  consumerActionNonEmptyString(),
			},
			{
				Attr:        "dashboard_id",
				Key:         "dashboardId",
				Description: "The Grafana dashboard to annotate. When unset the annotation is added at the global level.",
				Validators:  consumerActionNonEmptyString(),
			},
			consumerActionBusinessJustificationInput(),
		},
	})
}
