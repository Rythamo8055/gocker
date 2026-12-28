package backup

import (
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

// forTests makes app_a a test database, and app_live one that has a backup with the rows "people".
func forTests(t *testing.T) (*world, map[string]string) {
	w := newWorld(t)
	holds := map[string]string{"shop": "people", "roles": "r"}
	w.database("postgresql", holds)
	live := w.app("app_live", core.StateRunning, map[string]map[string]string{"data": {}})
	_, err := w.st.DB.Exec(`UPDATE apps SET template_id = 'postgresql' WHERE id = ?`, live.ID)
	must(t, err)
	made := w.make(`{"kind":"app","appId":"app_a"}`)
	_, err = w.st.DB.Exec(`UPDATE backups SET app_id = ? WHERE id = ?`, live.ID, made.ID)
	must(t, err)
	holds["shop"] = "made up"
	return w, holds
}

func (w *world) test() testData {
	w.t.Helper()
	w.idle()
	all, err := w.s.tests(w.t.Context())
	must(w.t, err)
	return all["app_a"]
}

func TestDatabaseForTests(t *testing.T) {
	w, holds := forTests(t)
	var got struct{ Sources []struct{ ID string } }
	w.ok("GET", "/backups/test-data?app=app_a", "", &got)
	if len(got.Sources) != 1 || got.Sources[0].ID != "app_live" {
		t.Fatalf("%+v", got)
	}
	w.ok("PUT", "/backups/test-data", `{"appId":"app_a","from":"app_live","sql":"UPDATE users SET mail=''","nightly":true}`, nil)
	if x := w.test(); x.At == 0 || x.Raw || !x.Error.IsZero() || holds["shop"] != "people" || holds[""] != "UPDATE users SET mail=''\n" {
		t.Errorf("%+v %v", x, holds)
	}
	holds["shop"] = "changed by a test"
	w.s.renewTests(t.Context()) // there is no newer backup
	if holds["shop"] != "changed by a test" {
		t.Error("filled again from the same backup")
	}
	w.ok("GET", "/backups/test-data?app=app_live", "", &got)
	if len(got.Sources) != 0 {
		t.Error("a live database is offered as one for tests")
	}
	for body, want := range map[string]string{
		`{"appId":"app_live","from":"app_a","asIs":true}`: "is_source", `{"appId":"app_a","from":"app_a","asIs":true}`: "no_source", `{"appId":"app_a","from":"app_live"}`: "no_commands",
	} {
		if _, code, _, _ := w.call("owner", "PUT", "/backups/test-data", body, true); code != want {
			t.Errorf("%s: %s", body, code)
		}
	}
	if code, _, _, _ := w.call("keeper", "PUT", "/backups/test-data", `{"appId":"app_a","from":"app_live","asIs":true}`, true); code != 400 {
		t.Errorf("somebody without rights on the live database got its data: %d", code)
	}
}

func TestFailedCommandsBringTheOldDataBack(t *testing.T) {
	w, holds := forTests(t)
	w.ok("PUT", "/backups/test-data", `{"appId":"app_a","from":"app_live","sql":"poison"}`, nil)
	if x := w.test(); x.Raw || x.Error.EN != textCleanUndone.EN || holds["shop"] != "made up" {
		t.Errorf("%+v %v", x, holds)
	}
	if w.desired("app_a") != core.StateRunning || len(w.notes()) == 0 {
		t.Error("it does not run, or nobody was told")
	}
}

func TestUncleanedDataIsLockedAfterARestart(t *testing.T) {
	w, _ := forTests(t)
	must(t, w.s.keep(t.Context(), settingTest+"app_a", testData{From: "app_live", SQL: "x", Raw: true}))
	w.s.lockUncleaned(t.Context())
	if x := w.test(); x.Raw || !strings.Contains(x.Error.EN, "stopped") || w.desired("app_a") != core.StateStopped {
		t.Errorf("%+v", x)
	}
}
