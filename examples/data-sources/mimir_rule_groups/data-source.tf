# Every rule group of the tenant
data "mimir_rule_groups" "all" {}

# One namespace's
data "mimir_rule_groups" "namespace1" {
  namespace = "namespace1"
}

# Each alerting group, read in full
data "mimir_rule_group_alerting" "each" {
  for_each = {
    for g in data.mimir_rule_groups.all.rule_groups : "${g.namespace}/${g.name}" => g
    if g.type == "alerting"
  }
  namespace = each.value.namespace
  name      = each.value.name
}
