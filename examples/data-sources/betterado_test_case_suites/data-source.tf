data "betterado_test_case_suites" "example" {
  test_case_id = 1234
}

output "suite_names" {
  value = [for s in data.betterado_test_case_suites.example.suites : s.name]
}
