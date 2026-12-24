data "thousandeyes_account_group" "primary" {
  name = "API Team TF Providers"
}

resource "thousandeyes_account_group_quota" "primary" {
  organization_id  = data.thousandeyes_account_group.primary.org_id
  account_group_id = data.thousandeyes_account_group.primary.aid
  value            = 1500
}
