# Simulate the completion of an external (Jenkins) build.
resource "betterado_servicehook_vso_simulate_build_completion" "example" {
  publisher_id = "jenkins"
  event_type   = "externalbuild.completed"

  publisher_inputs = {
    server       = "https://jenkins.example.com"
    "job.name"   = "example-job"
    "job.result" = "SUCCESS"
  }

  business_justification = "Exercise the external build trigger"
}
