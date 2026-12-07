# Every permissions report the organisation holds.
data "betterado_permissions_reports" "all" {}

# Only the reports that are ready to download.
data "betterado_permissions_reports" "ready" {
  status = "completedSuccessfully"
}

output "ready_reports" {
  value = [for r in data.betterado_permissions_reports.ready.reports : r.report_name]
}
