# Import by scope ID. admin_group_name, admin_group_description and creator_id
# are not served on read, so an imported scope has no value for them.
terraform import betterado_identity_scope.example 00000000-0000-0000-0000-000000000000
