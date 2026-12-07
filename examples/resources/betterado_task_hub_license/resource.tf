# Sets the parallel jobs purchased for the build hub. Destroying the resource
# leaves the licence as it is.
resource "betterado_task_hub_license" "build" {
  hub_name                = "build"
  purchased_license_count = 2
}
