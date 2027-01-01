package deploy

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/gocker/internal/core"
)

// set makes or changes one and returns its ID and the names of the apps that have to be published again.
func (w *web) set(method, path, body string) (id string, late []string) {
	w.t.Helper()
	out := w.ok("owner", method, path, body)
	for _, a := range out["apps"].([]any) {
		late = append(late, a.(map[string]any)["name"].(string))
	}
	slices.Sort(late)
	if v, ok := out["item"].(map[string]any); ok {
		id = v["id"].(string)
	}
	return id, late
}

func TestSetsReachSeveralProjectsAtOnce(t *testing.T) {
	w := newWeb(t)
	shop, shopEnvs := w.project("Shop", "Live", "Test")
	_, blogEnvs := w.project("Blog", "Live")
	a, b, c := w.addApp(nil, nil, nil), w.addApp(nil, nil, nil), w.addApp(nil, []core.EnvVar{{Key: "SMTP_HOST", Value: "own"}}, nil)
	w.put(a, shopEnvs[0])
	w.put(b, blogEnvs[0])
	for _, x := range []core.App{a, b, c} {
		w.live(x.ID)
	}
	is := func(app core.App, key, want string) {
		t.Helper()
		env, err := w.st.StartEnv(bg, app)
		w.must(err)
		got := ""
		for _, v := range env {
			if v.Key == key {
				got = v.Value
			}
		}
		if got != want {
			t.Errorf("%s: %s = %q, want %q", app.Name, key, got, want)
		}
	}
	load := func(app core.App) core.App {
		t.Helper()
		got, err := w.st.App(bg, app.ID)
		w.must(err)
		return got
	}
	a, b, c = load(a), load(b), load(c)

	// One save writes the values and connects a project, an environment of another one and a single app.
	places, _ := json.Marshal([]string{shop, blogEnvs[0], c.ID})
	mail, late := w.set("POST", "/variable-sets", fmt.Sprintf(`{"name":"Mail","items":[{"key":"SMTP_HOST","value":"mail-1"},{"key":"SMTP_PASS","value":"set-secret-1","secret":true}],"uses":%s}`, places))
	if len(late) != 3 {
		t.Errorf("%v", late)
	}
	for _, x := range []core.App{a, b, c} {
		is(x, "SMTP_PASS", "set-secret-1")
	}
	is(a, "SMTP_HOST", "mail-1")
	is(c, "SMTP_HOST", "own") // what stands in the app itself counts more

	// A change in one place reaches all of them, and only who notices it has to be published again.
	if _, late = w.set("PUT", "/variable-sets/"+mail, `{"items":[{"key":"SMTP_HOST","value":"mail-2"},{"key":"SMTP_PASS","value":null,"secret":true}]}`); len(late) != 2 {
		t.Errorf("%v", late)
	}
	is(a, "SMTP_HOST", "mail-2")
	is(b, "SMTP_HOST", "mail-2")
	is(a, "SMTP_PASS", "set-secret-1")

	// What the project writes itself counts more than its sets; an environment more than both.
	w.ok("owner", "PUT", "/projects/"+shop+"/env", `{"items":[{"key":"SMTP_HOST","value":"of-project"}]}`)
	is(a, "SMTP_HOST", "of-project")
	w.ok("owner", "PUT", "/variable-sets/"+mail+"/uses/"+shopEnvs[0], "")
	is(a, "SMTP_HOST", "mail-2")
	w.ok("owner", "DELETE", "/variable-sets/"+mail+"/uses/"+shopEnvs[0], "")

	// Secrets are never shown again.
	for _, path := range []string{"/variable-sets", "/variable-sets/" + mail, "/apps/" + c.ID + "/env", "/apps/" + a.ID + "/env", "/projects/" + shop + "/env", "/environments/" + blogEnvs[0] + "/env"} {
		raw, _ := json.Marshal(w.ok("owner", "GET", path, ""))
		if strings.Contains(string(raw), "set-secret") || !strings.Contains(string(raw), "SMTP_PASS") {
			t.Errorf("%s: %s", path, raw)
		}
	}

	w.refuse("owner", "DELETE", "/variable-sets/"+mail, "", "in_use")
	w.refuse("owner", "POST", "/variable-sets", `{"name":"mail"}`, "name_taken")
	w.refuse("owner", "POST", "/variable-sets", `{}`, "bad_name")
	w.refuse("owner", "PUT", "/variable-sets/"+mail, `{"items":[{"key":"SMTP_PASS","value":null}]}`, "missing_value") // would make a secret readable
	w.refuse("owner", "PUT", "/variable-sets/"+mail, `{"uses":["app_gone"]}`, "unknown_place")
	w.refuse("owner", "PUT", "/variable-sets/set_gone", `{"name":"X"}`, "not_found")

	// Places can be chosen anew all at once too.
	if _, late = w.set("PUT", "/variable-sets/"+mail, `{"uses":[]}`); len(late) != 3 {
		t.Errorf("%v", late)
	}
	is(b, "SMTP_PASS", "")
	w.ok("owner", "DELETE", "/variable-sets/"+mail, "")
	if list := w.ok("owner", "GET", "/variable-sets", "")["items"].([]any); len(list) != 0 {
		t.Errorf("%v", list)
	}
}

func TestWhoMayConnectSets(t *testing.T) {
	w := newWeb(t)
	w.people["manager"] = &core.Principal{UserID: "user_manager", Caps: []core.Cap{core.CapAppsCreate}, Grants: grants(core.GrantApp, "*", core.LevelManage)}
	w.people["keeper"] = &core.Principal{UserID: "user_keeper", Caps: []core.Cap{core.CapSettings}}
	app := w.addApp(nil, nil, nil)
	set, _ := w.set("POST", "/variable-sets", `{"name":"Stripe","items":[{"key":"STRIPE_KEY","value":"set-secret-2","secret":true}],"uses":["`+app.ID+`"]}`)
	use := "/variable-sets/" + set + "/uses/" + app.ID

	// Whoever manages an app could read the values from inside it, so connecting takes the right to manage the sets.
	w.refuse("manager", "GET", "/variable-sets", "", "forbidden")
	w.refuse("manager", "GET", "/variable-sets/"+set, "", "forbidden")
	w.refuse("manager", "PUT", "/variable-sets/"+set, `{"name":"Mine"}`, "forbidden")
	w.refuse("manager", "DELETE", "/variable-sets/"+set, "", "forbidden")
	w.refuse("manager", "PUT", use, "", "share_right")
	sets := w.ok("manager", "GET", "/apps/"+app.ID+"/env", "")["sets"].([]any)
	if len(sets) != 1 || sets[0].(map[string]any)["name"] != "Stripe" {
		t.Errorf("%v", sets)
	}

	// Somebody who manages sets but may not see the app learns only that there is one more, and leaves it connected.
	v := w.ok("keeper", "GET", "/variable-sets", "")["items"].([]any)[0].(map[string]any)
	if len(v["uses"].([]any)) != 0 || v["hidden"] != float64(1) {
		t.Errorf("%v", v)
	}
	w.refuse("keeper", "PUT", use, "", "not_found")
	w.ok("keeper", "PUT", "/variable-sets/"+set, `{"uses":[]}`)
	if sets := w.ok("owner", "GET", "/apps/"+app.ID+"/env", "")["sets"].([]any); len(sets) != 1 {
		t.Errorf("%v", sets)
	}

	w.ok("manager", "DELETE", use, "") // taking it away from an app one manages is allowed
	if sets := w.ok("owner", "GET", "/apps/"+app.ID+"/env", "")["sets"].([]any); len(sets) != 0 {
		t.Errorf("%v", sets)
	}
}

func TestSetsOfCopiesAndDeletedPlaces(t *testing.T) {
	w := newWeb(t)
	id, envs := w.project("Shop", "Live")
	app := w.addApp(nil, nil, nil)
	set, _ := w.set("POST", "/variable-sets", `{"name":"Mail","items":[{"key":"SMTP_PASS","value":"set-secret-3","secret":true,"build":true}],"uses":["`+app.ID+`","`+id+`","`+envs[0]+`"]}`)
	mark := func() string {
		t.Helper()
		got, err := w.st.App(bg, app.ID)
		w.must(err)
		m, err := w.st.BuildSecretsMark(bg, got)
		w.must(err)
		return m
	}
	before := mark()
	w.set("PUT", "/variable-sets/"+set, `{"name":"Post"}`)
	if mark() != before {
		t.Error("another name made the build start anew")
	}
	w.set("PUT", "/variable-sets/"+set, `{"items":[{"key":"SMTP_PASS","value":"set-secret-4","secret":true,"build":true}]}`)
	if mark() == before {
		t.Error("the build would not notice the new value")
	}

	made := item(w.ok("owner", "POST", "/apps/"+app.ID+"/copy", `{"name":"Second"}`), "item", "id").(string)
	if sets := w.ok("owner", "GET", "/apps/"+made+"/env", "")["sets"].([]any); len(sets) != 1 {
		t.Errorf("%v", sets)
	}
	w.must(w.st.DeleteApp(bg, made))
	w.must(w.st.DeleteApp(bg, app.ID))
	w.ok("owner", "DELETE", "/projects/"+id, "")
	w.ok("owner", "DELETE", "/variable-sets/"+set, "") // nothing holds it any more
}
