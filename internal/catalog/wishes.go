package catalog

import "github.com/boracomet/gocker/internal/core"

// wishes holds apps that many people run at home or in a team. The same rules count as in more.go: a main version where
// its makers offer one, else the newest.
var wishes = []Template{
	{
		ID: "forgejo", Name: "Forgejo", Category: categoryApp, Icon: "code", Web: true, MemoryMB: 512,
		Description: core.T(
			"A place for code that belongs to its community, with issues, pull requests and packages. Code is sent and fetched over the web address (https). The first account becomes the administrator, so create yours right away; it then approves everybody else.",
			"Topluluğuna ait bir kod deposu; iş kayıtları, birleştirme istekleri ve paketlerle. Kod web adresi (https) üzerinden gönderilip alınır. İlk hesap yönetici olur, bu yüzden kendinizinkini hemen oluşturun; diğer herkesi siz onaylarsınız."),
		Fields: []Field{
			made("secretKey", core.T("Secret key", "Gizli anahtar"), core.T("Protects stored sign-in data. Leave it empty and we make one. Do not change it later.", "Saklanan giriş bilgilerini korur. Boş bırakın, bir tane üretilir. Sonradan değiştirmeyin.")),
		},
		Image: "codeberg.org/forgejo/forgejo:15-rootless", Port: 3000, HealthPath: "/api/healthz",
		Env: []core.EnvVar{
			plain("FORGEJO__database__DB_TYPE", "sqlite3"), secret("FORGEJO__security__SECRET_KEY", "{{secretKey}}"),
			plain("FORGEJO__security__INSTALL_LOCK", "true"), plain("FORGEJO__server__DISABLE_SSH", "true"),
			plain("FORGEJO__service__DISABLE_REGISTRATION", "false"), plain("FORGEJO__service__REGISTER_MANUAL_CONFIRM", "true"),
		},
		Volumes: []core.Volume{volume("data", "/var/lib/gitea"), volume("config", "/etc/gitea")},
	},
	{
		ID: "drupal", Name: "Drupal", Category: categoryApp, Icon: "globe", Web: true, MemoryMB: 768,
		Description: core.T(
			"A strong system for larger websites with many kinds of content. The first visitor sets it up, so open it right away, and choose SQLite as the database: then there is nothing else to fill in.",
			"Çok çeşitli içeriği olan büyük siteler için güçlü bir sistem. İlk giren kişi kurulumu yapar, bu yüzden hemen açın ve veritabanı olarak SQLite seçin: o zaman dolduracak başka bir şey kalmaz."),
		Fields: []Field{},
		Image:  "drupal:11-apache", Port: 80,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("sites", "/opt/drupal/web/sites"), volume("modules", "/opt/drupal/web/modules"), volume("themes", "/opt/drupal/web/themes"), volume("profiles", "/opt/drupal/web/profiles")},
	},
	{
		ID: "joomla", Name: "Joomla", Category: categoryApp, Icon: "globe", Web: true, MemoryMB: 768,
		Description: core.T(
			"Websites with articles, menus and members, in many languages. It brings its own database and sets itself up. You sign in at the page /administrator.",
			"Yazıları, menüleri ve üyeleri olan, birçok dilde web siteleri. Veritabanı içinde gelir ve kurulumunu kendisi yapar. /administrator sayfasından girersiniz."),
		Fields:  []Field{adminEmail(), adminPassword(), insidePassword()},
		Service: "joomla", Port: 80, StartTime: slowStart,
		Env:        []core.EnvVar{plain("ADMIN_EMAIL", "{{email}}"), secret("ADMIN_PASSWORD", "{{adminPassword}}"), secret("DB_PASSWORD", "{{dbPassword}}")},
		Connection: []Connection{line(core.T("Editor page", "Düzenleme sayfası"), "/administrator"), line(core.T("Sign-in name", "Giriş adı"), "admin"), hidden(core.T("First password", "İlk şifre"), "{{env:ADMIN_PASSWORD}}")},
		Compose: `services:
  joomla:
    image: joomla:6-apache
    restart: unless-stopped
    depends_on:
      db: {condition: service_healthy}
    environment:
      JOOMLA_DB_HOST: db
      JOOMLA_DB_NAME: joomla
      JOOMLA_DB_USER: joomla
      JOOMLA_DB_PASSWORD: ${DB_PASSWORD}
      JOOMLA_SITE_NAME: Joomla
      JOOMLA_ADMIN_USER: Administrator
      JOOMLA_ADMIN_USERNAME: admin
      JOOMLA_ADMIN_PASSWORD: ${ADMIN_PASSWORD}
      JOOMLA_ADMIN_EMAIL: ${ADMIN_EMAIL}
    volumes:
      - site:/var/www/html
` + mariadbPart("joomla") + `
volumes:
  site:
  database:
`,
	},
	{
		ID: "bookstack", Name: "BookStack", Category: categoryApp, Icon: "note", Web: true, MemoryMB: 768,
		Description: core.T(
			"Instructions and knowledge, ordered like books with chapters and pages. It brings its own database. Sign in with admin@admin.com and the password “password”, and change both at once.",
			"Talimatlar ve bilgiler, bölümleri ve sayfaları olan kitaplar gibi düzenli. Veritabanı içinde gelir. admin@admin.com ve “password” şifresiyle girin, ikisini de hemen değiştirin."),
		Fields:  []Field{mainAddress(), hexKey("appKey", 32, core.T("Secret key", "Gizli anahtar")), insidePassword()},
		Service: "bookstack", Port: 80, HealthPath: "/status", StartTime: slowStart,
		Env: []core.EnvVar{plain("ADDRESS", "{{address}}"), secret("APP_KEY", "{{appKey}}"), secret("DB_PASSWORD", "{{dbPassword}}")},
		Compose: `services:
  bookstack:
    image: linuxserver/bookstack:latest
    restart: unless-stopped
    depends_on:
      db: {condition: service_healthy}
    environment:
      APP_URL: ${ADDRESS}
      APP_KEY: ${APP_KEY}
      DB_HOST: db
      DB_PORT: "3306"
      DB_DATABASE: bookstack
      DB_USERNAME: bookstack
      DB_PASSWORD: ${DB_PASSWORD}
    volumes:
      - config:/config
` + mariadbPart("bookstack") + `
volumes:
  config:
  database:
`,
	},
	{
		ID: "kavita", Name: "Kavita", Category: categoryApp, Icon: "note", Web: true, MemoryMB: 768,
		Description: core.T(
			"Reads your comics, manga and e-books in the browser and remembers the page. The first visitor creates the administrator account, so open it right away. Put your files into its folder /books.",
			"Çizgi roman, manga ve e-kitaplarınızı tarayıcıda okutur, kaldığınız sayfayı hatırlar. İlk giren kişi yönetici hesabını oluşturur, bu yüzden hemen açın. Dosyalarınızı /books klasörüne koyun."),
		Fields: []Field{},
		Image:  "jvmilazz0/kavita:latest", Port: 5000, HealthPath: "/api/health",
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("config", "/kavita/config"), volume("books", "/books")},
	},
	{
		ID: "komga", Name: "Komga", Category: categoryApp, Icon: "note", Web: true, MemoryMB: 1024,
		Description: core.T(
			"A library for comics and magazines that reading apps on the phone and tablet can open too. The first visitor creates the administrator account, so open it right away. Put your files into its folder /data.",
			"Çizgi roman ve dergiler için bir kitaplık; telefon ve tabletteki okuma uygulamaları da açabilir. İlk giren kişi yönetici hesabını oluşturur, bu yüzden hemen açın. Dosyalarınızı /data klasörüne koyun."),
		Fields: []Field{},
		Image:  "gotson/komga:1.x", Port: 25600, HealthPath: "/actuator/health", StartTime: slowStart,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("config", "/config"), volume("books", "/data")},
	},
	{
		ID: "it-tools", Name: "IT Tools", Category: categoryApp, Icon: "code", Web: true, MemoryMB: 64,
		Description: core.T(
			"Many small helpers for developers on one page: convert, encode, compare, make passwords. Everything happens in the browser and nothing is stored.",
			"Geliştiriciler için tek sayfada birçok küçük yardımcı: dönüştürme, kodlama, karşılaştırma, şifre üretme. Her şey tarayıcıda olur, hiçbir şey saklanmaz."),
		Fields: []Field{},
		Image:  "corentinth/it-tools:latest", Port: 80,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{},
	},
	{
		ID: "excalidraw", Name: "Excalidraw", Category: categoryApp, Icon: "note", Web: true, MemoryMB: 64,
		Description: core.T(
			"A whiteboard for sketches that look drawn by hand. Drawings stay in the browser of the person who makes them, so save those you want to keep as a file.",
			"Elle çizilmiş gibi duran taslaklar için bir beyaz tahta. Çizimler, çizen kişinin tarayıcısında kalır; saklamak istediklerinizi dosya olarak kaydedin."),
		Fields: []Field{},
		Image:  "excalidraw/excalidraw:latest", Port: 80,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{},
	},
	{
		ID: "gotify", Name: "Gotify", Category: categoryApp, Icon: "bell", Web: true, MemoryMB: 128,
		Description: core.T(
			"Your own messages from scripts and programs, in the browser and on Android.",
			"Betiklerden ve programlardan gelen kendi iletileriniz; tarayıcıda ve Android'de."),
		Fields: []Field{adminUser(), adminPassword()},
		Image:  "gotify/server:3", Port: 80, HealthPath: "/health",
		Env:        []core.EnvVar{plain("GOTIFY_DEFAULTUSER_NAME", "{{adminUser}}"), secret("GOTIFY_DEFAULTUSER_PASS", "{{adminPassword}}")},
		Volumes:    []core.Volume{volume("data", "/app/data")},
		Connection: signIn("GOTIFY_DEFAULTUSER_NAME", "GOTIFY_DEFAULTUSER_PASS"),
	},
	{
		ID: "kanboard", Name: "Kanboard", Category: categoryApp, Icon: "check", Web: true, MemoryMB: 128,
		Description: core.T(
			"A plain board with cards for what is to do, in progress and done. Sign in with the name “admin” and the password “admin”, and change the password at once.",
			"Yapılacak, yapılıyor ve bitti kartları olan sade bir pano. “admin” adı ve “admin” şifresiyle girin ve şifreyi hemen değiştirin."),
		Fields: []Field{},
		Image:  "kanboard/kanboard:latest", Port: 80, HealthPath: "/healthcheck.php",
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("data", "/var/www/app/data"), volume("plugins", "/var/www/app/plugins")},
	},
	{
		ID: "trilium", Name: "Trilium Notes", Category: categoryApp, Icon: "note", Web: true, MemoryMB: 512,
		Description: core.T(
			"Notes in a tree that can grow very large, for one person, with links, drawings and code. The first visitor chooses the password, so open it right away.",
			"Tek kişi için, çok büyüyebilen bir ağaçta notlar; bağlantılar, çizimler ve kodla. Şifreyi ilk giren kişi belirler, bu yüzden hemen açın."),
		Fields: []Field{},
		Image:  "triliumnext/trilium:stable", Port: 8080, HealthPath: "/api/health-check",
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("data", "/home/node/trilium-data")},
	},
	{
		ID: "searxng", Name: "SearXNG", Category: categoryApp, Icon: "search", Web: true, MemoryMB: 512,
		Description: core.T(
			"Asks many search engines at once and does not tell them who is searching. Everybody who knows the address can use it. If it is only for you, choose under Domains who can open it.",
			"Birçok arama motoruna aynı anda sorar ve arayanın kim olduğunu onlara söylemez. Adresi bilen herkes kullanabilir. Yalnızca sizin içinse Alan adları altında kimin açabileceğini seçin."),
		Fields: []Field{address("http://localhost:8080", "SEARXNG_BASE_URL"), secretKey()},
		Image:  "searxng/searxng:latest", Port: 8080, HealthPath: "/healthz",
		Env:     []core.EnvVar{plain("SEARXNG_BASE_URL", "{{address}}"), secret("SEARXNG_SECRET", "{{secretKey}}")},
		Volumes: []core.Volume{volume("config", "/etc/searxng")},
	},
	{
		ID: "homebox", Name: "Homebox", Category: categoryApp, Icon: "archive", Web: true, MemoryMB: 128,
		Description: core.T(
			"Remembers what you own, where it lies and until when it has a guarantee. Create your account right away and then set the variable HBOX_OPTIONS_ALLOW_REGISTRATION to false, so that nobody else can join.",
			"Nelere sahip olduğunuzu, nerede durduklarını ve garantilerinin ne zaman bittiğini hatırlar. Hesabınızı hemen oluşturun, sonra HBOX_OPTIONS_ALLOW_REGISTRATION değişkenini false yapın ki başka kimse katılamasın."),
		Fields: []Field{hexKey("pepper", 64, core.T("Secret key", "Gizli anahtar"))},
		Image:  "ghcr.io/sysadminsmedia/homebox:0", Port: 7745, HealthPath: "/api/v1/status",
		Env:     []core.EnvVar{secret("HBOX_AUTH_API_KEY_PEPPER", "{{pepper}}"), plain("HBOX_OPTIONS_ALLOW_REGISTRATION", "true"), plain("HBOX_OPTIONS_ALLOW_ANALYTICS", "false")},
		Volumes: []core.Volume{volume("data", "/data")},
	},
	{
		ID: "nocodb", Name: "NocoDB", Category: categoryApp, Icon: "stack", Web: true, MemoryMB: 1536,
		Description: core.T(
			"Works with a database as with a spreadsheet: tables, forms and boards for the whole team. The first visitor creates the owner account, so open it right away.",
			"Veritabanıyla bir hesap tablosu gibi çalışın: bütün ekip için tablolar, formlar ve panolar. İlk giren kişi sahip hesabını oluşturur, bu yüzden hemen açın."),
		Fields: []Field{secretKey()},
		Image:  "nocodb/nocodb:latest", Port: 8080, HealthPath: "/api/v1/health", StartTime: slowStart,
		Env:     []core.EnvVar{secret("NC_AUTH_JWT_SECRET", "{{secretKey}}"), plain("NC_DISABLE_TELE", "true")},
		Volumes: []core.Volume{volume("data", "/usr/app/data")},
	},
	{
		ID: "privatebin", Name: "PrivateBin", Category: categoryApp, Icon: "lock", Web: true, MemoryMB: 128,
		Description: core.T(
			"Send a text or a password as a link that ends by itself. The browser encrypts it, so the server cannot read it. It needs an address with https.",
			"Bir metni ya da şifreyi, kendiliğinden sona eren bir bağlantıyla gönderin. Tarayıcı şifrelediği için sunucu okuyamaz. https'li bir adres ister."),
		Fields: []Field{},
		Image:  "privatebin/nginx-fpm-alpine:latest", Port: 8080,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("data", "/srv/data")},
	},
	{
		ID: "mailpit", Name: "Mailpit", Category: categoryApp, Icon: "mail", Web: true, MemoryMB: 128,
		Description: core.T(
			"Catches the e-mails of programs you are still testing and shows them to you; nothing leaves it. Let your apps send to the address on the app's page, with any name and password.",
			"Denediğiniz programların e-postalarını yakalar ve size gösterir; dışarı hiçbir şey gitmez. Uygulamalarınız, uygulama sayfasındaki adrese herhangi bir ad ve şifreyle göndersin."),
		Fields: []Field{adminPassword()},
		Image:  "axllent/mailpit:v1", Port: 8025, HealthPath: "/livez",
		Command: `MP_UI_AUTH="admin:$MAILPIT_PASSWORD" exec /mailpit`,
		Env: []core.EnvVar{
			secret("MAILPIT_PASSWORD", "{{adminPassword}}"), plain("MP_DATABASE", "/data/mailpit.db"),
			plain("MP_SMTP_AUTH_ACCEPT_ANY", "1"), plain("MP_SMTP_AUTH_ALLOW_INSECURE", "1"),
		},
		Volumes: []core.Volume{volume("data", "/data")},
		Connection: []Connection{
			line(core.T("Mail server for your apps", "Uygulamalarınız için posta sunucusu"), "{{slug}}:1025"),
			line(core.T("Sign-in name", "Giriş adı"), "admin"), hidden(core.T("First password", "İlk şifre"), "{{env:MAILPIT_PASSWORD}}"),
		},
	},
	{
		ID: "beszel", Name: "Beszel", Category: categoryApp, Icon: "pulse", Web: true, MemoryMB: 128,
		Description: core.T(
			"Shows how your other machines are doing: processor, memory, disk and containers, with warnings. The first visitor creates the administrator account, so open it right away. Every machine you add then gets a small program of its own.",
			"Diğer makinelerinizin durumunu gösterir: işlemci, bellek, disk ve konteynerler; uyarı da verir. İlk giren kişi yönetici hesabını oluşturur, bu yüzden hemen açın. Eklediğiniz her makineye sonra küçük bir program kurulur."),
		Fields: []Field{},
		Image:  "henrygd/beszel:0", Port: 8090, HealthPath: "/api/health",
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("data", "/beszel_data")},
	},
	{
		ID: "docuseal", Name: "DocuSeal", Category: categoryApp, Icon: "check", Web: true, MemoryMB: 1024,
		Description: core.T(
			"Have documents filled in and signed online. The first visitor creates the administrator account, so open it right away. To send requests by e-mail, enter your mail server in its settings.",
			"Belgeleri internetten doldurtun ve imzalatın. İlk giren kişi yönetici hesabını oluşturur, bu yüzden hemen açın. İstekleri e-postayla göndermek için ayarlarına posta sunucunuzu girin."),
		Fields: []Field{},
		Image:  "docuseal/docuseal:latest", Port: 3000, HealthPath: "/up", StartTime: slowStart,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("data", "/data")},
	},
	{
		ID: "qdrant", Name: "Qdrant", Category: categoryApp, Icon: "search", Web: true, MemoryMB: 1024,
		Description: core.T(
			"A database for searching by meaning, which many AI programs use. Programs need the key from the app's page; people find their way around at the page /dashboard.",
			"Anlama göre arama yapan, birçok yapay zekâ programının kullandığı bir veritabanı. Programlar, uygulamanın sayfasındaki anahtarı ister; insanlar /dashboard sayfasında gezinebilir."),
		Fields: []Field{secretKey()},
		Image:  "qdrant/qdrant:v1", Port: 6333, HealthPath: "/healthz",
		Env:     []core.EnvVar{secret("QDRANT__SERVICE__API_KEY", "{{secretKey}}"), plain("QDRANT__TELEMETRY_DISABLED", "true")},
		Volumes: []core.Volume{volume("storage", "/qdrant/storage"), volume("snapshots", "/qdrant/snapshots")},
		Connection: []Connection{
			line(core.T("Address for your apps", "Uygulamalarınız için adres"), "http://{{slug}}:6333"),
			hidden(core.T("Key", "Anahtar"), "{{env:QDRANT__SERVICE__API_KEY}}"),
		},
	},
	{
		ID: "code-server", Name: "code-server", Category: categoryApp, Icon: "code", Web: true, MemoryMB: 1024,
		Description: core.T(
			"VS Code in the browser, with a terminal and your files. Whoever knows the password can run programs in it, so choose a long one.",
			"Tarayıcıda VS Code; terminali ve dosyalarınızla. Şifreyi bilen herkes içinde program çalıştırabilir, bu yüzden uzun bir şifre seçin."),
		Fields: []Field{adminPassword()},
		Image:  "codercom/code-server:latest", Port: 8080, HealthPath: "/healthz",
		Env:        []core.EnvVar{secret("PASSWORD", "{{adminPassword}}"), plain("CS_DISABLE_GETTING_STARTED_OVERRIDE", "1")},
		Volumes:    []core.Volume{volume("home", "/home/coder")},
		Connection: []Connection{hidden(core.T("Password", "Şifre"), "{{env:PASSWORD}}")},
	},
	{
		ID: "homarr", Name: "Homarr", Category: categoryApp, Icon: "stack", Web: true, MemoryMB: 768,
		Description: core.T(
			"A start page for all your apps, arranged with the mouse. The first visitor sets it up, so open it right away.",
			"Bütün uygulamalarınız için fareyle düzenlenen bir başlangıç sayfası. İlk giren kişi kurulumu yapar, bu yüzden hemen açın."),
		Fields: []Field{hexKey("encryptionKey", 64, core.T("Secret key", "Gizli anahtar"))},
		Image:  "ghcr.io/homarr-labs/homarr:latest", Port: 7575, StartTime: slowStart,
		// PORT is meant for its inner part only. With the port of the whole app in it, two programs want the same one.
		Command: `PORT=3000 exec /app/entrypoint.sh sh run.sh`,
		Env:     []core.EnvVar{secret("SECRET_ENCRYPTION_KEY", "{{encryptionKey}}")},
		Volumes: []core.Volume{volume("data", "/appdata")},
	},
	{
		ID: "miniflux", Name: "Miniflux", Category: categoryApp, Icon: "rss", Web: true, MemoryMB: 256,
		Description: core.T(
			"A very plain and quick reader for the news of all your websites. It brings its own database.",
			"Bütün sitelerinizin haberleri için çok sade ve hızlı bir okuyucu. Veritabanı içinde gelir."),
		Fields:  []Field{address("http://localhost", "ADDRESS"), adminUser(), adminPassword(), insidePassword()},
		Service: "miniflux", Port: 8080, HealthPath: "/healthcheck",
		Env: []core.EnvVar{
			plain("ADDRESS", "{{address}}"), plain("ADMIN_USER", "{{adminUser}}"), secret("ADMIN_PASSWORD", "{{adminPassword}}"), secret("DB_PASSWORD", "{{dbPassword}}"),
		},
		Connection: signIn("ADMIN_USER", "ADMIN_PASSWORD"),
		Compose: `services:
  miniflux:
    image: miniflux/miniflux:latest
    restart: unless-stopped
    depends_on:
      db: {condition: service_healthy}
    environment:
      DATABASE_URL: postgres://miniflux:${DB_PASSWORD}@db/miniflux?sslmode=disable
      RUN_MIGRATIONS: "1"
      CREATE_ADMIN: "1"
      ADMIN_USERNAME: ${ADMIN_USER}
      ADMIN_PASSWORD: ${ADMIN_PASSWORD}
      BASE_URL: ${ADDRESS}
` + postgresPart("miniflux", "miniflux") + `
volumes:
  database:
`,
	},
	{
		ID: "firefly", Name: "Firefly III", Category: categoryApp, Icon: "chart", Web: true, MemoryMB: 768,
		Description: core.T(
			"Keeps an eye on your money: accounts, budgets, bills and where it all went. It brings its own database. The first visitor creates the owner account, so open it right away.",
			"Paranızı takip eder: hesaplar, bütçeler, faturalar ve hepsinin nereye gittiği. Veritabanı içinde gelir. İlk giren kişi sahip hesabını oluşturur, bu yüzden hemen açın."),
		Fields:  []Field{address("http://localhost", "ADDRESS"), hexKey("appKey", 32, core.T("Secret key", "Gizli anahtar")), insidePassword()},
		Service: "firefly", Port: 8080, HealthPath: "/health", StartTime: slowStart,
		Env: []core.EnvVar{plain("ADDRESS", "{{address}}"), secret("APP_KEY", "{{appKey}}"), secret("DB_PASSWORD", "{{dbPassword}}")},
		Compose: `services:
  firefly:
    image: fireflyiii/core:version-6
    restart: unless-stopped
    stop_signal: SIGTERM # it does not hear the one its image names and would be waited for
    depends_on:
      db: {condition: service_healthy}
    environment:
      APP_URL: ${ADDRESS}
      APP_KEY: ${APP_KEY}
      TRUSTED_PROXIES: "**"
      DB_CONNECTION: mysql
      DB_HOST: db
      DB_PORT: "3306"
      DB_DATABASE: firefly
      DB_USERNAME: firefly
      DB_PASSWORD: ${DB_PASSWORD}
    volumes:
      - upload:/var/www/html/storage/upload
` + mariadbPart("firefly") + `
volumes:
  upload:
  database:
`,
	},
	{
		ID: "karakeep", Name: "Karakeep", Category: categoryApp, Icon: "archive", Web: true, MemoryMB: 1024,
		Description: core.T(
			"Saves links, notes and pictures from the browser and the phone, so that you find them again. The first account becomes the administrator, so create yours right away and then set the variable DISABLE_SIGNUPS to true.",
			"Bağlantıları, notları ve resimleri tarayıcıdan ve telefondan kaydeder, yeniden bulmanızı sağlar. İlk hesap yönetici olur, bu yüzden kendinizinkini hemen oluşturun, sonra DISABLE_SIGNUPS değişkenini true yapın."),
		Fields: []Field{address("http://localhost:3000", "NEXTAUTH_URL"), secretKey()},
		Image:  "ghcr.io/karakeep-app/karakeep:release", Port: 3000, HealthPath: "/api/health", StartTime: slowStart,
		Env: []core.EnvVar{
			plain("NEXTAUTH_URL", "{{address}}"), secret("NEXTAUTH_SECRET", "{{secretKey}}"), plain("DATA_DIR", "/data"), plain("DISABLE_SIGNUPS", "false"),
		},
		Volumes: []core.Volume{volume("data", "/data")},
	},
	{
		ID: "pgadmin", Name: "pgAdmin", Category: categoryApp, Icon: "database", Web: true, MemoryMB: 512,
		Description: core.T(
			"Looks into your PostgreSQL databases and changes them, with all the tools of its makers. Add a server there with the name and the password from the page of your database.",
			"PostgreSQL veritabanlarınızın içine bakın ve değiştirin; yapımcılarının bütün araçlarıyla. Veritabanınızın sayfasındaki ad ve şifreyle orada bir sunucu ekleyin."),
		Fields: []Field{adminEmail(), adminPassword()},
		Image:  "dpage/pgadmin4:9", Port: 8080, HealthPath: "/misc/ping", StartTime: slowStart,
		Env:        []core.EnvVar{plain("PGADMIN_DEFAULT_EMAIL", "{{email}}"), secret("PGADMIN_DEFAULT_PASSWORD", "{{adminPassword}}"), plain("PGADMIN_LISTEN_PORT", "8080")},
		Volumes:    []core.Volume{volume("data", "/var/lib/pgadmin")},
		Connection: signIn("PGADMIN_DEFAULT_EMAIL", "PGADMIN_DEFAULT_PASSWORD"),
	},
}
