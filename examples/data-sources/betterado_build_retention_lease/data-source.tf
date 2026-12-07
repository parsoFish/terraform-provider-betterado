data "betterado_project" "example" {
  name = "ExampleProject"
}

# Every lease that protects a run.
data "betterado_build_retention_lease" "for_run" {
  project_id = data.betterado_project.example.id
  build_id   = 129
}

# The leases of one owner, narrowed to a pipeline and run.
data "betterado_build_retention_lease" "owned" {
  project_id    = data.betterado_project.example.id
  owner_id      = "Pipeline:607"
  definition_id = 607
  run_id        = 129
}

output "lease_ids" {
  value = [for l in data.betterado_build_retention_lease.for_run.leases : l.lease_id]
}
