---
title: Private access and people
short: Access and people
description: Keep the panel off the internet with a WireGuard tunnel, sign in with two steps, and give everybody only the apps they need.
---
After the installation the panel only answers on the machine itself. You decide who else gets in.

## Your phone and laptop, through a tunnel

Open **Private access** and choose **My devices, through a tunnel**. The guide prepares all settings for WireGuard, a free and well-tested program. You copy a few commands.

1. Install WireGuard on your phone or laptop.
2. Press **Add a device** and give it a name.
3. Scan the code with your phone, or download the file for your computer.

It is a split tunnel: only the way to the panel goes through it, and to your servers if you switch that on. The rest of your traffic goes its usual way.

![Private access: what a split tunnel is, and the devices that may use it](private-access.webp)

### Your servers through the same tunnel

Your devices can reach all your servers through this one tunnel. Nothing is installed on the servers and no port is opened to the internet. Open **Private access → My servers** and press **Switch on**, then choose which devices may do it.

Every server gets an address inside the tunnel and a door for SSH. The page shows the whole line to copy, for example `ssh -p 20022 root@10.77.5.226`. For a database or an admin page press **Open a door**. Inside the tunnel a port has 20000 added: 5432 becomes 25432.

A server you add later is there by itself. You change nothing on your devices.

Good to know:

- **A program without a password stays without one.** The program on the server sees your device as its own machine. If it asks nobody on its own machine for a password, everybody whose device may pass gets in. A web page that is open in your browser can also send something to such a program. Give it a password first.
- **It hangs on this machine.** The doors work as long as this machine and Gocker are running. Keep another way to SSH of your servers, for example the console of your provider.
- **Always type the port.** At these addresses it is this machine that answers. Without the port you would reach this machine and not the server.
- **A lost phone:** remove it under **My devices**. Its way to the servers ends at once. Then follow the shown steps, so that the tunnel forgets it too.
- **Somebody leaves:** remove their devices under **My devices** too. A device belongs to no account, so it can still use the doors after the account is gone.
- Large copies share the one SSH connection that Gocker has to a server, also with the visitors of the apps there. They can become slower meanwhile.
- It is for connections of the kind TCP: SSH, databases, web pages. There is room for 29 servers and 100 doors, and one device can have 48 connections open at once.
- The network of the tunnel has to be /25 or larger. The one Gocker suggests is.

Did you add your devices before this existed? The page then names them and shows the one line to change in the WireGuard app. The tunnel itself needs one restart, and the page shows the commands for it.

### A tunnel of its own for a server

The doors work only while the panel's machine is on. If you want to reach a server in any case, give it a tunnel of its own: open **Private access → My servers** and press **Give it a tunnel of its own** beside the server. You choose this for each server, and its doors stay.

1. Check the address and the port, and press **Set it up there**. If the panel is an administrator on that server, it does the rest. Otherwise it shows one line for you to run there.
2. If your provider has a firewall on its own web page, open the shown UDP port there.
3. Press **New code** beside each of your devices, scan the code and delete the old tunnel on the device. It is still one tunnel with one switch.

The page then shows a second address, for example `ssh root@10.77.5.194`.

- **What it reaches:** SSH and every program that listens on all addresses of the server. A program that listens only on the server itself, and your apps, stay reachable through the doors.
- **Only Linux**, with systemd or OpenRC. Gocker opens the port in ufw and firewalld. If you use another firewall there, open it yourself.
- **Removing a device:** where the panel is an administrator, the server forgets it by itself. Elsewhere the page says that the server still knows it, and shows the line to run.
- **A server that somebody took over** can send data to your devices through its own tunnel. Through the doors it cannot. That is why the doors are the better way for most people.
- After a change of the address or port of that server your devices need a new code.
- Take the tunnel away with **End its own tunnel** before you remove the server from the panel. If the panel cannot do it there, it shows one line. Keep that line until somebody ran it on the server: until then your devices still get in, also those you remove later.

**New code** also helps when a code got into the wrong hands: the device gets a new key and a new address. Follow the shown steps, so that the tunnel forgets the old one.

### Other ways in

- **Only this machine:** the safest. From elsewhere you connect over SSH.
- **The whole internet:** with a domain, https and two-step sign-in. A tunnel to your own devices is safer and just as easy to use.
- **Tailscale, SSH or zrok:** the steps are under **Private access → Other ways**.

### Through a Cloudflare tunnel

Is your domain at Cloudflare? Then the panel can have a name such as `panel.example.com` with https, and no port has to be open.

1. Connect the account under **Settings → Domains**.
2. Turn on two-step sign-in under **Settings → My account**.
3. Open **Private access → Who can open it** and choose **The whole internet**. Type the name, tick **Through my Cloudflare tunnel** and save.

Gocker makes the DNS record and keeps the tunnel open. The name has to be directly under your domain, because the free certificate of Cloudflare covers no deeper ones.

**Do you run `cloudflared` yourself?** That works too. Lead a published application to `http://127.0.0.1:7878`. Then add its name under **Private access → Who can open it → Names the panel answers to**. Without that the panel says that it does not answer to this address. Turn on two-step sign-in before you do it: Gocker sees all visitors of your `cloudflared` as this machine and cannot insist on it. **Private access → Other ways** shows every step.

Good to know:

- Everybody on the internet can see the sign-in page. To let only certain people get that far, add a self-hosted application for the same name at Cloudflare, under **Zero Trust → Access controls**. GitHub can then no longer tell Gocker about new commits; Gocker looks for them by itself.
- Cloudflare can read what passes through, as with every site behind it.
- If the tunnel does not open, you still get in on the machine itself or over SSH.

### Through zrok

[zrok](https://zrok.io) is open source and needs neither an open port nor a domain. You need a free account there. **Private access → Other ways** shows every step; how to install it on your system stands in [the guide of zrok](https://docs.zrok.io/docs/get-started).

- **Private share, best for most people:** only your zrok account reaches the panel. Your device needs the program `zrok2`, for Linux, macOS or Windows.
- **Public share:** a fixed address such as `https://my-panel-web.shares.zrok.io` that works in every browser, also on a phone. Everybody can then see the sign-in page, so turn on two-step sign-in first. Gocker sees all visitors as this machine and cannot insist on it.

Good to know:

- **Let somebody else in:** for a share that already exists, run `zrok2 modify share <your share name> --add-access-grant <their e-mail>`. To add the grant when you make the share, put `--access-grant <their e-mail>` on the `zrok2 create share` line.
- **Your own zrok server:** run `zrok2 config set apiEndpoint` with its address before you connect.
- Whoever runs the zrok service can read what passes through a public share.

## Two-step sign-in

Turn it on under **Settings → My account**, with a passkey or an authenticator app. A passkey is your fingerprint, your face, the PIN of your device or a security key. Give each one a name, for example iCloud or Work phone, so that you can tell them apart; you can change it later. Keep the recovery codes in a safe place.

With a passkey you can then sign in without typing your e-mail address or password: choose **Sign in with a passkey**. It works at the address of the panel where you added it, and only on https or on localhost. Before important steps Gocker still asks for the password. On the same page you can have the password asked for every time, and that is also how a fingerprint works that you added before version 0.5. After you choose a new password, turn it on again there: Gocker does this in case somebody else added a fingerprint.

Did somebody lose their phone? Run this on the machine:

```sh
sudo gocker disable-2fa name@example.com
```

## Sign in with the company account

Under **Settings → Panel** an owner connects Google, Microsoft Entra ID, Keycloak, Authentik or another provider that speaks OpenID Connect. Register Gocker there as a web application first; the page shows the address to return to.

**With Google it is easiest.** Open **Extensions → Sign in with Google**. The page leads you through the steps at Google, gives you the address to copy and asks for the two values you get there. Then connect your own account. Google leads back only to a name with https, or to `localhost`, so open the panel that way first.

You decide who gets in:

- people you invited, always. They can press the button right away and get the role of the invitation; only somebody invited as an owner opens the invitation and chooses a password first,
- everybody with an address of your company, such as `example.com`. Their account opens at the first sign-in, with the role you choose,
- everybody in a group. The group also decides the role, again at every sign-in.

You can also switch passwords off, so that this is the only way in. Owners keep theirs, so nobody is locked out when the provider does not answer. The provider can never make, change or close an owner.

**With Microsoft Entra ID**, add the optional claim `email` to the ID token, and turn on “Everybody's e-mail address there is right” if only your company gives out the accounts. Groups need the groups claim, and you write their object IDs.

**When somebody leaves**, close their account at the provider. They cannot sign in again, and a session that is still open here ends after 12 hours at the latest. Their keys for programs go on until you turn the account off under **People and roles**. If your provider can set up accounts by itself (SCIM), choose **Connect the directory**: then the account here closes at once, with all its keys. The provider has to be able to reach your panel for that. To keep somebody out who still works there, turn the account off instead of deleting it: a deleted one opens again at the next sign-in if you welcome their domain or group.

**Where everybody can have an account**, such as GitLab.com, people keep their account and its address after they leave you. There you cannot let in a whole domain, only invite people one by one or use a group. Google is different for the accounts your company gives out: those count, private ones with the same address do not.

Your apps can ask for the same account, see [Domains](domains.md#decide-who-can-open-an-app).

## People and roles

Under **People and roles** you invite people and decide what each of them sees. For every repository, app and project a role says one of these: **Cannot see**, **Can see**, **Can use** or **Can change**.

An agency that looks after one website gets a role for exactly that. It does not even see that your other apps exist.

![The role "Web agency": it can use one repository and change one app, and cannot see the others](roles.webp)

Invitations work once, for seven days. **Activity** shows who did what, and gives it out as a file for a period you choose.

## Keys for programs

Under **Settings → Devices and keys** you make API keys, for example for [the command line](command-line.md). A key can be limited to a few apps, and to looking, publishing or changing.

## Keep in mind

- Apps on one panel share a private network, unless their project [is kept apart](first-app.md#keep-a-project-apart). That separates networks and nothing more: containers of one machine share its kernel, and apps without a container are not kept apart. Do not run apps of people you do not trust on the same machine.
- Whoever may run apps directly on the machine, without a container, has the same power there as Gocker itself. Only owners and administrators can, unless you allow a role to.
