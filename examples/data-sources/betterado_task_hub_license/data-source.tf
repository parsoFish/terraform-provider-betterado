data "betterado_task_hub_license" "build" {
  hub_name = "build"
}

output "build_parallel_jobs" {
  value = data.betterado_task_hub_license.build.total_license_count
}
