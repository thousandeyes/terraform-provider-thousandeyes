data "thousandeyes_account_group" "sre" {
  name = "SRE"
}

resource "thousandeyes_account_group_quota" "example" {
  organization_id  = data.thousandeyes_account_group.sre.org_id
  account_group_id = data.thousandeyes_account_group.sre.aid
  value            = 100
}