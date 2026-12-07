# Parallel jobs in use on the self-hosted pools, against their limit.
data "betterado_resource_usage" "self_hosted" {
  parallelism_tag          = "Private"
  pool_is_hosted           = false
  include_running_requests = true
}

output "self_hosted_parallel_jobs_in_use" {
  value = "${data.betterado_resource_usage.self_hosted.used_count} of ${data.betterado_resource_usage.self_hosted.resource_limit.total_count}"
}
