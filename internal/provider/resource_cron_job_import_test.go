package provider_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestCronJobImport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.PostFormValue("arg1") != "alice" {
			http.Error(w, "unexpected user", http.StatusBadRequest)
			return
		}
		switch r.PostFormValue("cmd") {
		case "v-add-cron-job", "v-delete-cron-job":
			fmt.Fprint(w, "0")
		case "v-list-cron-jobs":
			fmt.Fprint(w, `{"0":{"MIN":"5","HOUR":"*","DAY":"*","MONTH":"*","WDAY":"*","CMD":"/bin/true"}}`)
		default:
			http.Error(w, "unexpected command", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	t.Setenv("HESTIACP_URL", server.URL)
	t.Setenv("HESTIACP_ACCESS_KEY", "test")
	t.Setenv("HESTIACP_USERNAME", "admin")

	config := `
provider "hestiacp" {}
resource "hestiacp_cron_job" "test" {
  user = "alice"
  min = "5"
  hour = "*"
  day = "*"
  month = "*"
  wday = "*"
  command = "/bin/true"
}`

	steps := []resource.TestStep{{Config: config}}
	for _, id := range []string{"alice", "/0", "alice/", "alice/not-a-number", "alice/0/1", " alice/0"} {
		steps = append(steps, resource.TestStep{
			ResourceName:  "hestiacp_cron_job.test",
			ImportState:   true,
			ImportStateId: id,
			ExpectError:   regexp.MustCompile("Invalid import ID"),
		})
	}
	steps = append(steps, resource.TestStep{
		ResourceName:      "hestiacp_cron_job.test",
		ImportState:       true,
		ImportStateId:     "alice/0",
		ImportStateVerify: true,
	}, resource.TestStep{Config: config, PlanOnly: true})

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}
