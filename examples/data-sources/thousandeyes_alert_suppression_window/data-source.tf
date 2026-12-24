data "thousandeyes_alert_suppression_window" "maintenance" {
  name = "Monthly maintenance"
}

resource "thousandeyes_alert_suppression_window_assignment" "maintenance" {
  window_id = data.thousandeyes_alert_suppression_window.maintenance.id
  test_ids  = ["71687", "71688"]
}

data "thousandeyes_alert_suppression_window" "by_id" {
  window_id = "2411"
}
