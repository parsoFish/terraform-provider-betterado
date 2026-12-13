package taskagent

import (
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/elastic"
)

// elasticPoolOSTypes and elasticPoolOrchestrationTypes list the values the API
// accepts, in the case it returns them.
var (
	elasticPoolOSTypes = []string{
		string(elastic.OperatingSystemTypeValues.Windows),
		string(elastic.OperatingSystemTypeValues.Linux),
	}
	elasticPoolOrchestrationTypes = []string{
		string(elastic.OrchestrationTypeValues.Uniform),
		string(elastic.OrchestrationTypeValues.Flexible),
	}
)
