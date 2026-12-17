variable "streaming_connector_id" {
  type = string
}

variable "opentelemetry_operation_id" {
  type = string
}

resource "thousandeyes_connector_assignment" "streaming" {
  connector_id   = var.streaming_connector_id
  connector_type = "opentelemetry"
  operation_ids  = [var.opentelemetry_operation_id]
}
