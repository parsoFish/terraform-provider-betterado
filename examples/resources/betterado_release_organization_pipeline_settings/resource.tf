# There is one set of release pipeline settings per organization. Creating the
# resource takes them over; destroying it puts back the values found.
resource "betterado_release_organization_pipeline_settings" "example" {
  org_enforce_job_auth_scope = true
}
