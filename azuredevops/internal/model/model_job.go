package model

type PipelineJobType string

type pipelineJobTypeValuesType struct {
	AgentJob     PipelineJobType
	AgentlessJob PipelineJobType
}

var PipelineJobTypeValues = pipelineJobTypeValuesType{
	AgentJob:     "AgentJob",
	AgentlessJob: "AgentlessJob",
}

var PipelineJobTypeTypeValueMap = map[string]int{
	string(PipelineJobTypeValues.AgentJob):     1,
	string(PipelineJobTypeValues.AgentlessJob): 2,
}

var PipelineJobTypeValueTypeMap = map[int]string{
	1: string(PipelineJobTypeValues.AgentJob),
	2: string(PipelineJobTypeValues.AgentlessJob),
}

type JobExecutionOptionsType string

type JobExecutionOptionsTypeValuesType struct {
	None               JobExecutionOptionsType
	MultiConfiguration JobExecutionOptionsType
	MultiAgent         JobExecutionOptionsType
}

var JobExecutionOptionsTypeValues = JobExecutionOptionsTypeValuesType{
	None:               "None",                // 0
	MultiConfiguration: "Multi-Configuration", // 1
	MultiAgent:         "Multi-Agent",         // 2
}

var JobExecutionOptionsTypValueTypeMap = map[int]string{
	0: string(JobExecutionOptionsTypeValues.None),
	1: string(JobExecutionOptionsTypeValues.MultiConfiguration),
	2: string(JobExecutionOptionsTypeValues.MultiAgent),
}
