# Simulate a push to an external Git repository.
resource "betterado_servicehook_vso_simulate_code_push" "example" {
  publisher_id = "github"
  event_type   = "externalgit.push"

  publisher_inputs = {
    repo               = "https://github.com/example/repo.git"
    connectedServiceId = "00000000-0000-0000-0000-000000000000"
  }

  business_justification = "Exercise the external Git push trigger"
}
