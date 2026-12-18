resource "thousandeyes_opentelemetry_operation" "metrics" {
  name               = "Production test metrics"
  enabled            = true
  signal             = "metric"
  data_model_version = "v2"
  sources            = ["test-result"]

  network_app_synthetics_tests {
    test_ids = ["1234"]
  }

  test_types       = ["http-server"]
  excluded_metrics = ["http.server.request.duration"]
}

resource "thousandeyes_connector" "collector" {
  type      = "opentelemetry"
  name      = "Production OpenTelemetry collector"
  target    = "https://collector.example.com/v1/metrics"
  transport = "http"
}

resource "thousandeyes_connector_assignment" "metrics" {
  connector_id   = thousandeyes_connector.collector.id
  connector_type = thousandeyes_connector.collector.type
  operation_ids  = [thousandeyes_opentelemetry_operation.metrics.id]
}
