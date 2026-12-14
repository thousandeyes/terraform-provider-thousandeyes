resource "thousandeyes_connector_assignment" "conjur" {
  connector_type = "conjur"
  connector_id   = thousandeyes_conjur_connector.example.id
  operation_ids  = [thousandeyes_credential_vault_operation.example.id]

  confirm_disabled_objects = true
}
