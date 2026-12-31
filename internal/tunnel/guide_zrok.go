package tunnel

import "github.com/boracomet/gocker/internal/core"

// What people replace with names of their own: both have to be free in the whole zrok service.
const (
	zrokShare = "my-panel"     // the private share
	zrokName  = "my-panel-web" // the public name
)

// Installing zrok is left to its own pages, which cover every system. Commands copied from there would be out of date
// with the next version of zrok.
const zrokDocs = "https://docs.zrok.io/docs/"

// zrokGuide has two ways in one list, the private one first. Written for zrok 2, whose program is called zrok2.
func (s *Service) zrokGuide(host, os string) guide {
	g := guide{
		Title: core.T("Use zrok", "zrok kullanın"),
		Intro: core.T("zrok opens the panel without an open port or a domain. Private is best for most people: only your zrok account gets in. Public gives the panel an address that everybody can open.", "zrok paneli açık port ve alan adı olmadan açar. Çoğu kişi için en iyisi özel paylaşımdır: yalnızca sizin zrok hesabınız girebilir. Herkese açık paylaşım ise panele herkesin açabileceği bir adres verir."),
	}
	if host == osFreeBSD {
		g.Steps = []Step{step(core.T("Choose another way", "Başka bir yol seçin"),
			core.T("There is no zrok program for FreeBSD, the system Gocker runs on. Choose SSH, Tailscale or WireGuard above.", "Gocker'ın çalıştığı sistem olan FreeBSD için zrok programı yok. Yukarıdan SSH, Tailscale ya da WireGuard seçin."))}
		return g
	}
	g.Steps = []Step{
		step(core.T("Set up zrok on the server", "Sunucuda zrok'u kurun"),
			core.T("The guide of zrok below shows it for every system: get an account, install zrok2 on the machine Gocker runs on and connect it to your account.", "Aşağıdaki zrok kılavuzu bunu her sistem için gösterir: hesap açın, Gocker'ın çalıştığı makineye zrok2'yi kurun ve hesabınıza bağlayın.")).at(zrokDocs + "get-started"),
		zrokKeepStep(host),
		s.zrokPrivateStep(host),
	}
	g.Steps = append(g.Steps, s.zrokDeviceSteps(os)...)
	g.Steps = append(g.Steps,
		step(core.T("Public: turn on two-step sign-in first", "Herkese açık: önce iki adımlı girişi açın"),
			core.T("Only for a public share: everybody can then see the sign-in page. Open Settings → My account and turn it on for everybody who uses the panel.", "Yalnızca herkese açık paylaşım için: giriş sayfasını o zaman herkes görebilir. Ayarlar → Hesabım bölümünü açın ve paneli kullanan herkes için etkinleştirin.")),
		s.zrokPublicStep(host),
		tellNameStep,
		step(core.T("If you want to undo this", "Geri almak isterseniz"),
			core.T("Run only the lines you need on the server. Take the public name out of the list in the panel too.", "Sunucuda yalnızca size gereken satırları çalıştırın. Herkese açık adı paneldeki listeden de çıkarın."),
			cmd(host, "End the private share", "Özel paylaşımı bitir", "zrok2 delete share "+zrokShare),
			cmd(host, "End the public share", "Herkese açık paylaşımı bitir", "zrok2 delete share public:"+zrokName),
			cmd(host, "Give the public name back", "Herkese açık adı geri ver", "zrok2 delete name "+zrokName),
			cmd(host, "Remove everything zrok shares from this machine", "zrok'un bu makineden paylaştığı her şeyi kaldır", "zrok2 disable")))
	return g
}

func zrokKeepStep(host string) Step {
	keep := step(core.T("Keep zrok running", "zrok çalışır kalsın"),
		core.T("The agent of zrok keeps your shares open in the background. Without it a share ends when you close its window.", "zrok'un aracısı paylaşımlarınızı arka planda açık tutar. O olmadan paylaşım, penceresini kapattığınızda biter.")).at(zrokDocs + "get-started/set-up-agent")
	if host == osLinux { // the agent belongs to the user there, and the pages of zrok leave this out
		keep.Commands = append(keep.Commands, cmd(host, "Keep it on when you sign out", "Oturumu kapatınca da çalışsın", `sudo loginctl enable-linger "$USER"`))
	}
	return keep
}

func (s *Service) zrokPrivateStep(host string) Step {
	return step(core.T("Private: share the panel", "Özel: paneli paylaşın"),
		core.Tf("Choose a name of your own instead of %[1]s. Keep tcpTunnel: without it the panel refuses the visit.", "%[1]s yerine kendi seçtiğiniz bir ad yazın. tcpTunnel kalsın: o olmadan panel ziyareti reddeder.", zrokShare),
		cmd(host, "Make the share (once)", "Paylaşımı oluştur (bir kez)", "zrok2 create share --backend-mode tcpTunnel --share-token "+zrokShare),
		cmd(host, "Share the panel", "Paneli paylaş", "zrok2 share private "+s.localAddr()+" --share-token "+zrokShare))
}

func (s *Service) zrokDeviceSteps(os string) []Step {
	page := map[string]string{osLinux: "linux", osMac: "macos", osWindows: "windows"}[os]
	if page == "" {
		return []Step{step(core.T("Private: not on this device", "Özel: bu cihazda olmaz"),
			core.T("There is no zrok program for this device. Use the public share below, or choose WireGuard above.", "Bu cihaz için zrok programı yok. Aşağıdaki herkese açık paylaşımı kullanın ya da yukarıdan WireGuard seçin."))}
	}
	other := "17878"
	if s.listenPort == other {
		other = "17879"
	}
	access := func(port string) string { return "zrok2 access private " + zrokShare + " --bind 127.0.0.1:" + port }
	busy := cmd(os, "", "", access(other))
	busy.Label = core.Tf("Only if port %s is already in use here", "Yalnızca %s portu burada zaten kullanılıyorsa", s.listenPort)
	return []Step{
		step(core.T("Private: set up zrok on your device", "Özel: cihazınızda zrok'u kurun"),
			core.T("Install zrok2 on your device too, and connect it to the same account.", "zrok2'yi cihazınıza da kurun ve aynı hesaba bağlayın.")).at(zrokDocs + "how-tos/install/" + page),
		step(core.T("Private: open the panel", "Özel: paneli açın"),
			core.Tf("Run this line with the name of your share, then open the address below. With the second line it is http://%[1]s:%[2]s", "Bu satırı kendi paylaşımınızın adıyla çalıştırın, sonra aşağıdaki adresi açın. İkinci satırla adres http://%[1]s:%[2]s olur", ownName, other),
			cmd(os, "Open the way to the panel", "Panele giden yolu aç", access(s.listenPort)), busy).at(s.localURL()),
	}
}

func (s *Service) zrokPublicStep(host string) Step {
	return step(core.T("Public: share the panel", "Herkese açık: paneli paylaşın"),
		core.Tf("Choose a name of your own instead of %[1]s. The second line shows the address, for example https://%[1]s.shares.zrok.io. It stays the same. On the first visit zrok shows a warning page of its own; go on from there.", "%[1]s yerine kendi seçtiğiniz bir ad yazın. İkinci satır adresi gösterir, örneğin https://%[1]s.shares.zrok.io. Adres hep aynı kalır. İlk ziyarette zrok kendi uyarı sayfasını gösterir; oradan devam edin.", zrokName),
		cmd(host, "Reserve the name (once)", "Adı ayır (bir kez)", "zrok2 create name "+zrokName),
		cmd(host, "Share the panel", "Paneli paylaş", "zrok2 share public http://"+s.localAddr()+" --name-selection public:"+zrokName))
}
