data "thousandeyes_alert_suppression_window" "maintenance" {
  name = "Monthly maintenance"
}

resource "thousandeyes_alert_suppression_window_test_association" "http_test" {
  window_id = data.thousandeyes_alert_suppression_window.maintenance.id
  test_id   = "71687"
}

data "thousandeyes_alert_suppression_window" "by_id" {
  window_id = "2411"
}
