variable "splunk_hec_token" {
  type      = string
  sensitive = true
}

resource "thousandeyes_connector" "splunk" {
  type   = "splunk-hec"
  name   = "Splunk telemetry"
  target = "https://splunk.example.com:8088/services/collector/event"

  authentication {
    type  = "splunk-hec-token"
    token = var.splunk_hec_token
  }
}

resource "thousandeyes_connector" "opentelemetry" {
  type      = "opentelemetry"
  name      = "OpenTelemetry metrics"
  target    = "https://collector.example.com/v1/metrics"
  transport = "http"
}
