package backup

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/httpx"
	"github.com/boracomet/gocker/internal/runtime"
)

// Nobody should have to stay because leaving is hard. A package holds an app and the apps its variables lead to, such as
// its database, in a form that every Docker starts without Gocker: a compose file, the variables, the stored data and
// the images that were built here. Its secrets are readable, so only a person gets it, never a key.
//
// The data is copied first, while the apps hold still. The file itself is put together while it is downloaded: images
// are large, and the variables never lie on the disk in the clear.

const parcelStays = time.Hour // for a download that broke off

var (
	errNoPackage = core.Conflict("no_package", core.T(
		"Only apps that run in one container of their own can be packed. A project with a compose file already has everything Docker needs, and an app without a container needs its machine.",
		"Yalnızca tek bir konteynerde çalışan uygulamalar paketlenebilir. Compose dosyası olan bir projede Docker’ın istediği her şey zaten var; konteynersiz bir uygulama ise kendi makinesine bağlıdır."))
	errPackageGone = &core.Error{Status: 404, Code: "package_gone", Message: core.T(
		"This package is not here any more. Make a new one.",
		"Bu paket artık burada değil. Yeni bir tane hazırlayın.")}
)

// shaper is a driver whose images can be taken along.
type shaper interface {
	core.Driver
	Shape(ctx context.Context, artifact string, volumes []core.Volume) (runtime.Shape, error)
	SaveImage(ctx context.Context, artifact string) (io.ReadCloser, error)
}

// packed is one app in a package.
type packed struct {
	spec  core.InstanceSpec
	shape runtime.Shape
	drv   shaper
	built bool // its image exists nowhere else
	data  []packedData
}

type packedData struct {
	core.Volume
	file string // on our disk, "" = the app has not stored anything there yet
}

func (p packed) slug() string { return p.spec.App.Slug }

type parcel struct {
	id, user string
	folder   string
	items    []packed
	ready    bool
	err      error
	timer    *time.Timer
}

func (s *Service) packageRoutes(g *gin.RouterGroup) {
	g.GET("/package", s.planPackage)
	g.POST("/package", s.person, s.makePackage)
	g.GET("/package/:pid", s.seePackage)
	g.GET("/package/:pid/file", s.person, s.sendPackage)
}

func (s *Service) person(c *gin.Context) {
	if s.o.Person != nil {
		s.o.Person(c)
		return
	}
	s.o.Confirm(c)
}

// together lists the app and all apps its variables lead to, and what those lead to. left are the names of apps that
// cannot come along.
func (s *Service) together(ctx context.Context, p *core.Principal, appID string) (items []packed, left []string, err error) {
	first, err := s.managed(ctx, p, appID)
	if err != nil {
		return nil, nil, err
	}
	stored, err := s.st.Apps(ctx)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{first.ID: true}
	for queue := []core.App{first}; len(queue) > 0; queue = queue[1:] {
		app := queue[0]
		one, err := s.packable(ctx, app)
		if err != nil && app.ID == first.ID {
			return nil, nil, err
		}
		if err != nil {
			slog.Info("backup: an app cannot be packed", "app", app.ID, "err", err)
			left = append(left, app.Name)
			continue
		}
		items = append(items, one)
		for _, other := range stored {
			if seen[other.ID] || !slices.ContainsFunc(one.spec.Env, func(v core.EnvVar) bool { return core.LeadsTo(v.Value, other.Slug) }) {
				continue
			}
			if seen[other.ID] = true; may(p, other) {
				queue = append(queue, other)
			} else if p.LevelOn(other) > core.LevelNone {
				left = append(left, other.Name)
			}
		}
	}
	return items, left, nil
}

func (s *Service) packable(ctx context.Context, app core.App) (packed, error) {
	if app.Driver != core.DriverDocker || s.o.Spec == nil {
		return packed{}, errNoPackage
	}
	d, err := s.driver(app)
	if err != nil {
		return packed{}, err
	}
	drv, ok := d.(shaper)
	if !ok {
		return packed{}, errNoPackage
	}
	one := packed{drv: drv}
	if one.spec, err = s.o.Spec(ctx, app.ID); err != nil {
		return packed{}, err
	}
	one.built = one.spec.App.Source != core.SourceImage && one.spec.App.Source != core.SourceTemplate
	if one.shape, err = drv.Shape(ctx, one.spec.Artifact, one.spec.Volumes); err != nil {
		return packed{}, err
	}
	for _, v := range slices.Concat(one.spec.Volumes, one.shape.Kept) {
		one.data = append(one.data, packedData{Volume: v})
	}
	return one, nil
}

func (s *Service) planPackage(c *gin.Context) {
	items, left, err := s.together(c.Request.Context(), httpx.User(c), c.Query("app"))
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	apps := []gin.H{}
	for _, one := range items {
		apps = append(apps, gin.H{"id": one.spec.App.ID, "name": one.spec.App.Name, "stops": len(one.data) > 0 && one.spec.App.Desired == core.StateRunning})
	}
	httpx.OK(c, gin.H{"apps": apps, "left": append([]string{}, left...)})
}

func (s *Service) makePackage(c *gin.Context) {
	var in struct {
		AppID string `json:"appId"`
	}
	if !httpx.Bind(c, &in) {
		return
	}
	ctx, p := context.WithoutCancel(c.Request.Context()), httpx.User(c)
	items, _, err := s.together(ctx, p, in.AppID)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	if !s.tryTake() {
		httpx.Fail(c, errBusy)
		return
	}
	l := &parcel{id: core.NewID("pkg"), user: p.UserID, items: items}
	s.replaceParcel(l)
	started := s.launch(func(ctx context.Context) {
		defer s.give()
		err := s.fill(ctx, l)
		if err != nil {
			slog.Error("backup: package not made", "app", in.AppID, "err", err)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		l.ready, l.err = err == nil, err
		l.timer = time.AfterFunc(parcelStays, func() { s.dropParcel(l) })
	})
	if !started {
		s.give()
		httpx.Fail(c, errClosing)
		return
	}
	s.audit(ctx, p, "backup.package", in.AppID, map[string]any{"app": items[0].spec.App.Name})
	httpx.OK(c, gin.H{"id": l.id})
}

// replaceParcel keeps one package at most. l is nil when there shall be none.
func (s *Service) replaceParcel(l *parcel) {
	s.mu.Lock()
	old := s.packing
	s.packing = l
	s.mu.Unlock()
	if old != nil {
		s.dropParcel(old)
	}
}

func (s *Service) dropParcel(l *parcel) {
	s.mu.Lock()
	if s.packing == l {
		s.packing = nil
	}
	if l.timer != nil {
		l.timer.Stop()
	}
	folder := l.folder
	l.folder, l.ready = "", false
	s.mu.Unlock()
	if folder != "" {
		logIf("package not removed", os.RemoveAll(folder))
	}
}

// fill copies the data of all apps while none of them runs, so that it fits together.
func (s *Service) fill(ctx context.Context, l *parcel) (err error) {
	if !slices.ContainsFunc(l.items, func(one packed) bool { return len(one.data) > 0 }) {
		return nil
	}
	root, err := s.openFolder()
	if err != nil {
		return err
	}
	defer root.Close()
	work, clean, err := s.workFolder(root, l.id)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			clean()
		}
	}()
	s.mu.Lock()
	l.folder = filepath.Join(s.folder, work)
	s.mu.Unlock()

	var still []*pause
	defer func() { // the database before the app that needs it
		for _, p := range slices.Backward(still) {
			if e := s.resume(ctx, p); e != nil {
				slog.Error("backup: the app did not start again", "app", p.app.ID, "err", e)
				s.tellNotBack(context.WithoutCancel(ctx), p.app)
			}
		}
	}()
	for _, one := range l.items {
		if len(one.data) > 0 {
			p, err := s.pause(ctx, one.spec.App.ID, "", 0)
			if err != nil {
				return err
			}
			still = append(still, p)
		}
	}
	room, n := s.room(), 0
	for i := range l.items {
		one := &l.items[i]
		for j := range one.data {
			to := copyName(l.folder, n)
			f, err := s.copyVolume(ctx, one.drv, one.spec.App, one.data[j].Name, to, room)
			if errors.Is(err, core.ErrNotFound) {
				continue
			}
			if err != nil {
				return fmt.Errorf("volume %s: %w", one.data[j].Name, err)
			}
			room -= uint64(f.Size)
			one.data[j].file = to
			n++
		}
	}
	for _, p := range still {
		if err := s.undisturbed(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) parcelOf(c *gin.Context) (l *parcel, ready bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l = s.packing; l == nil || l.id != c.Param("pid") || l.user != httpx.User(c).UserID {
		return nil, false, errPackageGone
	}
	return l, l.ready, l.err
}

func (s *Service) seePackage(c *gin.Context) {
	_, ready, err := s.parcelOf(c)
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	httpx.OK(c, gin.H{"ready": ready})
}

func (s *Service) sendPackage(c *gin.Context) {
	l, ready, err := s.parcelOf(c)
	if err == nil && !ready {
		err = errPackageGone
	}
	if err != nil {
		httpx.Fail(c, err)
		return
	}
	ctx, p := c.Request.Context(), httpx.User(c)
	for _, one := range l.items { // the rights may have changed since
		if _, err := s.managed(ctx, p, one.spec.App.ID); err != nil {
			httpx.Fail(c, err)
			return
		}
	}
	name := l.items[0].slug()
	s.audit(ctx, p, "backup.download", l.id, map[string]any{"kind": "package", "app": l.items[0].spec.App.Name})
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", `attachment; filename="`+name+`-package.zip"`)
	c.Header("Cache-Control", "no-store")
	if err := writePackage(ctx, c.Writer, name, l.items, s.now(), p.Locale); err != nil {
		slog.Warn("backup: package not sent to its end", "app", l.items[0].spec.App.ID, "err", err)
		panic(http.ErrAbortHandler) // a file that looks complete would be a lie
	}
}

// writePackage writes the whole package into a folder called top.
func writePackage(ctx context.Context, w io.Writer, top string, items []packed, now time.Time, locale string) error {
	z := zip.NewWriter(w)
	put := func(name string, mode os.FileMode, r io.Reader) error {
		h := &zip.FileHeader{Name: top + "/" + name, Method: zip.Deflate, Modified: now}
		h.SetMode(mode)
		f, err := z.CreateHeader(h)
		if err == nil {
			_, err = io.Copy(f, ctxReader{ctx, r})
		}
		return err
	}
	sheet, fills := composeFile(items)
	err := errors.Join(
		put("README.md", 0o644, strings.NewReader(packageReadme(items, fills).In(locale))),
		put("compose.yaml", 0o644, strings.NewReader(sheet)))
	for _, one := range items {
		err = errors.Join(err, put(one.slug()+".env", 0o600, strings.NewReader(envFile(one.spec))))
		for i, f := range one.spec.Files {
			mode := os.FileMode(0o644) // nobody knows as whom the app reads it
			if strings.HasPrefix(f.Content, "#!") {
				mode = 0o755
			}
			err = errors.Join(err, put(settingsFile(one, i), mode, strings.NewReader(f.Content)))
		}
	}
	if err != nil {
		return err
	}
	for _, one := range items {
		for _, d := range one.data {
			if d.file == "" {
				continue
			}
			f, err := os.Open(d.file)
			if err != nil {
				return err
			}
			err = put(dataFile(one, d), 0o600, f)
			f.Close()
			if err != nil {
				return err
			}
		}
		if one.built {
			r, err := one.drv.SaveImage(ctx, one.spec.Artifact)
			if err != nil {
				return err
			}
			err = errors.Join(put("images/"+one.slug()+".tar", 0o644, r), r.Close())
			if err != nil {
				return err
			}
		}
	}
	return z.Close()
}

func dataFile(one packed, d packedData) string { return "data/" + volumeKey(one, d) + ".tar" }

// volumeKey is a name for compose, which is stricter than we are.
func volumeKey(one packed, d packedData) string { return one.slug() + "-" + strings.ToLower(d.Name) }

func settingsFile(one packed, i int) string {
	return "files/" + one.slug() + "/" + strconv.Itoa(i+1) + "-" + strings.ReplaceAll(path.Base(one.spec.Files[i].Path), ":", "-")
}

func folderFor(one packed, f core.HostFolder) string {
	return "folders/" + one.slug() + "/" + strings.ReplaceAll(strings.Trim(f.Path, "/"), "/", "-")
}

// quoted is a word for the compose file: text in JSON is text in YAML too, and there a $ begins a variable.
func quoted(s string) string {
	b, _ := json.Marshal(s) // text always works
	return strings.ReplaceAll(string(b), "$", "$$")
}

var envEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`, "\r", `\r`)

func envFile(spec core.InstanceSpec) string {
	var b strings.Builder
	for _, v := range spec.Env {
		if spec.App.Port == 0 || v.Key != "PORT" {
			b.WriteString(v.Key + `="` + envEscapes.Replace(v.Value) + "\"\n")
		}
	}
	if spec.App.Port > 0 {
		fmt.Fprintf(&b, "PORT=\"%d\"\n", spec.App.Port)
	}
	return b.String()
}

// Where the first app with a web page answers. The next ones follow.
const packagePort = 8080

// composeFile describes the apps as Gocker runs them. fills says that there is data to put in first.
func composeFile(items []packed) (text string, fills bool) {
	var b strings.Builder
	line := func(indent int, s string, args ...any) {
		fmt.Fprintf(&b, "%s"+s+"\n", append([]any{strings.Repeat("  ", indent)}, args...)...)
	}
	line(0, "services:")
	port := packagePort
	var names []string
	var into, from []string
	for _, one := range items {
		app := one.spec.App
		line(1, "%s:", quoted(app.Slug))
		line(2, "image: %s", quoted(one.spec.Artifact))
		if one.built {
			line(2, "pull_policy: never # it comes from the folder images")
		}
		if app.RunCmd != "" {
			line(2, `entrypoint: ["sh", "-c"]`)
			line(2, "command: [%s]", quoted(app.RunCmd))
		}
		line(2, "env_file: %s", quoted("./"+app.Slug+".env"))
		line(2, "restart: unless-stopped")
		line(2, "init: true")
		line(2, "security_opt: [\"no-new-privileges:true\"]")
		if app.MemoryMB > 0 {
			line(2, "mem_limit: %dm", app.MemoryMB)
		}
		if app.CPUMilli > 0 {
			line(2, "cpus: %s", strconv.FormatFloat(float64(app.CPUMilli)/1000, 'f', -1, 64))
		}
		if app.Port > 0 && app.Web {
			line(2, "ports: [%s]", quoted(fmt.Sprintf("127.0.0.1:%d:%d", port, app.Port)))
			port++
		}
		if len(one.data)+len(one.spec.Files)+len(one.spec.Folders) > 0 {
			line(2, "volumes:")
		}
		mount := func(kind, source, target string, readOnly bool) {
			line(3, "- type: %s", kind)
			line(4, "source: %s", quoted(source))
			line(4, "target: %s", quoted(target))
			if readOnly {
				line(4, "read_only: true")
			}
		}
		for _, d := range one.data {
			key := volumeKey(one, d)
			names = append(names, key)
			mount("volume", key, d.Path, false)
			if d.file != "" {
				into, from = append(into, key), append(from, path.Base(dataFile(one, d)))
			}
		}
		for i, f := range one.spec.Files {
			target := f.Path
			if !path.IsAbs(target) {
				target = path.Join(cmp.Or(one.shape.Home, "/"), target)
			}
			mount("bind", "./"+settingsFile(one, i), target, false)
		}
		for _, f := range one.spec.Folders {
			mount("bind", "./"+folderFor(one, f), f.Path, f.ReadOnly)
		}
	}
	if len(into) > 0 {
		line(1, "# Puts the data into its place, once.")
		line(1, "gocker-fill:")
		line(2, "image: busybox:stable")
		line(2, "profiles: [fill]")
		line(2, "network_mode: none")
		line(2, "volumes:")
		line(3, "- ./data:/from:ro")
		script := "set -e"
		for i, key := range into {
			line(3, "- %s", quoted(fmt.Sprintf("%s:/to/%d", key, i)))
			script += fmt.Sprintf(`; if [ -n "$(ls -A /to/%d)" ]; then echo "%s: there is data already, left as it is"; else tar -xpf "/from/%s" -C /to/%d; echo "%s: done"; fi`, i, key, from[i], i, key)
		}
		line(2, `entrypoint: ["sh", "-c"]`)
		line(2, "command: [%s]", quoted(script))
	}
	if len(names) > 0 {
		line(0, "volumes:")
		for _, n := range names {
			line(1, "%s:", quoted(n))
		}
	}
	return b.String(), len(into) > 0
}

// packageReadme tells somebody who has never seen Gocker what to do.
func packageReadme(items []packed, fills bool) core.Text {
	app := items[0].spec.App
	parts := []core.Text{
		core.Tf("# %s", "# %s", app.Name),
		core.T("This folder holds everything the app needs. It runs on any computer with Docker, without Gocker.",
			"Bu klasörde uygulamanın ihtiyaç duyduğu her şey var. Docker olan her bilgisayarda, Gocker olmadan çalışır."),
		core.T("**The files that end in .env hold passwords in readable form.** Keep this folder as safe as a password.",
			"**Adı .env ile biten dosyalarda parolalar açık olarak yazılıdır.** Bu klasörü bir parola gibi saklayın."),
		core.T("Open a terminal in this folder and run, one after the other:", "Bu klasörde bir terminal açın ve sırayla çalıştırın:"),
	}
	commands := ""
	platform := ""
	for _, one := range items {
		if one.built {
			commands += "docker load -i images/" + one.slug() + ".tar\n"
			platform = one.shape.Platform
		}
	}
	if fills {
		commands += "docker compose run --rm gocker-fill\n"
	}
	parts = append(parts, core.Plain("```\n"+commands+"docker compose up -d\n```"))
	port := packagePort
	for _, one := range items {
		if a := one.spec.App; a.Web && a.Port > 0 {
			parts = append(parts, core.Tf("%s then answers at http://localhost:%d. Only this computer reaches it; for visitors, put a web server with HTTPS in front.",
				"%s bundan sonra http://localhost:%d adresinde yanıt verir. Ona yalnızca bu bilgisayar ulaşır; ziyaretçiler için önüne HTTPS kullanan bir web sunucusu koyun.", a.Name, port))
			port++
		}
	}
	if platform != "" {
		parts = append(parts, core.Tf("The images in here were built for %s. A computer of another kind may not start them.",
			"Buradaki imajlar %s için hazırlandı. Başka türde bir bilgisayar onları başlatamayabilir.", platform))
	}
	if slices.ContainsFunc(items, func(one packed) bool { return !one.built }) {
		parts = append(parts, core.T("Docker downloads the other images. If one of them is private, sign in first with `docker login`.",
			"Diğer imajları Docker indirir. Aralarında özel olan varsa önce `docker login` ile giriş yapın."))
	}
	for _, one := range items {
		for _, f := range one.spec.Folders {
			parts = append(parts, core.Tf("Not in here: the folder %s of the old machine. Copy its content to %s before the start.",
				"Burada olmayan: eski makinedeki %s klasörü. Başlatmadan önce içindekileri %s klasörüne kopyalayın.", f.Folder, folderFor(one, f)))
		}
	}
	parts = append(parts, core.T("Domains, certificates and scheduled tasks stay behind in Gocker. Set them up anew where the app runs now.",
		"Alan adları, sertifikalar ve zamanlanmış görevler Gocker’da kalır. Onları uygulamanın yeni yerinde yeniden kurun."))
	return core.Join("\n\n", parts...)
}
