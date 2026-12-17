package mimir

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
)

const ruleGroupsListing = `namespace_b:
  - name: zeta
    rules:
      - record: job:up:sum
        expr: sum by (job) (up)
  - name: alpha
    rules:
      - alert: Down
        expr: up == 0
namespace_a:
  - name: both
    rules:
      - alert: Down
        expr: up == 0
      - record: job:up:sum
        expr: sum by (job) (up)
`

// readRuleGroups runs the data source against a fake ruler answering status
// and body, and returns what it set and the request it saw.
func readRuleGroups(t *testing.T, config map[string]interface{}, status int, body string) ([]interface{}, *http.Request) {
	t.Helper()
	var seen *http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r
		if status != http.StatusOK {
			http.Error(w, "no rule groups found", status)
			return
		}
		w.Header().Set("Content-Type", "application/yaml")
		if _, err := w.Write([]byte(body)); err != nil {
			t.Errorf("write: %v", err)
		}
	}))
	defer srv.Close()

	client, err := NewAPIClient(&apiClientOpt{uri: srv.URL, headers: map[string]string{}, timeout: 5})
	if err != nil {
		t.Fatalf("NewAPIClient: %v", err)
	}
	res := dataSourcemimirRuleGroups()
	d := schema.TestResourceDataRaw(t, res.Schema, config)
	if diags := dataSourcemimirRuleGroupsRead(context.Background(), d, client); diags.HasError() {
		t.Fatalf("read: %v", diags)
	}
	return d.Get(ruleGroupsKey).([]interface{}), seen
}

func TestDataSourceRuleGroupsListsEveryNamespace(t *testing.T) {
	got, req := readRuleGroups(t, map[string]interface{}{orgIDKey: "tenant1"}, http.StatusOK, ruleGroupsListing)

	if want := rulesPath(); req.URL.Path != want {
		t.Errorf("path = %q, want %q", req.URL.Path, want)
	}
	if req.Header.Get("X-Scope-OrgID") != "tenant1" {
		t.Errorf("X-Scope-OrgID = %q, want tenant1", req.Header.Get("X-Scope-OrgID"))
	}
	want := []interface{}{
		map[string]interface{}{namespaceKey: "namespace_a", "name": "both", ruleGroupTypeKey: "mixed", ruleGroupRulesKey: 2},
		map[string]interface{}{namespaceKey: "namespace_b", "name": "alpha", ruleGroupTypeKey: "alerting", ruleGroupRulesKey: 1},
		map[string]interface{}{namespaceKey: "namespace_b", "name": "zeta", ruleGroupTypeKey: "recording", ruleGroupRulesKey: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rule_groups =\n%v\nwant\n%v", got, want)
	}
}

func TestDataSourceRuleGroupsOneNamespace(t *testing.T) {
	flat := "- name: alpha\n  rules:\n    - alert: Down\n      expr: up == 0\n"
	got, req := readRuleGroups(t, map[string]interface{}{namespaceKey: "my ns"}, http.StatusOK, flat)

	if want := rulesNamespacePath("my ns"); req.URL.EscapedPath() != want {
		t.Errorf("path = %q, want %q", req.URL.EscapedPath(), want)
	}
	if req.Header.Get("X-Scope-OrgID") != "" {
		t.Errorf("X-Scope-OrgID = %q, want none: the provider's applies", req.Header.Get("X-Scope-OrgID"))
	}
	want := []interface{}{
		map[string]interface{}{namespaceKey: "my ns", "name": "alpha", ruleGroupTypeKey: "alerting", ruleGroupRulesKey: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rule_groups = %v, want %v", got, want)
	}
}

// The ruler answers 404 for a tenant or a namespace without rule groups.
func TestDataSourceRuleGroupsNone(t *testing.T) {
	got, _ := readRuleGroups(t, map[string]interface{}{}, http.StatusNotFound, "")
	if len(got) != 0 {
		t.Errorf("rule_groups = %v, want none", got)
	}
}

func TestDataSourceRuleGroupsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	client, err := NewAPIClient(&apiClientOpt{uri: srv.URL, headers: map[string]string{}, timeout: 5})
	if err != nil {
		t.Fatalf("NewAPIClient: %v", err)
	}
	res := dataSourcemimirRuleGroups()
	d := schema.TestResourceDataRaw(t, res.Schema, map[string]interface{}{})
	if diags := dataSourcemimirRuleGroupsRead(context.Background(), d, client); !diags.HasError() {
		t.Fatal("a 500 must be an error")
	}
}

// TestAccDataSourceRuleGroups_basic lists, in a tenant and a namespace of its
// own, an alerting and a recording group the same configuration creates.
func TestAccDataSourceRuleGroups_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: testAccProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccDataSourceRuleGroups_basic,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.mimir_rule_groups.listed", "rule_groups.#", "2"),
					resource.TestCheckResourceAttr("data.mimir_rule_groups.listed", "rule_groups.0.namespace", "rule_groups_ns"),
					resource.TestCheckResourceAttr("data.mimir_rule_groups.listed", "rule_groups.0.name", "rg_alerting"),
					resource.TestCheckResourceAttr("data.mimir_rule_groups.listed", "rule_groups.0.type", "alerting"),
					resource.TestCheckResourceAttr("data.mimir_rule_groups.listed", "rule_groups.0.rules", "2"),
					resource.TestCheckResourceAttr("data.mimir_rule_groups.listed", "rule_groups.1.name", "rg_recording"),
					resource.TestCheckResourceAttr("data.mimir_rule_groups.listed", "rule_groups.1.type", "recording"),
					resource.TestCheckResourceAttr("data.mimir_rule_groups.listed", "rule_groups.1.rules", "1"),
					resource.TestCheckResourceAttr("data.mimir_rule_groups.empty", "rule_groups.#", "0"),
				),
			},
		},
	})
}

const testAccDataSourceRuleGroups_basic = `
	resource "mimir_rule_group_alerting" "rg_alerting" {
		org_id    = "rule_groups_tenant"
		name      = "rg_alerting"
		namespace = "rule_groups_ns"
		rule {
			alert = "test1"
			expr  = "test1_metric"
		}
		rule {
			alert = "test2"
			expr  = "test2_metric"
		}
	}

	resource "mimir_rule_group_recording" "rg_recording" {
		org_id    = "rule_groups_tenant"
		name      = "rg_recording"
		namespace = "rule_groups_ns"
		rule {
			record = "test1_info"
			expr   = "test1_metric"
		}
	}

	data "mimir_rule_groups" "listed" {
		org_id    = "rule_groups_tenant"
		namespace = "rule_groups_ns"
		depends_on = [
			mimir_rule_group_alerting.rg_alerting,
			mimir_rule_group_recording.rg_recording,
		]
	}

	data "mimir_rule_groups" "empty" {
		org_id    = "rule_groups_tenant"
		namespace = "rule_groups_none"
	}
`
