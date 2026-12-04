# Import by "<record id>/<name>[,<name>...]". The record id is the id of the
# organization record or of the collection record; it decides the scope.
# The names are the properties to manage (the service cannot list them).
terraform import betterado_organization_properties.example 00000000-0000-0000-0000-000000000000/Contoso.CostCenter,Contoso.Owner
