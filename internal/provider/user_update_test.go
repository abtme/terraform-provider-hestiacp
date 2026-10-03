package provider_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// fakeHestiaUsers is a minimal in-memory HestiaCP API that implements only the
// user commands, so the hestiacp_user Update path can be tested without a live
// server. It records which change commands were received.
type fakeHestiaUsers struct {
	mu    sync.Mutex
	users map[string]map[string]string
	calls []string
}

func (f *fakeHestiaUsers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	cmd, a1, a2 := r.PostFormValue("cmd"), r.PostFormValue("arg1"), r.PostFormValue("arg2")
	f.calls = append(f.calls, cmd)
	switch cmd {
	case "v-add-user": // USER PASSWORD EMAIL PACKAGE NAME
		f.users[a1] = map[string]string{"CONTACT": r.PostFormValue("arg3"), "PACKAGE": r.PostFormValue("arg4"), "NAME": r.PostFormValue("arg5")}
		_, _ = w.Write([]byte("0"))
	case "v-list-user":
		u, ok := f.users[a1]
		if !ok {
			_, _ = w.Write([]byte("{}"))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]map[string]string{a1: u})
	case "v-change-user-name":
		f.users[a1]["NAME"] = a2
		_, _ = w.Write([]byte("0"))
	case "v-change-user-package":
		f.users[a1]["PACKAGE"] = a2
		_, _ = w.Write([]byte("0"))
	case "v-change-user-contact":
		f.users[a1]["CONTACT"] = a2
		_, _ = w.Write([]byte("0"))
	default: // password change, delete, ...
		if cmd == "v-delete-user" {
			delete(f.users, a1)
		}
		_, _ = w.Write([]byte("0"))
	}
}

// Regression: changing first_name or package used to be written to Terraform
// state without ever being sent to HestiaCP, so the live value stayed stale and
// every later plan showed the same diff again.
func TestUserUpdateAppliesFirstNameAndPackage(t *testing.T) {
	fake := &fakeHestiaUsers{users: map[string]map[string]string{}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	t.Setenv("HESTIACP_URL", srv.URL)
	t.Setenv("HESTIACP_ACCESS_KEY", "test")
	t.Setenv("HESTIACP_USERNAME", "admin")

	cfg := func(first, pkg string) string {
		return `
provider "hestiacp" {}
resource "hestiacp_user" "t" {
  username   = "u1"
  password   = "Passw0rd-ok-123"
  email      = "u1@example.com"
  first_name = "` + first + `"
  package    = "` + pkg + `"
}`
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("Old", "default")},
			{
				Config: cfg("New", "other"),
				Check: func(*terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if got := fake.users["u1"]["NAME"]; got != "New" {
						t.Errorf("live NAME = %q, want %q (first_name change never reached HestiaCP)", got, "New")
					}
					if got := fake.users["u1"]["PACKAGE"]; got != "other" {
						t.Errorf("live PACKAGE = %q, want %q", got, "other")
					}
					return nil
				},
			},
			// Same config again must be a clean no-op plan (the permanent-diff symptom).
			{Config: cfg("New", "other"), PlanOnly: true},
		},
	})
}
