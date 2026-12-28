package backup

import (
	"bytes"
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
	if x := w.test(); x.Raw || !strings.Contains(x.Error.EN, textCleanUndone.EN) || holds["shop"] != "made up" {
		t.Errorf("%+v %v", x, holds)
	}
	if w.desired("app_a") != core.StateRunning || len(w.notes()) == 0 {
		t.Error("it does not run, or nobody was told")
	}
}

func TestUncleanedDataIsLockedAfterARestart(t *testing.T) {
	w, _ := forTests(t)
	must(t, w.s.keep(t.Context(), settingTest+"app_a", testData{From: "app_live", SQL: "x", Raw: true}))
	busy := core.Conflict("deploying", core.Plain("busy"))
	w.dep.stopErr = []error{busy, busy, busy}
	w.s.lockUncleaned(t.Context())
	if x := w.test(); x.Locked || !strings.Contains(x.Error.EN, "could not be stopped") {
		t.Errorf("%+v", x)
	}
	w.s.lockUncleaned(t.Context()) // an hour later
	if x := w.test(); !x.Locked || !strings.Contains(x.Error.EN, "stopped") || w.desired("app_a") != core.StateStopped {
		t.Errorf("%+v", x)
	}
}

// Commands that see only one database must not be trusted with the data of another one.
func TestDataUnderAnotherNameStaysOut(t *testing.T) {
	w, holds := forTests(t)
	holds["store"] = "people of the store"
	made := w.make(`{"kind":"app","appId":"app_a"}`)
	_, err := w.st.DB.Exec(`UPDATE backups SET app_id = 'app_live' WHERE id = ?`, made.ID)
	must(t, err)
	delete(holds, "store")
	w.ok("PUT", "/backups/test-data", `{"appId":"app_a","from":"app_live","sql":"x"}`, nil)
	if x := w.test(); !x.Error.IsZero() || x.Raw || holds["store"] != "" {
		t.Errorf("%+v %v", x, holds)
	}
	w2, holds := forTests(t)
	holds["other"] = holds["shop"]
	delete(holds, "shop")
	made = w2.make(`{"kind":"app","appId":"app_a"}`)
	_, err = w2.st.DB.Exec(`UPDATE backups SET app_id = 'app_live' WHERE id = ?`, made.ID)
	must(t, err)
	w2.ok("PUT", "/backups/test-data", `{"appId":"app_a","from":"app_live","sql":"x"}`, nil)
	if x := w2.test(); x.Raw || !strings.Contains(x.Error.EN, "same name") || w2.desired("app_a") != core.StateRunning {
		t.Errorf("%+v", x)
	}
}

// Data that was never cleaned is neither copied nor brought back.
func TestFillingAgainAfterALock(t *testing.T) {
	w, _ := forTests(t)
	must(t, w.s.keep(t.Context(), settingTest+"app_a", testData{From: "app_live", SQL: "x", Raw: true, Locked: true}))
	var before, after int
	must(t, w.st.DB.QueryRow(`SELECT COUNT(*) FROM backups`).Scan(&before))
	w.ok("PUT", "/backups/test-data", `{"appId":"app_a","from":"app_live","sql":"poison"}`, nil)
	x := w.test()
	must(t, w.st.DB.QueryRow(`SELECT COUNT(*) FROM backups`).Scan(&after))
	if !x.Raw || !x.Locked || after != before || w.desired("app_a") != core.StateStopped || !strings.Contains(x.Error.EN, "stopped") {
		t.Errorf("%+v, %d backups instead of %d", x, after, before)
	}
}

func TestNamesInADumpOfMySQL(t *testing.T) {
	w := newWorld(t)
	dump := "-- MySQL dump\nUSE `shop`;\nINSERT INTO t VALUES ('USE `no`;" + strings.Repeat("x", 200<<10) + "USE `no`;\\nUSE `no`;');\nUSE `a``b`;\n"
	a := w.database("mysql", map[string]string{})
	w.drv.exec = func(s core.ExecSpec) int { _, _ = s.Stdout.Write([]byte(dump)); return 0 }
	made := w.make(`{"kind":"app","appId":"` + a.ID + `"}`)
	r, err := w.s.record(t.Context(), made.ID)
	must(t, err)
	f, err := w.s.openBackup(r)
	must(t, err)
	defer f.Close()
	m, err := w.s.verify(t.Context(), f, r, a)
	must(t, err)
	if names, err := namesIn(t.Context(), f, m); err != nil || strings.Join(names, ",") != "shop,a`b" {
		t.Errorf("%q %v", names, err)
	}
}

// What a database says about a mistake can hold the data of real people.
func TestMistakesTellNoData(t *testing.T) {
	w, _ := forTests(t)
	a, err := w.st.App(t.Context(), "app_a")
	must(t, err)
	for said, want := range map[string]string{
		"psql:<stdin>:3: ERROR:  23505": "Line 3: the database answered with error 23505.",
		"ERROR 1062 (23000) at line 7: Duplicate entry 'ann@real.example' for key 'mail'": "Line 7: the database answered with error 1062.",
		"ann@real.example is no number": "exit code 3",
	} {
		w.drv.exec = func(s core.ExecSpec) int { _, _ = bytes.NewBufferString(said).WriteTo(s.Stderr); return 3 }
		d, err := w.s.serverOf(t.Context(), a)
		must(t, err)
		if err := w.s.cleaned(t.Context(), d, "x"); err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "ann@") {
			t.Errorf("%q: %v", said, err)
		}
	}
}
