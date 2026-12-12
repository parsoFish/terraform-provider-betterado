//go:build all || resource_repositorypolicy_author_email_patterns || repositorypolicy_check_credentials || resource_repositorypolicy_enforce_consistent_case || resource_repositorypolicy_file_path_patterns || resource_repositorypolicy_max_file_size || resource_repositorypolicy_max_path_length || resource_repositorypolicy_reserved_names || resource_repositorypolicy_secrets_scanning

package repository

func boolPtr(b bool) *bool { return &b }
