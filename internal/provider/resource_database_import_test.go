package provider_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func TestDatabaseImportAndPasswordUpdate(t *testing.T) {
	var mu sync.Mutex
	var passwordUpdates []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.PostFormValue("arg1") != "alice" || r.PostFormValue("arg2") != "alice_site" {
			http.Error(w, "unexpected database", http.StatusBadRequest)
			return
		}
		switch r.PostFormValue("cmd") {
		case "v-list-database":
			fmt.Fprint(w, `{"alice_site":{"DBUSER":"alice_writer","TYPE":"mysql"}}`)
		case "v-change-database-password":
			if r.PostFormValue("arg3") == "rejected-password" {
				fmt.Fprint(w, "10")
				return
			}
			mu.Lock()
			passwordUpdates = append(passwordUpdates, r.PostFormValue("arg3"))
			mu.Unlock()
			fmt.Fprint(w, "0")
		case "v-delete-database":
			fmt.Fprint(w, "0")
		default:
			http.Error(w, "unexpected command", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	t.Setenv("HESTIACP_URL", server.URL)
	t.Setenv("HESTIACP_ACCESS_KEY", "test")
	t.Setenv("HESTIACP_USERNAME", "admin")

	config := func(password, dbType, lifecycle string) string {
		return fmt.Sprintf(`
provider "hestiacp" {}
resource "hestiacp_database" "test" {
  user = "alice"
  db_name = "site"
  db_user = "writer"
  db_password = %q
  db_type = %q
  %s
}`, password, dbType, lifecycle)
	}
	importConfig := config("unmanaged", "mysql", `lifecycle { ignore_changes = [db_password] }`) + `
import {
  to = hestiacp_database.test
  id = "alice/site"
}`
	managedConfig := config("new-password", "mysql", "")
	steps := []resource.TestStep{{
		Config: importConfig,
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckResourceAttr("hestiacp_database.test", "id", "alice/site"),
			resource.TestCheckResourceAttr("hestiacp_database.test", "user", "alice"),
			resource.TestCheckResourceAttr("hestiacp_database.test", "db_name", "site"),
			resource.TestCheckResourceAttr("hestiacp_database.test", "db_user", "writer"),
			resource.TestCheckResourceAttr("hestiacp_database.test", "db_type", "mysql"),
			func(*terraform.State) error {
				mu.Lock()
				defer mu.Unlock()
				if len(passwordUpdates) != 0 {
					return fmt.Errorf("import unexpectedly changed the password")
				}
				return nil
			},
		),
	}}
	for _, id := range []string{"alice", "/site", "alice/", "alice/site/extra", " alice/site"} {
		steps = append(steps, resource.TestStep{
			ResourceName:  "hestiacp_database.test",
			ImportState:   true,
			ImportStateId: id,
			ExpectError:   regexp.MustCompile("Invalid import ID"),
		})
	}
	steps = append(steps,
		resource.TestStep{
			ResourceName:            "hestiacp_database.test",
			ImportState:             true,
			ImportStateId:           "alice/site",
			ImportStateVerify:       true,
			ImportStateVerifyIgnore: []string{"db_password"},
		},
		resource.TestStep{
			Config:      config("rejected-password", "mysql", ""),
			ExpectError: regexp.MustCompile("Error updating database password"),
		},
		resource.TestStep{
			Config: managedConfig,
			Check: func(*terraform.State) error {
				mu.Lock()
				defer mu.Unlock()
				if len(passwordUpdates) != 1 || passwordUpdates[0] != "new-password" {
					return fmt.Errorf("expected exactly one database password update")
				}
				return nil
			},
		},
		resource.TestStep{Config: managedConfig, PlanOnly: true},
		resource.TestStep{
			Config:      config("new-password", "pgsql", ""),
			ExpectError: regexp.MustCompile("Changing the database type is not supported"),
		},
	)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func TestDatabaseImportRejectsUnexpectedUserPrefix(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"alice_site":{"DBUSER":"other_writer","TYPE":"mysql"}}`)
	}))
	defer server.Close()
	t.Setenv("HESTIACP_URL", server.URL)
	t.Setenv("HESTIACP_ACCESS_KEY", "test")

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: `
provider "hestiacp" {}
resource "hestiacp_database" "test" {
  user = "alice"
  db_name = "site"
  db_user = "writer"
  db_password = "unmanaged"
}
import {
  to = hestiacp_database.test
  id = "alice/site"
}`,
			ExpectError: regexp.MustCompile("database username does not have the expected HestiaCP user prefix"),
		}},
	})
}
