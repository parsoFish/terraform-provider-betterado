data "betterado_release_organization_pipeline_settings" "example" {}

output "release_jobs_are_scoped_to_the_project" {
  value = data.betterado_release_organization_pipeline_settings.example.org_enforce_job_auth_scope
}
