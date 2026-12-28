package movein

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/lazyre"
)

// Kamal brings apps to a server from the computer of a person, where its settings and passwords stay. There is no panel to
// ask: what runs is read from the containers and their labels, and which address leads where from the file in which its
// web server writes that down for its next start.

const (
	kamalProxy = "kamal-proxy"
	kamalState = "/home/kamal-proxy/.config/kamal-proxy/kamal-proxy.state"
)

// role is what the labels of an app container say. Kamal starts the same image once for each role, such as web and job.
type role struct{ service, name, destination string }

func roleOf(n core.Neighbor) (role, bool) {
	r := role{n.Labels["service"], n.Labels["role"], n.Labels["destination"]}
	_, marked := n.Labels["destination"] // it is there and empty when an app has only one destination
	return r, marked && r.service != "" && r.name != "" && n.Service == "" && strings.HasPrefix(n.Name, r.String()+"-")
}

// String is how the names of its containers begin. The version follows.
func (r role) String() string {
	if r.destination == "" {
		return r.service + "-" + r.name
	}
	return r.service + "-" + r.name + "-" + r.destination
}

// accessory recognises a database or another helper of Kamal. It has one container, whose name never changes.
func accessory(n core.Neighbor) bool {
	_, told := n.Env["KAMAL_HOST"]
	_, inside := n.Networks["kamal"]
	return n.Service == "" && n.Name != "" && n.Labels["service"] == n.Name && n.Labels["role"] == "" && (told || inside)
}

// before2 tells whether a container comes from the first Kamal, which had Traefik as its web server.
func before2(n core.Neighbor) bool {
	for key := range n.Labels {
		if strings.HasPrefix(key, "traefik.http.") {
			return true
		}
	}
	return false
}

func findKamal(all []core.Neighbor) (Found, bool) {
	f := Found{Panel: Kamal}
	var proxy *core.Neighbor
	apps, old := false, false
	for n := range all {
		c := &all[n]
		if c.Name == kamalProxy && strings.Contains(c.Image, kamalProxy) {
			proxy = c
		} else if _, ok := roleOf(*c); ok {
			apps, old = true, old || before2(*c)
		}
	}
	switch {
	case proxy == nil && !apps:
		return f, false
	case proxy == nil && old:
		f.Problem = core.T(
			"Your apps here came with Kamal 1, which has another web server. Run “kamal upgrade” with Kamal 2 on your computer first, then come back.",
			"Buradaki uygulamalarınız Kamal 1 ile gelmiş; onun web sunucusu farklı. Önce bilgisayarınızda Kamal 2 ile “kamal upgrade” çalıştırın, sonra buraya dönün.")
	case proxy == nil:
		f.Problem = core.T(
			"Apps of Kamal run here, but not its web server, kamal-proxy. Gocker can only take over a machine whose visitors arrive through that one.",
			"Burada Kamal uygulamaları çalışıyor ama web sunucusu kamal-proxy yok. Gocker yalnızca ziyaretçileri onun üzerinden gelen bir makineyi devralabilir.")
	default:
		f.asks, f.Proxy = proxy.ID, []string{kamalProxy}
		if !proxy.Running {
			f.Problem = core.T(
				"The web server of Kamal, kamal-proxy, is stopped. Start it first: Gocker reads from it which address leads where.",
				"Kamal'ın web sunucusu kamal-proxy durmuş. Önce onu başlatın: Gocker hangi adresin nereye gittiğini ondan okur.")
		} else if !slices.ContainsFunc(proxy.Ports, func(p core.NeighborPort) bool {
			return (p.HostPort == 80 || p.HostPort == 443) && !strings.HasPrefix(p.HostIP, "127.")
		}) {
			f.Problem = core.T(
				"The web server of Kamal does not have the ports 80 and 443 here, so another program stands in front of it. Gocker cannot take over from that one.",
				"Kamal'ın web sunucusu burada 80 ve 443 portlarını kullanmıyor, yani önünde başka bir program var. Gocker onun yerini alamaz.")
		}
	}
	return f, true
}

// kamalRoute is what the web server of Kamal knows about one app.
type kamalRoute struct {
	Name    string
	Options struct {
		Hosts     []string
		Prefixes  []string `json:"path_prefixes"`
		Secure    bool     `json:"tls_enabled"`
		Cert      string   `json:"tls_certificate_path"` // set when a person brought one
		Key       string   `json:"tls_private_key_path"`
		Cache     string   `json:"acme_cache_path"`
		Directory string   `json:"acme_directory"` // who gives the certificates, "" = Let's Encrypt
		Canonical string   `json:"canonical_host"`
		Strip     bool     `json:"strip_prefix"`
	}
	Target struct {
		Health struct {
			Path string
			Port int
		} `json:"health_check_config"`
	} `json:"target_options"`
	Active []string `json:"active_targets"` // the beginning of the ID of a container and a port
}

// leads tells whether visitors of the route arrive at a container, and at which port of it.
func (r kamalRoute) leads(n core.Neighbor) (port int, ok bool) {
	for _, at := range r.Active {
		host, p, err := net.SplitHostPort(at)
		if err == nil && host != "" && (strings.HasPrefix(n.ID, host) || host == n.Name) {
			return cmp.Or(firstPort(p), 80), true
		}
	}
	return 0, false
}

// Reading is what the containers of Kamal told.
type Reading struct {
	Items []Holding
	Notes []core.Text       // about all of them
	Certs map[string][]byte // key and chain as PEM, by name
}

// ReadKamal is for Kamal what Read, OnServer and Settle are for a panel.
func (f Found) ReadKamal(ctx context.Context, e Engine, neighbors []core.Neighbor) (Reading, error) {
	routes, err := kamalRoutes(ctx, e, f.asks)
	if err != nil {
		return Reading{}, err
	}
	near := make([]core.Neighbor, len(neighbors))
	for n, c := range neighbors {
		c.Mounts = slices.DeleteFunc(slices.Clone(c.Mounts), assets)
		near[n] = c
	}
	var out Reading
	out.Items = OnServer(kamalItems(near, routes), near, nil)
	if err := Settle(ctx, e, out.Items); err != nil {
		return out, err
	}
	doors := doorsOf(near)
	for n := range out.Items {
		h := &out.Items[n]
		h.Built = h.Kind == KindApp && !h.First // the registry may ask for a sign-in, and the image is here already
		h.through(doors)
	}
	together(out.Items)
	out.Certs = kamalCerts(ctx, e, f.asks, routes)
	out.Notes = kamalNotes(out.Items, routes, near, out.Certs)
	return out, ctx.Err()
}

func kamalRoutes(ctx context.Context, e Engine, proxy string) ([]kamalRoute, error) {
	unclear := core.Conflict("kamal_unclear", core.T(
		"Gocker could not read from kamal-proxy which address leads where, so nothing was changed.",
		"Gocker hangi adresin nereye gittiğini kamal-proxy'den okuyamadı, bu yüzden hiçbir şey değiştirilmedi."))
	raw, err := e.ReadNeighborFile(ctx, proxy, kamalState)
	var known *core.Error
	if errors.As(err, &known) && known.Status == 404 { // nothing was ever deployed behind it
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var routes []kamalRoute
	if err := json.Unmarshal(raw, &routes); err != nil {
		return nil, unclear.With(err)
	}
	return routes, nil
}

var assetFolder = lazyre.New(`/apps/[^/]+/assets/volumes/[^/]+$`)

// assets recognises the folder in which Kamal mixes pictures and scripts of the last two versions. The image has its own.
func assets(m core.NeighborMount) bool {
	return m.Kind == core.MountBind && assetFolder.MatchString(path.Clean(m.Source))
}

// kamalItems makes an item of every role in every destination, and of every accessory. The latter come first: they need
// their names, which apps have in their code.
func kamalItems(all []core.Neighbor, routes []kamalRoute) (out []Item) {
	groups := map[role][]core.Neighbor{}
	var services, roles []string
	for _, c := range all {
		if r, ok := roleOf(c); ok {
			groups[r] = append(groups[r], c)
			services = append(services, r.service)
		}
	}
	services = plain(services)
	for _, c := range all {
		if !accessory(c) {
			continue
		}
		i := Item{ID: "accessory/" + c.Name, Name: c.Name, Host: c.Name, Project: projectOf(c.Name, services), Environment: "production", First: true,
			lead: c.ID, mine: func(n core.Neighbor) bool { return n.ID == c.ID }}
		i.App.Driver = core.DriverDocker
		i.App.MemoryMB, i.App.CPUMilli = c.MemoryMB, c.CPUMilli
		i.visitors(c, routes)
		if i.App.Web || !i.ready(c) {
			i.asImage(c)
		}
		out = append(out, i)
	}
	byName := map[string]role{}
	for r := range groups {
		byName[r.String()] = r
		roles = append(roles, r.String())
	}
	slices.Sort(roles)
	for _, name := range roles {
		r := byName[name]
		c := leader(groups[r], routes)
		i := Item{ID: "role/" + name, Name: r.title(groups), Host: name, Project: r.service, Environment: cmp.Or(r.destination, "production"), Unnamed: true,
			lead: c.ID, mine: func(n core.Neighbor) bool { o, ok := roleOf(n); return ok && o == r }}
		i.App.Driver = core.DriverDocker
		i.App.MemoryMB, i.App.CPUMilli = c.MemoryMB, c.CPUMilli
		i.visitors(c, routes)
		i.asImage(c)
		if slices.ContainsFunc(c.Command, func(s string) bool { return strings.Contains(s, "crontab") }) {
			i.note(core.T(
				"It starts commands at fixed times by itself, with cron. It goes on doing that here.",
				"Komutları cron ile belirli saatlerde kendisi başlatıyor. Burada da buna devam eder."))
		}
		out = append(out, i)
	}
	return out
}

// title is what people call an app: the role that answers the visitors has the name of the app itself.
func (r role) title(groups map[role][]core.Neighbor) string {
	main, alone := role{r.service, "web", r.destination}, true
	for o := range groups {
		alone = alone && (o == r || o.service != r.service || o.destination != r.destination)
	}
	if r != main && !alone {
		return r.String()
	}
	if r.destination == "" {
		return r.service
	}
	return r.service + "-" + r.destination
}

// projectOf finds the app an accessory belongs to. Kamal puts its name in front, unless a person chose another one.
func projectOf(name string, services []string) string {
	best := ""
	for _, s := range services {
		if strings.HasPrefix(name, s+"-") && len(s) > len(best) {
			best = s
		}
	}
	if best == "" && len(services) == 1 {
		best = services[0]
	}
	return best
}

// leader is the container that counts among all versions of a role: the one visitors arrive at, or the newest that runs.
func leader(all []core.Neighbor, routes []kamalRoute) core.Neighbor {
	rank := func(n core.Neighbor) int {
		switch {
		case n.Running && slices.ContainsFunc(routes, func(r kamalRoute) bool { _, ok := r.leads(n); return ok }):
			return 0
		case n.Running:
			return 1
		}
		return 2
	}
	return slices.MinFunc(all, func(a, b core.Neighbor) int {
		return cmp.Or(rank(a)-rank(b), b.Created.Compare(a.Created), strings.Compare(b.Name, a.Name))
	})
}

// visitors gives an item the addresses that lead to its container.
func (i *Item) visitors(c core.Neighbor, routes []kamalRoute) {
	for _, r := range routes {
		port, ok := r.leads(c)
		if !ok {
			continue
		}
		o := r.Options
		if i.App.Web = true; i.App.Port == 0 {
			i.App.Port = port
			if p := r.Target.Health; p.Port == 0 || p.Port == port {
				i.App.HealthPath = p.Path
			}
		}
		if len(o.Prefixes) == 0 {
			o.Prefixes = []string{"/"}
		}
		named := false
		for _, host := range o.Hosts {
			if host = strings.ToLower(strings.TrimSuffix(host, ".")); host == "" {
				continue
			}
			named = true
			for _, p := range o.Prefixes {
				d := core.Domain{Host: host, HTTPS: o.Secure, Path: strings.TrimSuffix(path.Clean("/"+p), "/")}
				d.Strip = d.Path != "" && o.Strip
				i.Domains = append(i.Domains, d)
			}
		}
		if o.Canonical != "" && len(o.Hosts) > 1 {
			i.note(core.Tf(
				"Visitors of its other names were sent on to %s. Here every name shows the app itself. To send them on, use Redirects.",
				"Diğer adlarına gelen ziyaretçiler %s adresine yönlendiriliyordu. Burada her ad uygulamanın kendisini gösterir. Yönlendirmek için Yönlendirmeler bölümünü kullanın.", o.Canonical))
		}
		if !named {
			i.note(core.T(
				"It answered under every address of this machine. Here it needs a name: add one under Addresses.",
				"Bu makinenin her adresinde yanıt veriyordu. Burada bir ada ihtiyacı var: Adresler bölümünden ekleyin."))
		}
	}
}

// asImage makes the item an app that goes on with its image.
func (i *Item) asImage(c core.Neighbor) {
	i.Kind, i.Source, i.Image = KindApp, core.SourceImage, imageName(c.Image)
	if c.Command == nil {
		return
	}
	// The version that runs brings its command along. This is for the next one.
	words := make([]string, len(c.Line))
	for n, w := range c.Line {
		words[n] = quoted(w)
	}
	if line := "exec " + strings.Join(words, " "); len(line) <= 1000 && !strings.ContainsFunc(line, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		i.App.RunCmd = line
		return
	}
	i.note(core.T(
		"It has a command of its own that does not fit into one line here. Before its next version, put it into a script in your code and write that under Settings → Start command.",
		"Buradaki tek satıra sığmayan kendi komutu var. Sonraki sürümden önce onu kodunuzdaki bir betiğe koyun ve betiği Ayarlar → Başlatma komutu bölümüne yazın."))
}

// engines are the images for which Gocker has a ready-made database.
var engines = map[string]string{
	"postgres": "postgresql", "postgis/postgis": "postgresql", "pgvector/pgvector": "postgresql", "timescale/timescaledb": "postgresql",
	"mysql": "mysql", "mariadb": "mariadb", "mongo": "mongodb",
	"redis": "redis", "valkey/valkey": "redis", "eqalpha/keydb": "keydb", "dragonflydb/dragonfly": "dragonfly",
}

func engineOf(image string) string {
	name, _, _ := strings.Cut(image, "@")
	if at := strings.LastIndexByte(name, ':'); at > strings.LastIndexByte(name, '/') {
		name = name[:at]
	}
	if host, rest, ok := strings.Cut(name, "/"); ok && (strings.ContainsAny(host, ".:") || host == "localhost") {
		name = rest
	}
	return engines[strings.TrimPrefix(strings.TrimPrefix(name, "docker/"), "library/")]
}

// ready makes an accessory one of our ready-made databases. That takes its image and all of its sign-in; when a part of
// that is missing, or lies in a file, it is better to leave everything as it is.
func (i *Item) ready(c core.Neighbor) bool {
	d := database{engine: engineOf(c.Image), image: c.Image}
	sql := func(key string) string {
		if v := c.Env["MARIADB_"+key]; v != "" && d.engine == "mariadb" {
			return v
		}
		return c.Env["MYSQL_"+key]
	}
	whole := false
	switch d.engine {
	case "postgresql":
		d.user = cmp.Or(c.Env["POSTGRES_USER"], "postgres")
		d.name, d.pass = cmp.Or(c.Env["POSTGRES_DB"], d.user), c.Env["POSTGRES_PASSWORD"]
		whole = d.pass != ""
	case "mysql", "mariadb":
		d.name, d.user, d.pass, d.master = sql("DATABASE"), sql("USER"), sql("PASSWORD"), sql("ROOT_PASSWORD")
		whole = d.name != "" && d.user != "" && d.pass != "" && d.master != ""
	case "mongodb":
		d.user, d.pass = c.Env["MONGO_INITDB_ROOT_USERNAME"], c.Env["MONGO_INITDB_ROOT_PASSWORD"]
		whole = d.user != "" && d.pass != ""
	case "redis", "keydb", "dragonfly":
		whole = true // its password is in its command
	}
	if whole {
		i.setDatabase(d)
	}
	return whole
}

// door is a port of an accessory that is open on the machine. Apps can have gone through that instead of using its name.
type door struct {
	host            string // the address of the machine as the settings of Kamal have it
	outside, inside int
	name            string
}

func doorsOf(all []core.Neighbor) (out []door) {
	for _, c := range all {
		host := c.Env["KAMAL_HOST"]
		if ip := net.ParseIP(host); !accessory(c) || !c.Running || host == "" || host == "localhost" || ip != nil && ip.IsLoopback() {
			continue
		}
		for _, p := range c.Ports {
			if p.HostPort > 0 && p.Protocol != "udp" {
				out = append(out, door{host, p.HostPort, p.Port, c.Name})
			}
		}
	}
	return out
}

var hostKey = lazyre.New(`(?i)(HOST|SERVER|ADDR)`)

// through makes variables lead to an accessory by its name when they led to it by the address of this machine: its port
// is closed here.
func (h *Holding) through(doors []door) {
	for n := range h.Env {
		v := &h.Env[n]
		for _, d := range doors {
			if !strings.Contains(v.Value, d.host) || d.name == h.Host {
				continue
			}
			in := regexp.MustCompile(`(^|@|//|,)` + regexp.QuoteMeta(net.JoinHostPort(d.host, strconv.Itoa(d.outside))) + `($|[/?,])`)
			v.Value = in.ReplaceAllString(v.Value, "${1}"+d.name+":"+strconv.Itoa(d.inside)+"${2}")
		}
		at := slices.IndexFunc(doors, func(d door) bool { return d.host == v.Value })
		if at < 0 || net.ParseIP(v.Value) == nil || !hostKey.MatchString(v.Key) {
			continue
		}
		// Only the address, as in DB_HOST. Which accessory is meant is certain when there is one, and its port stays the same.
		if d := doors[at]; len(doors) == 1 && d.inside == d.outside && d.name != h.Host {
			v.Value = d.name
			continue
		}
		h.note(core.Tf(
			"The variable %s leads to this machine by its address, %s. The ports of databases are closed here: write the name of the database there instead, for example %s.",
			"%s değişkeni bu makineye adresiyle gidiyor: %s. Veritabanlarının portları burada kapalıdır: oraya veritabanının adını yazın, örneğin %s.", v.Key, v.Value, doors[at].name))
	}
}

// together says which apps wrote into the same storage. From now on each has its own.
func together(all []Holding) {
	same := func(a, b core.NeighborMount) bool {
		return a.Kind == b.Kind && (a.Kind == core.MountVolume && a.Name == b.Name || a.Kind == core.MountBind && path.Clean(a.Source) == path.Clean(b.Source))
	}
	for n := range all {
		for _, c := range all[n].Copies {
			var others []string
			for o := range all {
				if o != n && slices.ContainsFunc(all[o].Copies, func(x Copy) bool { return same(c.From, x.From) }) {
					others = append(others, all[o].Name)
				}
			}
			if len(others) > 0 {
				all[n].note(core.Tf(
					"It shares the storage %s with %s. Here each of them gets a copy of its own, so none sees what another one writes from now on. If they need that, for example for one SQLite file, leave this machine as it is.",
					"%s alanını %s ile paylaşıyor. Burada her biri kendi kopyasını alır, yani bundan sonra biri diğerinin yazdığını görmez. Buna ihtiyaçları varsa, örneğin tek bir SQLite dosyası için, bu makineyi olduğu gibi bırakın.", c.From.Path, some(others)))
			}
		}
	}
}

// kamalCerts reads the certificates that people brought themselves and those that kamal-proxy got. What cannot be read is
// left out: a new one is asked for then.
func kamalCerts(ctx context.Context, e Engine, proxy string, routes []kamalRoute) map[string][]byte {
	out, until := map[string][]byte{}, map[string]time.Time{}
	take := func(host, key, chain string) {
		k, err := e.ReadNeighborFile(ctx, proxy, key)
		c := k
		if err == nil && chain != key {
			c, err = e.ReadNeighborFile(ctx, proxy, chain)
		}
		if data, end, ok := pairFor(host, k, c); err == nil && ok && end.After(until[host]) {
			out[host], until[host] = data, end
		}
	}
	kept := map[string][]string{} // the files in a folder of certificates
	for _, r := range routes {
		o := r.Options
		if !o.Secure {
			continue
		}
		for _, host := range o.Hosts {
			host = strings.ToLower(host)
			switch {
			case host == "":
			case o.Cert != "" || o.Key != "":
				take(host, o.Key, o.Cert)
			case path.IsAbs(o.Cache) && !strings.Contains(o.Directory, "staging"): // those are only for trying
				if _, looked := kept[o.Cache]; !looked {
					list, _ := e.AskNeighbor(ctx, proxy, nil, "find", o.Cache, "-type", "f")
					kept[o.Cache] = strings.Split(list, "\n")
				}
				for _, file := range kept[o.Cache] { // …/<something>/<name>, with the key and the chain in one file
					if path.Base(file) == host {
						take(host, file, file)
					}
				}
			}
		}
	}
	return out
}

// CodeAway tells that the image was built from code of its own, and nobody here knows where that is: Kamal builds on the
// computer of a person. They can name a repository for the next versions.
func (h Holding) CodeAway() bool { return h.Built && h.Source == core.SourceImage }

func kamalNotes(all []Holding, routes []kamalRoute, near []core.Neighbor, certs map[string][]byte) (out []core.Text) {
	out = append(out, core.T(
		"Kamal can run an app on several servers. Only what runs on this machine comes along, and Gocker cannot see from here whether there are others.",
		"Kamal bir uygulamayı birden çok sunucuda çalıştırabilir. Yalnızca bu makinede çalışanlar gelir ve Gocker başka sunucu olup olmadığını buradan göremez."))
	var lost, fresh, far []string
	for _, r := range routes {
		if len(r.Active) > 0 && !slices.ContainsFunc(near, func(n core.Neighbor) bool {
			_, ok := r.leads(n)
			return ok && slices.ContainsFunc(all, func(h Holding) bool { return h.mine(n) })
		}) {
			hosts := slices.DeleteFunc(slices.Clone(r.Options.Hosts), func(h string) bool { return h == "" })
			lost = append(lost, strings.TrimSuffix(r.Name+" ("+strings.Join(hosts, ", ")+")", " ()"))
		}
	}
	for _, h := range all {
		for _, d := range h.Domains {
			if d.HTTPS && certs[d.Host] == nil {
				fresh = append(fresh, d.Host)
			}
		}
		if from := registry(h.Image); !h.First && from != "" {
			far = append(far, from)
		}
	}
	if len(lost) > 0 {
		out = append(out, core.Tf(
			"kamal-proxy also leads visitors to something that Kamal did not start on this machine: %s. It stays where it is, and these addresses stop working when Gocker takes over.",
			"kamal-proxy ziyaretçileri Kamal'ın bu makinede başlatmadığı bir şeye de götürüyor: %s. O olduğu yerde kalır ve Gocker devraldığında bu adresler çalışmaz.", some(plain(lost))))
	}
	if len(fresh) > 0 {
		out = append(out, core.Tf(
			"Gocker gets new certificates for these names right after the switch: %s. Until they are there, which usually takes less than a minute, browsers show a warning.",
			"Gocker şu adlar için geçişten hemen sonra yeni sertifika alır: %s. Sertifikalar gelene kadar, bu genellikle bir dakikadan kısa sürer, tarayıcılar uyarı gösterir.", some(plain(fresh))))
	}
	if len(far) > 0 {
		out = append(out, core.Tf(
			"The images of your apps are on this machine already. If new ones shall be downloaded from %s later, Gocker may need the sign-in for that: Settings → Private images.",
			"Uygulamalarınızın imajları zaten bu makinede. İleride %s üzerinden yenileri indirilecekse Gocker'a oranın girişi gerekebilir: Ayarlar → Özel imajlar.", some(plain(far))))
	}
	return out
}

// registry is where an image is downloaded from, "" when that is only this machine or the computer of a person.
func registry(image string) string {
	host, _, ok := strings.Cut(image, "/")
	switch name, _, _ := strings.Cut(host, ":"); {
	case name == "localhost" || strings.HasPrefix(name, "127."):
		return ""
	case ok && strings.ContainsAny(host, ".:"):
		return host
	}
	return "Docker Hub"
}
