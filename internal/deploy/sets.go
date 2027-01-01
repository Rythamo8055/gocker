package deploy

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/store"
)

// Sets of variables: a whole .env under a name, written once and connected to apps, environments and projects. Whoever
// manages one of these can read the values from inside an app, so connecting takes the right to manage the sets. Taking
// one away does not.

const maxSets = 100

// setPlace is something a set is connected to.
type setPlace struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // app, environment or project
	Name string `json:"name"`
}

type setView struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Keys      []string   `json:"keys"`
	UpdatedAt int64      `json:"updatedAt"`
	Uses      []setPlace `json:"uses"`
	Hidden    int        `json:"hidden"` // how many more, which the person may not see
}

// setRef is what people see who manage a place, but not the sets.
type setRef struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Keys []string `json:"keys"`
}

func (s *Service) setRefs(ctx context.Context, place string) ([]setRef, error) {
	list, err := s.st.EnvSets(ctx, place)
	out := make([]setRef, 0, len(list))
	for _, v := range list {
		out = append(out, setRef{v.ID, v.Name, v.Keys})
	}
	return out, err
}

// setViews names the places the sets are connected to.
func (s *Service) setViews(ctx context.Context, p *core.Principal) ([]setView, error) {
	list, err := s.st.EnvSets(ctx)
	if err != nil || len(list) == 0 {
		return []setView{}, err
	}
	apps, err := s.st.Apps(ctx)
	if err != nil {
		return nil, err
	}
	projects, err := s.st.Projects(ctx)
	if err != nil {
		return nil, err
	}
	places := map[string]setPlace{}
	for _, a := range apps {
		if p.LevelOn(a) >= core.LevelView {
			places[a.ID] = setPlace{a.ID, core.GrantApp, a.Name}
		}
	}
	for _, pr := range projects { // who manages the sets manages all projects too
		places[pr.ID] = setPlace{pr.ID, core.GrantProject, pr.Name}
		for _, e := range pr.Environments {
			places[e.ID] = setPlace{e.ID, core.GrantEnvironment, pr.Name + " / " + e.Name}
		}
	}
	out := make([]setView, 0, len(list))
	for _, v := range list {
		one := setView{ID: v.ID, Name: v.Name, Keys: v.Keys, UpdatedAt: v.UpdatedAt, Uses: []setPlace{}}
		for _, id := range v.Uses {
			if at, ok := places[id]; ok {
				one.Uses = append(one.Uses, at)
			} else {
				one.Hidden++
			}
		}
		slices.SortFunc(one.Uses, func(a, b setPlace) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
		out = append(out, one)
	}
	return out, nil
}

func (s *Service) listSets(c *gin.Context) {
	items, err := s.setViews(c.Request.Context(), httpx.User(c))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"items": items})
}

func (s *Service) envSet(ctx context.Context, id string) (store.EnvSet, []store.EnvSet, error) {
	all, err := s.st.EnvSets(ctx)
	i := slices.IndexFunc(all, func(v store.EnvSet) bool { return v.ID == id })
	if err == nil && i < 0 {
		err = core.ErrNotFound
	}
	if err != nil {
		return store.EnvSet{}, all, err
	}
	return all[i], all, nil
}

func (s *Service) getSet(c *gin.Context) {
	ctx := c.Request.Context()
	v, _, err := s.envSet(ctx, c.Param("id"))
	if err == nil {
		var env []core.EnvVar
		if env, err = s.st.GroupEnv(ctx, v.ID); err == nil {
			httpx.OK(c, gin.H{"id": v.ID, "name": v.Name, "items": unseen(env)})
			return
		}
	}
	httpx.Fail(c, err)
}

type setBody struct {
	Name  *string   `json:"name"`
	Items []envItem `json:"items"` // missing keeps them
	Uses  []string  `json:"uses"`  // the IDs of all places it is connected to; missing keeps them
}

func (s *Service) addSet(c *gin.Context) {
	var b setBody
	if !httpx.Bind(c, &b) {
		return
	}
	if b.Items == nil {
		b.Items = []envItem{}
	}
	s.answerSet(c, "", b)
}

func (s *Service) putSet(c *gin.Context) {
	var b setBody
	if httpx.Bind(c, &b) {
		s.answerSet(c, c.Param("id"), b)
	}
}

func (s *Service) answerSet(c *gin.Context, id string, b setBody) {
	ctx, p := c.Request.Context(), httpx.User(c)
	v, changed, late, err := s.saveSet(ctx, p, id, b)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, p, "variable.set", "settings", v.ID, map[string]any{"name": v.Name, "keys": changed}) // names only
	views, err := s.setViews(ctx, p)
	i := slices.IndexFunc(views, func(x setView) bool { return x.ID == v.ID })
	if err == nil && i < 0 { // deleted in this very moment
		err = core.ErrNotFound
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"item": views[i], "apps": late})
}

// saveSet makes a new set when id is empty. It names the running apps that have to be published again.
func (s *Service) saveSet(ctx context.Context, p *core.Principal, id string, b setBody) (v store.EnvSet, changed []string, late []groupApp, err error) {
	s.saving.Lock()
	defer s.saving.Unlock()
	all := []store.EnvSet{}
	if id != "" {
		v, all, err = s.envSet(ctx, id)
	} else if all, err = s.st.EnvSets(ctx); err == nil && len(all) >= maxSets {
		err = core.Conflict("too_many_sets", core.Tf("At most %d sets of variables fit.", "En fazla %d değişken paketi olabilir.", maxSets))
	}
	if err != nil {
		return v, nil, nil, err
	}
	if b.Name != nil || id == "" {
		names := []string{}
		for _, o := range all {
			if o.ID != id {
				names = append(names, o.Name)
			}
		}
		name := ""
		if b.Name != nil {
			name = *b.Name
		}
		if v.Name, err = groupName(name, names); err != nil {
			return v, nil, nil, err
		}
	}
	if id == "" {
		v.ID = core.NewID("set")
	}
	var env []core.EnvVar
	if b.Items != nil {
		if len(b.Items) > maxGroupEnv {
			return v, nil, nil, errManyVariables()
		}
		old, err := s.st.GroupEnv(ctx, v.ID)
		if err != nil {
			return v, nil, nil, err
		}
		for i := range b.Items {
			b.Items[i].Shared = nil // those belong to single apps
		}
		if env, changed, err = mergeEnv(p, old, b.Items, nil); err != nil {
			return v, nil, nil, err
		}
		if len(changed) == 0 && id != "" {
			env = nil // sealing them again would look like a change to a build
		}
	}
	uses := v.Uses
	if b.Uses != nil {
		if uses, err = s.newUses(ctx, p, v.Uses, b.Uses); err != nil {
			return v, nil, nil, err
		}
	}
	// Also when only the name changed: of two sets in one place the first by name wins.
	touched := slices.Concat(v.Uses, uses)
	late, err = s.noticed(ctx, p, func(a core.App) bool {
		return slices.ContainsFunc(touched, func(place string) bool { return within(place, a) })
	},
		func() error { return s.st.SaveEnvSet(ctx, v.ID, v.Name, env, uses) })
	return v, changed, late, err
}

// newUses checks the places somebody chose. One that the person may not manage stays as it is.
func (s *Service) newUses(ctx context.Context, p *core.Principal, old, want []string) ([]string, error) {
	out := []string{}
	for _, id := range want {
		if slices.Contains(out, id) {
			continue
		}
		if !slices.Contains(old, id) {
			if _, err := s.placeOfSet(ctx, p, id); errors.Is(err, core.ErrNotFound) {
				return nil, core.Bad("uses", "unknown_place", core.T("One of the chosen places does not exist any more. Reload the page and choose again.", "Seçilen yerlerden biri artık yok. Sayfayı yenileyip yeniden seçin."))
			} else if err != nil {
				return nil, err
			}
		}
		out = append(out, id)
	}
	for _, id := range old {
		if slices.Contains(out, id) {
			continue
		}
		switch _, err := s.placeOfSet(ctx, p, id); {
		case errors.Is(err, core.ErrNotFound), errors.Is(err, core.ErrForbidden):
			out = append(out, id)
		case err != nil:
			return nil, err
		}
	}
	return out, nil
}

func errManyVariables() error {
	return core.Bad("env", "too_many_variables", core.Tf("At most %d variables fit here.", "Buraya en fazla %d değişken sığar.", maxGroupEnv))
}

// within tells whether an app gets what is written for a place.
func within(place string, a core.App) bool {
	return slices.Contains([]string{a.ID, a.EnvironmentID, a.ProjectID, a.Follows, a.Preview.Of}, place)
}

func (s *Service) deleteSet(c *gin.Context) {
	ctx, p := c.Request.Context(), httpx.User(c)
	s.saving.Lock()
	defer s.saving.Unlock()
	v, _, err := s.envSet(ctx, c.Param("id"))
	if err == nil {
		var gone bool
		if gone, err = s.st.DeleteEnvSet(ctx, v.ID); err == nil && !gone {
			err = core.Conflict("in_use", core.Tf("%s is still connected to %d places. Disconnect it there first.", "%s hâlâ %d yere bağlı. Önce oralardan ayırın.", v.Name, len(v.Uses)))
		}
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, p, "variable.set_delete", "settings", v.ID, map[string]any{"name": v.Name})
	httpx.OK(c, nil)
}

// useSet connects a set to a place, or takes it away from there.
func (s *Service) useSet(on bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, p := c.Request.Context(), httpx.User(c)
		if on && !p.Can(core.CapSettings) {
			httpx.Fail(c, errShareRight)
			return
		}
		v, name, late, err := s.connectSet(ctx, p, c.Param("id"), c.Param("place"), on)
		if err != nil {
			httpx.Fail(c, err)
			return
		}
		action := "variable.set_connect"
		if !on {
			action = "variable.set_disconnect"
		}
		s.o.Audit.Record(ctx, p, action, "settings", v.ID, map[string]any{"name": v.Name, "place": name})
		httpx.OK(c, gin.H{"apps": late})
	}
}

func (s *Service) connectSet(ctx context.Context, p *core.Principal, id, place string, on bool) (v store.EnvSet, name string, late []groupApp, err error) {
	s.saving.Lock()
	defer s.saving.Unlock()
	if name, err = s.placeOfSet(ctx, p, place); err != nil {
		return v, "", nil, err
	}
	if v, _, err = s.envSet(ctx, id); err != nil {
		return v, name, nil, err
	}
	late, err = s.noticed(ctx, p, func(a core.App) bool { return within(place, a) }, func() error { return s.st.UseEnvSet(ctx, v.ID, place, on) })
	return v, name, late, err
}

// placeOfSet finds an app, an environment or a project that p manages.
func (s *Service) placeOfSet(ctx context.Context, p *core.Principal, id string) (name string, err error) {
	a, err := s.st.App(ctx, id)
	if err == nil {
		switch l := p.LevelOn(a); {
		case l < core.LevelView:
			return "", core.ErrNotFound
		case l < core.LevelManage:
			return "", core.ErrForbidden
		case a.Preview.Of != "":
			return "", errIsPreview
		case a.Follows != "":
			return "", errIsProcess
		}
		return a.Name, nil
	}
	for _, isProject := range []bool{true, false} {
		if errors.Is(err, core.ErrNotFound) {
			var g group
			if g, err = s.group(ctx, p, id, isProject, core.LevelManage); err == nil {
				return g.name(), nil
			}
		}
	}
	return "", err
}

// noticed changes variables that several apps get, and names the running ones that have to be published again. The caller
// holds s.saving.
func (s *Service) noticed(ctx context.Context, p *core.Principal, gets func(core.App) bool, change func() error) ([]groupApp, error) {
	all, err := s.st.Apps(ctx)
	if err != nil {
		return nil, err
	}
	before := map[string][]core.EnvVar{}
	inside := slices.DeleteFunc(all, func(a core.App) bool { return !gets(a) })
	for _, a := range inside {
		if err := onHost(p, a); err != nil { // the value may decide which program an app without a container starts
			return nil, err
		}
		if before[a.ID], err = s.st.StartEnv(ctx, a); err != nil {
			return nil, err
		}
	}
	if err := change(); err != nil {
		return nil, err
	}
	late := []groupApp{}
	for _, a := range inside {
		after, err := s.st.StartEnv(ctx, a)
		if err != nil {
			return late, err
		}
		if a.Follows != "" {
			continue // it gets them with its app
		}
		if l := p.LevelOn(a); l >= core.LevelView && a.CurrentID != "" && !sameValues(before[a.ID], after) {
			late = append(late, groupApp{a.ID, a.Name, l, !a.Takes.All()})
		}
	}
	return late, nil
}
