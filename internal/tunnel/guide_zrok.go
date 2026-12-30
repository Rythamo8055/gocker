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
		Intro: core.T("zrok opens the panel without an open port or a domain. Private is best for most people: only your zrok account gets in. Public gives the panel an address that everybody can open.", "zrok opens the panel without an open port or a domain. Private is best for most people: only your zrok account gets in. Public gives the panel an address that everybody can open."),
	}
	if host == osFreeBSD {
		g.Steps = []Step{step(core.T("Choose another way", "Choose another way"),
			core.T("There is no zrok program for FreeBSD, the system Gocker runs on. Choose SSH, Tailscale or WireGuard above.", "There is no zrok program for FreeBSD, the system Gocker runs on. Choose SSH, Tailscale or WireGuard above."))}
		return g
	}
	g.Steps = []Step{
		step(core.T("Set up zrok on the server", "Set up zrok on the server"),
			core.T("The guide of zrok below shows it for every system: get an account, install zrok2 on the machine Gocker runs on and connect it to your account.", "The guide of zrok below shows it for every system: get an account, install zrok2 on the machine Gocker runs on and connect it to your account.")).at(zrokDocs + "get-started"),
		zrokKeepStep(host),
		s.zrokPrivateStep(host),
	}
	g.Steps = append(g.Steps, s.zrokDeviceSteps(os)...)
	g.Steps = append(g.Steps,
		step(core.T("Public: turn on two-step sign-in first", "Public: turn on two-step sign-in first"),
			core.T("Only for a public share: everybody can then see the sign-in page. Open Settings → My account and turn it on for everybody who uses the panel.", "Only for a public share: everybody can then see the sign-in page. Open Settings → My account and turn it on for everybody who uses the panel.")),
		s.zrokPublicStep(host),
		tellNameStep,
		step(core.T("If you want to undo this", "Geri almak isterseniz"),
			core.T("Run only the lines you need on the server. Take the public name out of the list in the panel too.", "Run only the lines you need on the server. Take the public name out of the list in the panel too."),
			cmd(host, "End the private share", "End the private share", "zrok2 delete share "+zrokShare),
			cmd(host, "End the public share", "End the public share", "zrok2 delete share public:"+zrokName),
			cmd(host, "Give the public name back", "Give the public name back", "zrok2 delete name "+zrokName),
			cmd(host, "Remove everything zrok shares from this machine", "Remove everything zrok shares from this machine", "zrok2 disable")))
	return g
}

func zrokKeepStep(host string) Step {
	keep := step(core.T("Keep zrok running", "Keep zrok running"),
		core.T("The agent of zrok keeps your shares open in the background. Without it a share ends when you close its window.", "The agent of zrok keeps your shares open in the background. Without it a share ends when you close its window.")).at(zrokDocs + "get-started/set-up-agent")
	if host == osLinux { // the agent belongs to the user there, and the pages of zrok leave this out
		keep.Commands = append(keep.Commands, cmd(host, "Keep it on when you sign out", "Keep it on when you sign out", `sudo loginctl enable-linger "$USER"`))
	}
	return keep
}

func (s *Service) zrokPrivateStep(host string) Step {
	return step(core.T("Private: share the panel", "Private: share the panel"),
		core.Tf("Choose a name of your own instead of %[1]s. Keep tcpTunnel: without it the panel refuses the visit.", "Choose a name of your own instead of %[1]s. Keep tcpTunnel: without it the panel refuses the visit.", zrokShare),
		cmd(host, "Make the share (once)", "Make the share (once)", "zrok2 create share --backend-mode tcpTunnel --share-token "+zrokShare),
		cmd(host, "Share the panel", "Share the panel", "zrok2 share private "+s.localAddr()+" --share-token "+zrokShare))
}

func (s *Service) zrokDeviceSteps(os string) []Step {
	page := map[string]string{osLinux: "linux", osMac: "macos", osWindows: "windows"}[os]
	if page == "" {
		return []Step{step(core.T("Private: not on this device", "Private: not on this device"),
			core.T("There is no zrok program for this device. Use the public share below, or choose WireGuard above.", "There is no zrok program for this device. Use the public share below, or choose WireGuard above."))}
	}
	other := "17878"
	if s.listenPort == other {
		other = "17879"
	}
	access := func(port string) string { return "zrok2 access private " + zrokShare + " --bind 127.0.0.1:" + port }
	busy := cmd(os, "", "", access(other))
	busy.Label = core.Tf("Only if port %s is already in use here", "Yalnızca %s portu burada zaten kullanılıyorsa", s.listenPort)
	return []Step{
		step(core.T("Private: set up zrok on your device", "Private: set up zrok on your device"),
			core.T("Install zrok2 on your device too, and connect it to the same account.", "Install zrok2 on your device too, and connect it to the same account.")).at(zrokDocs + "how-tos/install/" + page),
		step(core.T("Private: open the panel", "Private: open the panel"),
			core.Tf("Run this line with the name of your share, then open the address below. With the second line it is http://%[1]s:%[2]s", "Run this line with the name of your share, then open the address below. With the second line it is http://%[1]s:%[2]s", ownName, other),
			cmd(os, "Open the way to the panel", "Open the way to the panel", access(s.listenPort)), busy).at(s.localURL()),
	}
}

func (s *Service) zrokPublicStep(host string) Step {
	return step(core.T("Public: share the panel", "Public: share the panel"),
		core.Tf("Choose a name of your own instead of %[1]s. The second line shows the address, for example https://%[1]s.shares.zrok.io. It stays the same. On the first visit zrok shows a warning page of its own; go on from there.", "Choose a name of your own instead of %[1]s. The second line shows the address, for example https://%[1]s.shares.zrok.io. It stays the same. On the first visit zrok shows a warning page of its own; go on from there.", zrokName),
		cmd(host, "Reserve the name (once)", "Reserve the name (once)", "zrok2 create name "+zrokName),
		cmd(host, "Share the panel", "Share the panel", "zrok2 share public http://"+s.localAddr()+" --name-selection public:"+zrokName))
}
