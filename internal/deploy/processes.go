package deploy

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/appfile"
	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
)

// One code often has several processes: the pages, a queue, a clock. Each of them is an app of its own, with its own
// command, copies, limits and log, that follows the first one: it always runs the same version, which is built once,
// and gets the same variables and files. A new version goes live when all of them work with it. When one does not,
// they all stay with the version from before.

var (
	errIsProcess = core.Conflict("is_process", core.T(
		"This is a process of another app and always runs the same version. Do this with that app instead.",
		"Bu, başka bir uygulamanın süreci ve hep onunla aynı sürümü çalıştırıyor. Bunu o uygulamada yapın."))
	errNoProcesses = core.Conflict("no_processes", core.T(
		"Only an app that runs as a single container and is no database can have more processes.",
		"Yalnızca tek konteyner olarak çalışan ve veritabanı olmayan bir uygulamanın başka süreçleri olabilir."))
	errProcessCommand = core.Bad("runCmd", "missing_command", core.T(
		"Which command starts this process? For example: node worker.js",
		"Bu süreci hangi komut başlatıyor? Örneğin: node worker.js"))
	errProcessName = core.Bad("name", "missing_name", core.T(
		"Give this process a short name, such as worker.", "Bu sürece kısa bir ad verin, örneğin worker."))
	errAppNew = core.Conflict("not_deployed", core.T(
		"Its app is not published yet. Publish that first; this process then starts with the same version.",
		"Uygulaması henüz yayınlanmadı. Önce onu yayınlayın; bu süreç aynı sürümle birlikte başlar."))
	errAppVersionGone = core.Conflict("version_gone", core.T(
		"The version of its app is no longer kept. Publish the app again; this process then gets the same version.",
		"Uygulamasının sürümü artık saklanmıyor. Uygulamayı yeniden yayınlayın; bu süreç aynı sürümü alır."))
	errAppStopped = core.Conflict("app_stopped", core.T(
		"Its app is stopped. Start that first; this process then runs beside it.",
		"Uygulaması durdurulmuş. Önce onu başlatın; bu süreç onun yanında çalışır."))
)

// mayFollow tells why an app cannot have more processes.
func (s *Service) mayFollow(app core.App) error {
	switch {
	case app.Preview.Of != "":
		return errIsPreview
	case app.Follows != "":
		return errIsProcess
	case app.Driver != core.DriverDocker || s.isDatabase(app):
		return errNoProcesses
	}
	return nil
}

// checkProcess keeps people from giving a process what its app decides.
func checkProcess(old core.App, now *core.App) error {
	if old.Follows == "" {
		return nil
	}
	own := []string{"name", "runCmd", "memoryMb", "cpuMilli", "copies", "copiesMax", "alsoOn", "tags"}
	fields, _ := changes(old, *now)
	if slices.ContainsFunc(fields, func(f string) bool { return !slices.Contains(own, f) }) {
		return errIsProcess
	}
	if strings.TrimSpace(now.RunCmd) == "" {
		return errProcessCommand
	}
	return nil
}

type processBody struct {
	Name     string `json:"name"`
	RunCmd   string `json:"runCmd"`
	Copies   int    `json:"copies"`
	MemoryMB int    `json:"memoryMb"`
	CPUMilli int    `json:"cpuMilli"`
}

func (s *Service) addProcess(c *gin.Context) {
	app, p, ok := s.app(c, core.LevelManage)
	if !ok {
		return
	}
	var b processBody
	if !httpx.Bind(c, &b) {
		return
	}
	ctx := c.Request.Context()
	made, d, err := s.newProcess(ctx, p, app, b)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	s.o.Audit.Record(ctx, p, "app.process", "app", made.ID, map[string]any{"name": made.Name, "of": app.Name})
	v, err := s.view(ctx, p, made)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"item": v, "deployment": d})
}

// newProcess adds a process to an app and starts it when the app runs. Else it comes with the next version, or when
// the app is started.
func (s *Service) newProcess(ctx context.Context, p *core.Principal, of core.App, b processBody) (made core.App, d *core.Deployment, err error) {
	if err := s.mayFollow(of); err != nil {
		return made, nil, err
	}
	switch b.Name, b.RunCmd = strings.TrimSpace(b.Name), strings.TrimSpace(b.RunCmd); {
	case b.Name == "":
		return made, nil, errProcessName
	case b.RunCmd == "":
		return made, nil, errProcessCommand
	}
	now := core.Now()
	a := core.App{
		ID: core.NewID("app"), Follows: of.ID, Name: of.Name + " " + b.Name, RunCmd: b.RunCmd, // its name has to say enough where it stands alone
		Source: of.Source, Driver: of.Driver, ServerID: of.ServerID, RepoID: of.RepoID, Branch: of.Branch, RootDir: of.RootDir, Image: of.Image,
		BuildMethod: of.BuildMethod, Dockerfile: of.Dockerfile, EnvironmentID: of.EnvironmentID, ProjectID: of.ProjectID,
		Copies: max(b.Copies, 1), MemoryMB: b.MemoryMB, CPUMilli: b.CPUMilli, Desired: core.StateRunning,
		CreatedBy: of.CreatedBy, CreatedAt: now, UpdatedAt: now, // whoever manages the app manages its processes
	}
	if a.Source == core.SourceTemplate {
		a.Source = core.SourceImage
	}
	if err := checkApp(&a); err != nil {
		return made, nil, err
	}
	if err := s.checkLimits(a); err != nil {
		return made, nil, err
	}
	if err := s.checkCopies(ctx, a); err != nil {
		return made, nil, err
	}
	if made, err = s.insert(ctx, draft{app: a}); err != nil {
		return made, nil, err
	}
	if of.Desired == core.StateStopped {
		err = s.restWith(ctx, made)
	} else if of.CurrentID != "" && !s.isBusy(s.lane(of.ID)) { // else it comes with the version that is on its way
		d, err = s.catchUp(ctx, made, of, p.UserID)
	}
	if err != nil { // it is there all the same, and align tries again
		slog.Warn("new process not started yet, trying again later", "app", made.ID, "err", err)
	}
	made, err = s.st.App(ctx, made.ID)
	return made, d, err
}

// catchUp gives a process the version that is live in its app.
func (s *Service) catchUp(ctx context.Context, a, of core.App, userID string) (*core.Deployment, error) {
	if of.CurrentID == "" {
		return nil, errAppNew
	}
	cur, err := s.st.Deployment(ctx, of.CurrentID)
	if err != nil {
		return nil, err
	}
	return s.hand(ctx, a, cur, userID)
}

// hand gives a process one version of its app.
func (s *Service) hand(ctx context.Context, a core.App, v core.Deployment, userID string) (*core.Deployment, error) {
	settings, err := s.st.VersionSettings(ctx, v.ID)
	if err == nil {
		settings, err = appfile.EnvOnly(settings)
	}
	if err != nil {
		return nil, err
	}
	return s.enqueue(ctx, a, core.Deployment{
		Trigger: core.TriggerFollow, CreatedBy: userID, Artifact: v.Artifact, MadeFor: cmp.Or(v.MadeFor, v.AppID), Settings: settings,
		Branch: v.Branch, CommitSHA: v.CommitSHA, CommitMessage: v.CommitMessage, CommitAuthor: v.CommitAuthor,
	})
}

// deployProcess starts a process again with the version of its app and with today's settings and variables.
func (s *Service) deployProcess(ctx context.Context, a core.App, r core.DeployRequest) (*core.Deployment, error) {
	if automatic(r.Trigger) || r.Trial || r.CommitSHA != "" && r.Trigger != core.TriggerArrive {
		return nil, errIsProcess
	}
	of, err := s.st.App(ctx, a.Follows)
	switch {
	case err != nil:
		return nil, err
	case of.CurrentID == "":
		return nil, errAppNew
	case of.Desired == core.StateStopped:
		return nil, errAppStopped
	case s.isBusy(s.lane(of.ID)):
		return nil, errBusy
	}
	return s.catchUp(ctx, a, of, r.UserID)
}

// startProcess starts a stopped process when its app has another version by now. done is false when it can just go on.
func (s *Service) startProcess(ctx context.Context, appID string) (done bool, err error) {
	a, err := s.st.App(ctx, appID)
	if err != nil || a.Follows == "" {
		return false, err
	}
	of, err := s.st.App(ctx, a.Follows)
	if err != nil {
		return false, err
	}
	if of.Desired == core.StateStopped {
		return false, errAppStopped
	}
	same, err := s.sameVersion(ctx, a, of)
	if err != nil || same {
		return false, err
	}
	if s.isBusy(s.lane(of.ID)) || s.isBusy(s.lane(a.ID)) {
		return false, errBusy
	}
	_, err = s.catchUp(ctx, a, of, "")
	return err == nil, err
}

// sameVersion tells whether a process runs what is live in its app.
func (s *Service) sameVersion(ctx context.Context, a, of core.App) (bool, error) {
	if a.CurrentID == "" || of.CurrentID == "" {
		return false, nil
	}
	mine, err := s.st.Deployment(ctx, a.CurrentID)
	if err != nil {
		return false, err
	}
	its, err := s.st.Deployment(ctx, of.CurrentID)
	return mine.Artifact == its.Artifact, err
}

// bringAlong starts the processes of the app with the new version, which works by now, and waits for them. When one of
// them does not work, nothing of the new version is left: align gives the others back what is live.
func (r *rollout) bringAlong(ctx context.Context, inst core.Instance) error {
	if r.app.Follows != "" || r.moving() {
		return nil
	}
	all, err := r.s.st.Processes(ctx, r.app.ID)
	if err == nil {
		all = slices.DeleteFunc(all, func(a core.App) bool { return a.Desired != core.StateRunning })
		if len(all) == 0 {
			return nil
		}
		err = r.handAll(ctx, all)
	}
	if err != nil {
		r.discard(ctx, inst.ID)
	}
	return err
}

func (r *rollout) handAll(ctx context.Context, all []core.App) error {
	names := make([]string, len(all))
	for i, a := range all {
		names[i] = a.Name
	}
	r.say(core.Tf("It works. Its processes get the same version now: %s", "Çalışıyor. Süreçleri de şimdi aynı sürümü alıyor: %s", strings.Join(names, ", ")))
	r.s.spawn(func() { r.s.alignAfter(r.job, all) }) // whatever comes of it, they end up with what is live
	given := make([]core.Deployment, 0, len(all))
	drop := func() {
		for _, d := range given {
			if err := r.s.Cancel(context.WithoutCancel(ctx), d); err != nil {
				slog.Debug("process not held back", "app", d.AppID, "err", err) // it was faster
			}
		}
	}
	for _, a := range all {
		d, err := r.s.hand(ctx, a, r.d, r.d.CreatedBy)
		if err != nil {
			drop()
			return processFailed(a, messageOf(err)).With(err)
		}
		given = append(given, *d)
	}
	tick := time.NewTicker(min(r.s.tm.healthTick, 200*time.Millisecond))
	defer tick.Stop()
	for i := 0; i < len(all); {
		d, err := r.s.st.Deployment(ctx, given[i].ID)
		switch {
		case err != nil && ctx.Err() == nil:
			drop()
			return processFailed(all[i], messageOf(err)).With(err)
		case err == nil && d.Status == core.DeployLive:
			i++
			continue
		case err == nil && isOver(d.Status):
			drop()
			return processFailed(all[i], d.Error)
		}
		select {
		case <-ctx.Done():
			drop()
			return ctx.Err()
		case <-tick.C:
		}
	}
	return nil
}

// alignAfter has the check look at the processes as soon as the app and all of them are done. A look that comes while
// one of them is still tidying up leaves that one out, and the next would only come seconds later.
func (s *Service) alignAfter(j *job, all []core.App) {
	select {
	case <-j.done:
	case <-s.base.Done():
		return
	}
	tick := time.NewTicker(min(s.tm.healthTick, 200*time.Millisecond))
	defer tick.Stop()
	for slices.ContainsFunc(all, func(a core.App) bool { return s.isBusy(s.lane(a.ID)) }) {
		select {
		case <-tick.C:
		case <-s.base.Done():
			return
		}
	}
	s.checkSoon()
}

func processFailed(a core.App, why core.Text) *core.Error {
	return &core.Error{Status: 500, Code: "process_failed", Message: join(core.Tf(
		"The process %s did not start with the new version, so everything stays with the version from before.",
		"%s süreci yeni sürümle başlamadı, bu yüzden her şey önceki sürümde kalıyor.", a.Name), why)}
}

// align sees to it that processes run when their app does, and with the same version. That is not so after a version
// that failed in one of them, after a trial that was opened for everybody, and after Gocker was away meanwhile.
func (s *Service) align(apps []core.App) {
	if !slices.ContainsFunc(apps, func(a core.App) bool { return a.Follows != "" }) {
		return
	}
	s.realign.Store(true) // before the question, so that the one at work sees it or is done
	if !s.aligning.CompareAndSwap(false, true) {
		return
	}
	s.realign.Store(false)
	ok := s.spawn(func() {
		defer func() {
			s.aligning.Store(false)
			if s.realign.Swap(false) { // what it has looked at already may have changed since
				s.checkSoon()
			}
		}()
		for _, a := range apps {
			if a.Follows == "" || s.base.Err() != nil {
				continue
			}
			if err := s.alignOne(s.base, a.ID); err != nil {
				slog.Warn("process not brought in line with its app, trying again later", "app", a.ID, "err", err)
			}
		}
	})
	if !ok {
		s.aligning.Store(false)
	}
}

func (s *Service) alignOne(ctx context.Context, id string) error {
	a, err := s.st.App(ctx, id) // again: the list may be older than what people did since
	if err != nil {
		return hidden(err)
	}
	of, err := s.st.App(ctx, a.Follows)
	if err != nil {
		return hidden(err)
	}
	if s.isBusy(s.lane(of.ID)) || s.isBusy(s.lane(a.ID)) || s.held(a.ID) {
		return nil // the next look decides
	}
	switch {
	case of.Desired == core.StateStopped && a.Desired == core.StateRunning:
		return s.restWith(ctx, a)
	case of.Desired == core.StateStopped, of.CurrentID == "", a.Desired == core.StateStopped && !a.StoppedWith:
		return nil
	}
	same, err := s.sameVersion(ctx, a, of)
	if err != nil {
		return err
	}
	if same {
		if a.Desired == core.StateStopped {
			return s.Start(ctx, a.ID)
		}
		return nil
	}
	its, err := s.st.Deployment(ctx, of.CurrentID)
	if err != nil {
		return err
	}
	last, err := s.latest(ctx, a.ID)
	if err != nil || its.Artifact == "" {
		return err
	}
	if last != nil && last.Artifact == its.Artifact && (last.Status == core.DeployFailed || last.Status == core.DeployCanceled) {
		return nil // it would only fail again and again; people see it in the panel
	}
	_, err = s.hand(ctx, a, its, "")
	return err
}

// restWith stops a process together with its app. It starts with that again.
func (s *Service) restWith(ctx context.Context, a core.App) error {
	var err error
	if a.CurrentID == "" {
		err = s.st.SetAppDesired(ctx, a.ID, core.StateStopped)
	} else {
		err = s.Stop(ctx, a.ID)
	}
	if err != nil {
		return err
	}
	return s.st.SetStoppedWith(ctx, a.ID)
}

// hidden leaves out that an app was deleted in this very moment.
func hidden(err error) error {
	if errors.Is(err, core.ErrNotFound) {
		return nil
	}
	return err
}

// appRef names the app that a process belongs to.
type appRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// kin returns the processes of an app, or the app that this one is a process of.
func (s *Service) kin(ctx context.Context, p *core.Principal, app core.App) (more []AppView, of *appRef, err error) {
	if app.Follows != "" {
		a, err := s.st.App(ctx, app.Follows)
		if err != nil {
			return []AppView{}, nil, hidden(err)
		}
		return []AppView{}, &appRef{a.ID, a.Name, a.Slug}, nil
	}
	all, err := s.st.Processes(ctx, app.ID)
	if err != nil {
		return nil, nil, err
	}
	all = slices.DeleteFunc(all, func(a core.App) bool { return p.LevelOn(a) < core.LevelView })
	if len(all) == 0 {
		return []AppView{}, nil, nil
	}
	more, err = s.views(ctx, p, all)
	return more, nil, err
}
