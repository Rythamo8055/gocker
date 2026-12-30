package catalog

import (
	"strings"

	"github.com/boracomet/gocker/internal/core"
)

// more holds further apps of a single container. A few of their makers offer exact versions or the newest one, nothing
// in between; those have the newest, because with an exact one security fixes would never arrive.
var more = []Template{
	{
		ID: "jellyfin", Name: "Jellyfin", Category: categoryApp, Icon: "play", Web: true, MemoryMB: 2048,
		Description: core.T(
			"Your own films, series and music on the TV, phone and computer. The first visitor sets it up, so open it right away. Put your files into its folder /media, for example on the page Files, and choose that folder when you add a library.",
			"Kendi film, dizi ve müzikleriniz televizyonda, telefonda ve bilgisayarda. İlk giren kişi kurulumu yapar, bu yüzden hemen açın. Dosyalarınızı /media klasörüne koyun, örneğin Dosyalar sayfasından; kitaplık eklerken de bu klasörü seçin."),
		Fields: []Field{},
		Image:  "jellyfin/jellyfin:12", Port: 8096, HealthPath: "/health", StartTime: slowStart,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("config", "/config"), volume("cache", "/cache"), volume("media", "/media")},
	},
	{
		ID: "audiobookshelf", Name: "Audiobookshelf", Category: categoryApp, Icon: "rss", Web: true, MemoryMB: 512,
		Description: core.T(
			"Audiobooks and podcasts from your own server, and it remembers where you stopped. The first visitor creates the owner account, so open it right away. Put your files into its folders /audiobooks and /podcasts.",
			"Kendi sunucunuzdan sesli kitaplar ve podcast'ler; nerede kaldığınızı hatırlar. İlk giren kişi sahip hesabını oluşturur, bu yüzden hemen açın. Dosyalarınızı /audiobooks ve /podcasts klasörlerine koyun."),
		Fields: []Field{},
		Image:  "ghcr.io/advplyr/audiobookshelf:v3", Port: 80,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("config", "/config"), volume("metadata", "/metadata"), volume("audiobooks", "/audiobooks"), volume("podcasts", "/podcasts")},
	},
	{
		ID: "navidrome", Name: "Navidrome", Category: categoryApp, Icon: "play", Web: true, MemoryMB: 256,
		Description: core.T(
			"Your music collection in the browser and in many phone apps. The first visitor creates the administrator account, so open it right away. Put your music into its folder /music.",
			"Müzik koleksiyonunuz tarayıcıda ve birçok telefon uygulamasında. İlk giren kişi yönetici hesabını oluşturur, bu yüzden hemen açın. Müziklerinizi /music klasörüne koyun."),
		Fields: []Field{},
		Image:  "deluan/navidrome:latest", Port: 4533,
		Env:     []core.EnvVar{plain("ND_ENABLEINSIGHTSCOLLECTOR", "false")},
		Volumes: []core.Volume{volume("data", "/data"), volume("music", "/music")},
	},
	{
		ID: "actual", Name: "Actual Budget", Category: categoryApp, Icon: "chart", Web: true, MemoryMB: 256,
		Description: core.T(
			"Plan your money: what comes in, what goes out and what is left. It only works at an address with https, so give it a domain. The first visitor chooses the password, so open it right away.",
			"Paranızı planlayın: ne geliyor, ne gidiyor, ne kalıyor. Yalnızca https'li bir adreste çalışır, bu yüzden ona bir alan adı verin. Şifreyi ilk giren kişi belirler, bu yüzden hemen açın."),
		Fields: []Field{},
		Image:  "actualbudget/actual-server:latest", Port: 5006,
		Env:     []core.EnvVar{},
		Volumes: []core.Volume{volume("data", "/data")},
	},
	{
		ID: "mealie", Name: "Mealie", Category: categoryApp, Icon: "note", Web: true, MemoryMB: 1024,
		Description: core.T(
			"A cookbook that takes recipes from any website, plans the week and writes the shopping list. Sign in with changeme@example.com and the password “MyPassword”, and change both at once.",
			"Herhangi bir siteden tarif alan, haftayı planlayan ve alışveriş listesini yazan bir yemek kitabı. changeme@example.com ve “MyPassword” şifresiyle girin, ikisini de hemen değiştirin."),
		Fields: []Field{address("http://localhost:9000", "BASE_URL")},
		// Its makers ask people to name an exact version and to read the notes before they take a newer one.
		Image: "ghcr.io/mealie-recipes/mealie:v3.33.0", Port: 9000, StartTime: slowStart,
		Env:     []core.EnvVar{plain("BASE_URL", "{{address}}"), plain("ALLOW_SIGNUP", "false")},
		Volumes: []core.Volume{volume("data", "/app/data")},
	},
	{
		ID: "stirling-pdf", Name: "Stirling PDF", Category: categoryApp, Icon: "archive", Web: true, MemoryMB: 4096,
		Description: core.T(
			"Joins, splits, signs, converts and reads PDF files in the browser. Your files stay on your server. It needs a lot of memory (4 GB) for large files.",
			"PDF dosyalarını tarayıcıda birleştirir, böler, imzalar, dönüştürür ve okur. Dosyalarınız sunucunuzda kalır. Büyük dosyalar için çok bellek (4 GB) ister."),
		Fields: []Field{adminUser(), adminPassword()},
		Image:  "stirlingtools/stirling-pdf:latest", Port: 8080, HealthPath: "/api/v1/info/status", StartTime: slowStart,
		Env:        []core.EnvVar{plain("SECURITY_INITIALLOGIN_USERNAME", "{{adminUser}}"), secret("SECURITY_INITIALLOGIN_PASSWORD", "{{adminPassword}}")},
		Volumes:    []core.Volume{volume("configs", "/configs"), volume("storage", "/storage")},
		Connection: signIn("SECURITY_INITIALLOGIN_USERNAME", "SECURITY_INITIALLOGIN_PASSWORD"),
	},
	{
		ID: "open-webui", Name: "Open WebUI", Category: categoryApp, Icon: "flow", Web: true, MemoryMB: 2048,
		Description: core.T(
			"Talk to AI models in the browser, also with several people. It brings no model: in its settings you enter the address of an Ollama or the key of a service such as OpenAI.",
			"Yapay zekâ modelleriyle tarayıcıda konuşun, birkaç kişi de kullanabilir. Model içinde gelmez: ayarlarından bir Ollama'nın adresini ya da OpenAI gibi bir hizmetin anahtarını girersiniz."),
		Fields: []Field{adminEmail(), adminPassword(), secretKey()},
		Image:  "ghcr.io/open-webui/open-webui:main", Port: 8080, HealthPath: "/health", StartTime: slowStart,
		Env: []core.EnvVar{
			plain("WEBUI_ADMIN_EMAIL", "{{email}}"), secret("WEBUI_ADMIN_PASSWORD", "{{adminPassword}}"), secret("WEBUI_SECRET_KEY", "{{secretKey}}"),
		},
		Volumes:    []core.Volume{volume("data", "/app/backend/data")},
		Connection: signIn("WEBUI_ADMIN_EMAIL", "WEBUI_ADMIN_PASSWORD"),
	},
	{
		ID: "ntfy", Name: "ntfy", Category: categoryApp, Icon: "bell", Web: true, MemoryMB: 128,
		Description: core.T(
			"Sends messages from your scripts and programs to your phone. Nobody can read or send without an account. If you add a domain later, type its address into the variable NTFY_BASE_URL. iPhones only show messages at once when you also set NTFY_UPSTREAM_BASE_URL to https://ntfy.sh, which then learns that there is a message.",
			"Betiklerinizden ve programlarınızdan telefonunuza ileti gönderir. Hesabı olmayan kimse okuyamaz ve gönderemez. Alan adını sonradan eklerseniz adresini NTFY_BASE_URL değişkenine yazın. iPhone'lar iletileri hemen ancak NTFY_UPSTREAM_BASE_URL değişkenine https://ntfy.sh yazarsanız gösterir; o hizmet o zaman bir ileti olduğunu öğrenir."),
		Fields: []Field{address("http://localhost", "NTFY_BASE_URL"), adminPassword()},
		Image:  "binwiederhier/ntfy:v2", Port: 80, HealthPath: "/v1/health",
		// The first account can only be made with its own command, which refuses when there is one already, or no file yet.
		Command: `touch /var/lib/ntfy/user.db && ntfy user add --role=admin admin || ntfy user change-role admin admin && exec ntfy serve`,
		Env: []core.EnvVar{
			plain("NTFY_BASE_URL", "{{address}}"), secret("NTFY_PASSWORD", "{{adminPassword}}"), plain("NTFY_BEHIND_PROXY", "true"),
			plain("NTFY_AUTH_FILE", "/var/lib/ntfy/user.db"), plain("NTFY_AUTH_DEFAULT_ACCESS", "deny-all"), plain("NTFY_ENABLE_LOGIN", "true"),
			plain("NTFY_CACHE_FILE", "/var/lib/ntfy/cache.db"), plain("NTFY_ATTACHMENT_CACHE_DIR", "/var/lib/ntfy/attachments"),
		},
		Volumes:    []core.Volume{volume("data", "/var/lib/ntfy")},
		Connection: []Connection{line(core.T("Sign-in name", "Giriş adı"), "admin"), hidden(core.T("First password", "İlk şifre"), "{{env:NTFY_PASSWORD}}")},
	},
	{
		ID: "meilisearch", Name: "Meilisearch", Category: categoryApp, Icon: "search", Web: true, MemoryMB: 1024,
		Description: core.T(
			"A search box for your own website or app. It finds the right thing while people are still typing, also with typing mistakes. It has no page of its own: your app sends it the data and asks it. Never put the main key into a web page: use one there that can only search.",
			"Kendi siteniz ya da uygulamanız için bir arama kutusu. Daha yazarken doğru sonucu bulur, yazım hatası olsa bile. Kendine ait bir sayfası yoktur: veriyi ona uygulamanız gönderir ve ona sorar. Ana anahtarı asla bir web sayfasına koymayın, orada yalnızca arama yapabilen bir anahtar kullanın."),
		Fields: []Field{searchKey()},
		// Only small updates arrive under this name. The data fits one version only; with MEILI_UPGRADE_DB a later one
		// changes it at its first start.
		Image: "getmeili/meilisearch:v1.60", Port: 7700, HealthPath: "/health", StartTime: slowStart,
		Env: []core.EnvVar{
			secret("MEILI_MASTER_KEY", "{{key}}"), plain("MEILI_ENV", "production"), plain("MEILI_NO_ANALYTICS", "true"),
			plain("MEILI_DB_PATH", "/meili_data/data.ms"), plain("MEILI_UPGRADE_DB", "true"),
			plain("MEILI_MAX_INDEXING_MEMORY", "600Mb"), // by itself it goes by the memory of the whole machine
		},
		Volumes:    []core.Volume{volume("data", "/meili_data")},
		Connection: searchLines("7700", "MEILI_MASTER_KEY"),
	},
	{
		ID: "typesense", Name: "Typesense", Category: categoryApp, Icon: "search", Web: true, MemoryMB: 1024,
		Description: core.T(
			"A very fast search box for your own website or app, also with typing mistakes. It keeps everything that can be searched in memory, so give it two to three times the size of that data. It has no page of its own: your app sends it the data and asks it. Never put the main key into a web page: use one there that can only search.",
			"Kendi siteniz ya da uygulamanız için çok hızlı bir arama kutusu, yazım hatası olsa bile bulur. Aranabilen her şeyi bellekte tutar, bu yüzden ona o verinin iki üç katı kadar bellek verin. Kendine ait bir sayfası yoktur: veriyi ona uygulamanız gönderir ve ona sorar. Ana anahtarı asla bir web sayfasına koymayın, orada yalnızca arama yapabilen bir anahtar kullanın."),
		Fields: []Field{searchKey()},
		// After a start it reads everything into memory before it answers.
		Image: "typesense/typesense:30.2", Port: 8108, HealthPath: "/health", StartTime: slowStart,
		Env:        []core.EnvVar{secret("TYPESENSE_API_KEY", "{{key}}"), plain("TYPESENSE_DATA_DIR", "/data")},
		Volumes:    []core.Volume{volume("data", "/data")},
		Connection: searchLines("8108", "TYPESENSE_API_KEY"),
	},
	{
		ID: "linkding", Name: "linkding", Category: categoryApp, Icon: "note", Web: true, MemoryMB: 256,
		Description: core.T(
			"Keeps your bookmarks in one place, with tags and a quick search. If you add a domain later, type its address into the variable LD_CSRF_TRUSTED_ORIGINS, or you cannot sign in there.",
			"Yer imlerinizi etiketler ve hızlı bir aramayla tek yerde tutar. Alan adını sonradan eklerseniz adresini LD_CSRF_TRUSTED_ORIGINS değişkenine yazın, yoksa oradan giriş yapamazsınız."),
		Fields: []Field{address("http://localhost:9090", "LD_CSRF_TRUSTED_ORIGINS"), adminUser(), adminPassword()},
		Image:  "sissbruecker/linkding:latest-alpine", Port: 9090, HealthPath: "/health",
		Env: []core.EnvVar{
			plain("LD_CSRF_TRUSTED_ORIGINS", "{{address}}"), plain("LD_SUPERUSER_NAME", "{{adminUser}}"), secret("LD_SUPERUSER_PASSWORD", "{{adminPassword}}"),
		},
		Volumes:    []core.Volume{volume("data", "/etc/linkding/data")},
		Connection: signIn("LD_SUPERUSER_NAME", "LD_SUPERUSER_PASSWORD"),
	},
	{
		ID: "pocket-id", Name: "Pocket ID", Category: categoryApp, Icon: "lock", Web: true, MemoryMB: 128,
		Description: core.T(
			"One account for all your apps, without passwords: people sign in with a fingerprint, their face or a security key. It speaks OpenID Connect, so Gocker can use it too. It needs a domain with https. Open the page /setup right away, because its first visitor becomes the administrator.",
			"Bütün uygulamalarınız için şifresiz tek bir hesap: insanlar parmak izi, yüz ya da güvenlik anahtarıyla girer. OpenID Connect konuşur, bu yüzden Gocker da onu kullanabilir. https ile çalışan bir alan adı ister. /setup sayfasını hemen açın, çünkü oraya ilk giren kişi yönetici olur."),
		Fields: []Field{
			{Key: "address", Label: core.T("Web address", "Web adresi"), rule: urlRule,
				Help: core.T("The https address at which people will open it. The keys of all accounts belong to this address, so it must not change later.", "İnsanların onu açacağı https adresi. Bütün hesapların anahtarları bu adrese bağlıdır, bu yüzden sonradan değişmemelidir.")},
			secretKey(),
		},
		Image: "ghcr.io/pocket-id/pocket-id:v3", Port: 1411, HealthPath: "/healthz",
		Env: []core.EnvVar{
			plain("APP_URL", "{{address}}"), secret("ENCRYPTION_KEY", "{{secretKey}}"), plain("ANALYTICS_DISABLED", "true"),
			plain("TRUST_PROXY", strings.ReplaceAll(privateNets, " ", ",")),
		},
		Volumes:    []core.Volume{volume("data", "/app/data")},
		Connection: []Connection{line(core.T("Page for the first account", "İlk hesabın sayfası"), "/setup")},
	},
}
