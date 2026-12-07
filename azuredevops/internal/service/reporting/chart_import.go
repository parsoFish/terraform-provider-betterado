package reporting

import (
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

func pathRoot(name string) path.Path { return path.Root(name) }

// parseChartImportID splits "<project>/<chart id>".
func parseChartImportID(id string) (string, uuid.UUID, error) {
	project, chart, ok := strings.Cut(id, "/")
	if !ok || strings.TrimSpace(project) == "" {
		return "", uuid.Nil, fmt.Errorf("invalid import id %q: expected \"<project id or name>/<chart id>\"", id)
	}
	parsed, err := uuid.Parse(chart)
	if err != nil {
		return "", uuid.Nil, fmt.Errorf("invalid import id %q: the chart id is not a UUID: %w", id, err)
	}
	return project, parsed, nil
}
