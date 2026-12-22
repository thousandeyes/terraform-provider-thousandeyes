resource "thousandeyes_operation_connector_assignment" "credential_vault" {
  operation_type = "credential-vault"
  operation_id   = thousandeyes_credential_vault_operation.example.id
  connector_ids  = [thousandeyes_conjur_connector.example.id]

  confirm_disabled_objects = true
}
