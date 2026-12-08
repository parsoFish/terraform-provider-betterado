package build

// pipeline_authorization_id.go — the composite ID of betterado_pipeline_authorization:
// `<project_id>/<type>/<resource_id>` plus optional `;pipeline_project_id=...;pipeline_id=...`.

import (
	"fmt"
	"strconv"
	"strings"
)

type pipelineAuthorizationId struct {
	projectId         string
	typ               string
	resourceId        string
	pipelineProjectId *string
	pipelineId        *int
}

func (pipelineAuthorizationId) pipelineProjectIdKey() string {
	return "pipeline_project_id"
}

func (pipelineAuthorizationId) pipelineIdKey() string {
	return "pipeline_id"
}

func (id pipelineAuthorizationId) id() string {
	output := fmt.Sprintf("%s/%s/%s", id.projectId, id.typ, id.resourceId)
	if id.pipelineProjectId != nil {
		output += fmt.Sprintf(";%s=%s", id.pipelineProjectIdKey(), *id.pipelineProjectId)
	}
	if id.pipelineId != nil {
		output += fmt.Sprintf(";%s=%s", id.pipelineIdKey(), strconv.Itoa(*id.pipelineId))
	}
	return output
}

func parsePipelineAuthorizationId(id string) (*pipelineAuthorizationId, error) {
	var output pipelineAuthorizationId
	segs := strings.Split(id, ";")
	ssegs := strings.Split(segs[0], "/")
	if len(ssegs) != 3 {
		return nil, fmt.Errorf("invalid id, expect base part to be `<project_id>/<type>/<resource_id>`, got=%s", segs[0])
	}
	output.projectId = ssegs[0]
	output.typ = ssegs[1]
	output.resourceId = ssegs[2]

	pairs := [][2]string{}
	for i, seg := range segs {
		if i == 0 {
			continue
		}
		k, v, ok := strings.Cut(seg, "=")
		if !ok {
			return nil, fmt.Errorf("invalid id, expect optional part to be `<key>=<value>`, got=%s", seg)
		}
		pairs = append(pairs, [2]string{k, v})
	}

	for _, pair := range pairs {
		k, v := pair[0], pair[1]
		switch k {
		case output.pipelineProjectIdKey():
			output.pipelineProjectId = &v
		case output.pipelineIdKey():
			n, err := strconv.Atoi(v)
			if err != nil {
				return nil, err
			}
			output.pipelineId = &n
		default:
			return nil, fmt.Errorf("invalid id, unknown optional key %s", k)
		}
	}
	return &output, nil
}
