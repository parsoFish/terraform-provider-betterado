data "betterado_hub_license" "build" {
  hub_name = "Build"
}

output "build_parallel_jobs" {
  value = data.betterado_hub_license.build.total_license_count
}
