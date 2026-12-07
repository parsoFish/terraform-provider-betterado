# A role assignment is imported using the <scope>/<resource_id>/<identity_id> format.
# Only an explicit (assigned) role can be imported; a role the identity merely inherits cannot.
terraform import betterado_securityrole_assignment.example distributedtask.environmentreferencerole/00000000-0000-0000-0000-000000000000_12/11111111-1111-1111-1111-111111111111
