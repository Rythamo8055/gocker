package catalog

import (
	"github.com/boracomet/gocker/internal/core"
	"github.com/boracomet/gocker/internal/lazyre"
)

// rule says what a typed value must look like, so a typing mistake shows up in the form and not as an
// app that does not start.
type rule struct {
	fits func(string) bool
	hint core.Text
}

var (
	nameRule = &rule{lazyre.New(`^[a-z][a-z0-9_]{0,31}$`).MatchString, core.T(
		"Use up to 32 small letters (a-z), digits or _, and start with a letter.",
		"En fazla 32 küçük harf (a-z), rakam ya da _ kullanın ve bir harfle başlayın.")}
	// The images of MySQL and MariaDB make "root" themselves. A second one ends their very first start halfway.
	sqlUserRule = &rule{func(s string) bool { return s != "root" && nameRule.fits(s) }, core.T(
		"Use up to 32 small letters (a-z), digits or _, and start with a letter. “root” already exists for the administrator, so choose another name.",
		"En fazla 32 küçük harf (a-z), rakam ya da _ kullanın ve bir harfle başlayın. “root” yönetici için zaten var, bu yüzden başka bir ad seçin.")}
	// These passwords become part of an address such as postgresql://user:password@host, where other
	// characters have a meaning of their own.
	passwordRule = &rule{lazyre.New(`^[A-Za-z0-9._~-]{12,128}$`).MatchString, core.T(
		"Use at least 12 letters (a-z), digits or the characters . _ ~ - or leave it empty and we make a strong one.",
		"En az 12 karakter kullanın: harf (a-z), rakam ya da . _ ~ - olabilir. Boş bırakırsanız güçlü bir şifre üretilir.")}
	longKeyRule = &rule{lazyre.New(`^[A-Za-z0-9._~-]{16,128}$`).MatchString, core.T(
		"Use at least 16 letters (a-z), digits or the characters . _ ~ - or leave it empty and we make a strong one.",
		"En az 16 karakter kullanın: harf (a-z), rakam ya da . _ ~ - olabilir. Boş bırakırsanız güçlü bir anahtar üretilir.")}
	hostRule = &rule{lazyre.New(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$`).MatchString, core.T(
		"Write only the name of the database app, for example mysql. You find it on that app's page.",
		"Yalnızca veritabanı uygulamasının adını yazın, örneğin mysql. Bu adı o uygulamanın sayfasında bulursunuz.")}
	urlRule = &rule{lazyre.New(`^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?/?$`).MatchString, core.T(
		"Write the address as you see it in the browser, for example https://app.example.com",
		"Adresi tarayıcıda gördüğünüz gibi yazın, örneğin https://uygulama.example.com")}
	emailRule = &rule{lazyre.New(`^[^\s@]+@[^\s@]+\.[^\s@]+$`).MatchString, core.T(
		"Write an e-mail address such as you@example.com",
		"siz@example.com gibi bir e-posta adresi yazın.")}
	bucketRule = &rule{lazyre.New(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`).MatchString, core.T(
		"Use 3 to 63 small letters (a-z), digits or -, and begin and end with a letter or a digit.",
		"3 ile 63 arasında küçük harf (a-z), rakam ya da - kullanın; harf ya da rakamla başlayıp bitirin.")}
	zoneRule = &rule{lazyre.New(`^[A-Za-z]+(/[A-Za-z0-9_+-]+){0,2}$`).MatchString, core.T(
		"Write a time zone such as Europe/Istanbul or UTC.",
		"Europe/Istanbul ya da UTC gibi bir saat dilimi yazın.")}
)

// made is a secret nobody has to think about.
func made(key string, label, help core.Text) Field {
	return Field{Key: key, Label: label, Help: help, Secret: true, Generated: true, rule: passwordRule}
}

func databaseName(def string) Field {
	return Field{Key: "database", Label: core.T("Database name", "Veritabanı adı"), Default: def, rule: nameRule,
		Help: core.T("The name of the first database. You can leave it as it is.", "İlk veritabanının adı. Olduğu gibi bırakabilirsiniz.")}
}

func databaseUser(def string) Field {
	return Field{Key: "user", Label: core.T("User name", "Kullanıcı adı"), Default: def, rule: nameRule,
		Help: core.T("Your apps sign in to the database with this name.", "Uygulamalarınız veritabanına bu adla bağlanır.")}
}

func sqlUser() Field {
	f := databaseUser("app")
	f.rule = sqlUserRule
	return f
}

func databasePassword() Field {
	return made("password", core.T("Password", "Şifre"),
		core.T("Leave it empty and we make a strong one. You find it on the app's page afterwards.", "Boş bırakın, güçlü bir şifre üretilir. Sonra uygulamanın sayfasında görebilirsiniz."))
}

func rootPassword() Field {
	return made("rootPassword", core.T("Administrator password", "Yönetici şifresi"),
		core.T("For the user “root”, who may do everything. Leave it empty and we make a strong one.", "Her şeyi yapabilen “root” kullanıcısı içindir. Boş bırakın, güçlü bir şifre üretilir."))
}

// address is the public address of an app that writes links to itself. def is what the app assumes on its own.
func address(def, variable string) Field {
	return Field{Key: "address", Label: core.T("Web address", "Web adresi"), Default: def, rule: urlRule,
		Help: core.Tf(
			"If you already have a domain for it, for example https://app.example.com. If you add one later, type its address into the variable %s.",
			"Bunun için bir alan adınız varsa yazın, örneğin https://uygulama.example.com. Sonradan eklerseniz adresini %s değişkenine yazın.", variable)}
}

// mainAddress is for an app that sends every visitor to the address it was told, so without one nobody gets in.
func mainAddress() Field {
	return Field{Key: "address", Label: core.T("Web address", "Web adresi"), rule: urlRule,
		Help: core.T("The address your visitors will use. All links lead there, so it has to be right. If it changes later, type the new one into the variable ADDRESS.", "Ziyaretçilerinizin kullanacağı adres. Tüm bağlantılar oraya gider, bu yüzden doğru olmalıdır. Sonradan değişirse yenisini ADDRESS değişkenine yazın.")}
}

func line(label core.Text, value string) Connection { return Connection{Label: label, Value: value} }

func hidden(label core.Text, value string) Connection {
	return Connection{Label: label, Value: value, Secret: true}
}

// connect lists what another app needs to use a database. The host is the app's name in the private network.
// The command gocker connect finds the first two lines by their English labels.
func connect(port, database, user, password, full string) []Connection {
	out := []Connection{line(core.T("Host", "Sunucu"), "{{slug}}"), line(core.T("Port number", "Port"), port)}
	if database != "" {
		out = append(out, line(core.T("Database", "Veritabanı"), database))
	}
	if user != "" {
		out = append(out, line(core.T("User", "Kullanıcı"), user))
	}
	return append(out, hidden(core.T("Password", "Şifre"), password), hidden(core.T("Full address", "Tam adres"), full))
}

// searchKey opens everything in a search engine.
func searchKey() Field {
	return Field{Key: "key", Label: core.T("Main key", "Ana anahtar"), Secret: true, Generated: true, rule: longKeyRule,
		Help: core.T("Your app signs in with it. Leave it empty and we make a strong one. You find it on the app's page afterwards.", "Uygulamanız bununla bağlanır. Boş bırakın, güçlü bir anahtar üretilir. Sonra uygulamanın sayfasında görebilirsiniz.")}
}

func searchLines(port, key string) []Connection {
	return []Connection{line(core.T("Address for your other apps", "Diğer uygulamalarınız için adres"), "http://{{slug}}:"+port), hidden(core.T("Main key", "Ana anahtar"), "{{env:"+key+"}}")}
}

// hexKey is for programs that take nothing but such a number.
func hexKey(key string, digits int, label core.Text) Field {
	fits := lazyre.New(`^[0-9a-f]+$`)
	return Field{Key: key, Label: label, Secret: true, Generated: true, hex: digits,
		Help: core.T("Leave it empty and we make one. You find it on the app's page afterwards.", "Boş bırakın, bir tane üretilir. Sonra uygulamanın sayfasında görebilirsiniz."),
		rule: &rule{func(s string) bool { return len(s) == digits && fits.MatchString(s) }, core.Tf(
			"Use exactly %d digits or small letters from a to f, or leave it empty and we make one.",
			"Tam %d rakam ya da a ile f arasında küçük harf kullanın. Boş bırakırsanız bir tane üretilir.", digits)}}
}
