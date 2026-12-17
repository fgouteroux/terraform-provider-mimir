package mimir

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"gopkg.in/yaml.v3"
)

const (
	ruleGroupsKey      = "rule_groups"
	ruleGroupRulesKey  = "rules"
	ruleGroupTypeKey   = "type"
	ruleGroupAlerting  = "alerting"
	ruleGroupRecording = "recording"
	ruleGroupMixed     = "mixed"
)

// dataSourcemimirRuleGroups lists a tenant's rule groups, all of them or one
// namespace's, for when their names are not known: the rule_group_alerting and
// rule_group_recording data sources then read each one.
func dataSourcemimirRuleGroups() *schema.Resource {
	return &schema.Resource{
		Description: "Lists the rule groups of a tenant, in every namespace or in one.",
		ReadContext: dataSourcemimirRuleGroupsRead,

		Schema: map[string]*schema.Schema{
			orgIDKey: {
				Type:         schema.TypeString,
				Optional:     true,
				Description:  orgIDDescription,
				ValidateFunc: validateOrgID,
			},
			namespaceKey: {
				Type:         schema.TypeString,
				Optional:     true,
				Description:  "The namespace to list. Every namespace when unset.",
				ValidateFunc: validateNamespace,
			},
			ruleGroupsKey: {
				Type:        schema.TypeList,
				Computed:    true,
				Description: "The rule groups, sorted by namespace then name.",
				Elem: &schema.Resource{
					Schema: map[string]*schema.Schema{
						namespaceKey: {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The rule group's namespace.",
						},
						"name": {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "The rule group's name.",
						},
						ruleGroupTypeKey: {
							Type:        schema.TypeString,
							Computed:    true,
							Description: "alerting when its rules are all alerts, recording when they are all records, mixed otherwise: which of mimir_rule_group_alerting and mimir_rule_group_recording reads it.",
						},
						ruleGroupRulesKey: {
							Type:        schema.TypeInt,
							Computed:    true,
							Description: "How many rules it holds.",
						},
					},
				},
			},
		},
	}
}

func dataSourcemimirRuleGroupsRead(ctx context.Context, d *schema.ResourceData, meta interface{}) diag.Diagnostics {
	client := meta.(*apiClient)
	orgID := d.Get(orgIDKey).(string)
	namespace := d.Get(namespaceKey).(string)

	headers := make(map[string]string)
	if orgID != "" {
		headers["X-Scope-OrgID"] = orgID
	}
	path := rulesPath()
	if namespace != "" {
		path = rulesNamespacePath(namespace)
	}

	groups := []map[string]interface{}{}
	body, err := client.sendRequest("ruler", "GET", path, "", headers)
	err = handleHTTPError(err, "Cannot list rule groups -")
	switch {
	case err != nil && strings.Contains(err.Error(), "response code '404'"):
		// The ruler answers 404 when the tenant, or the namespace, has none.
	case err != nil:
		return diag.FromErr(err)
	default:
		groups, err = flattenRuleGroupListing(body, namespace)
		if err != nil {
			return diag.FromErr(err)
		}
	}

	id := orgID + "/"
	if namespace != "" {
		id += namespace
	}
	d.SetId(id)
	if err := d.Set(ruleGroupsKey, groups); err != nil {
		return diag.FromErr(err)
	}
	return nil
}

// flattenRuleGroupListing turns a ruler listing, namespace-keyed, into the
// rule_groups list, sorted by namespace then name. A flat list, which the
// ruler has been observed returning for one namespace, is that namespace's.
func flattenRuleGroupListing(body, namespace string) ([]map[string]interface{}, error) {
	byNamespace := map[string][]RuleGroup{}
	if err := yaml.Unmarshal([]byte(body), &byNamespace); err != nil {
		var flat []RuleGroup
		if errFlat := yaml.Unmarshal([]byte(body), &flat); errFlat != nil {
			return nil, fmt.Errorf("failed to parse the rule groups returned by the ruler: %w", err)
		}
		byNamespace = map[string][]RuleGroup{namespace: flat}
	}

	namespaces := make([]string, 0, len(byNamespace))
	for ns := range byNamespace {
		namespaces = append(namespaces, ns)
	}
	sort.Strings(namespaces)

	out := []map[string]interface{}{}
	for _, ns := range namespaces {
		groups := byNamespace[ns]
		sort.SliceStable(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
		for _, g := range groups {
			out = append(out, map[string]interface{}{
				namespaceKey:      ns,
				"name":            g.Name,
				ruleGroupTypeKey:  ruleGroupType(g.Rules),
				ruleGroupRulesKey: len(g.Rules),
			})
		}
	}
	return out, nil
}

// ruleGroupType tells alerting, recording or mixed from a group's rules.
func ruleGroupType(rules []Rule) string {
	alerts, records := 0, 0
	for _, r := range rules {
		if r.Alert != "" {
			alerts++
		}
		if r.Record != "" {
			records++
		}
	}
	switch {
	case records == 0 && alerts > 0:
		return ruleGroupAlerting
	case alerts == 0 && records > 0:
		return ruleGroupRecording
	default:
		return ruleGroupMixed
	}
}
