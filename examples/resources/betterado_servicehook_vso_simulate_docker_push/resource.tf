# Simulate a push to a Docker Hub repository. The dockerhub publisher needs a
# Docker Hub service connection in the organisation.
resource "betterado_servicehook_vso_simulate_docker_push" "example" {
  publisher_id = "dockerhub"
  event_type   = "dockerhub.push"

  publisher_inputs = {
    repo               = "example/image"
    connectedServiceId = "00000000-0000-0000-0000-000000000000"
  }

  business_justification = "Exercise the Docker Hub push trigger"
}
