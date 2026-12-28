---
title: Move from Kamal
short: From Kamal
description: Convert a server whose apps were deployed with Kamal 2 into a Gocker server with its roles, accessories, data, addresses and certificates. One click brings everything back.
---
Gocker can take over a server that Kamal 2 deploys to, with everything on it. It reads your apps from the containers on the server, so it needs neither your `deploy.yml` nor your secrets. Nothing old is deleted, and one click brings the old containers back.

## Convert the server

1. Shall Gocker build your next versions from your code? Then connect the repository under **Code** first. You can choose it only once, in step 4.
2. [Install Gocker](install.md) on the server. It leaves ports 80 and 443 alone while kamal-proxy uses them.
3. In the panel choose **New app → Bring them over → Convert this server** and press **Show my apps**.
4. Look at the list. What has a tick comes along, and Gocker says next to each app what will be different. Below the apps, choose where new versions come from.
5. Start. Gocker asks for your password first.

Everything is prepared while your sites stay online. Then the old containers stop, their data is copied and the new ones start, with the very images that ran before. At the end Gocker opens every address the way a visitor would.

With nine app containers, three accessories and 50 MB of data the sites were away for 12 seconds coming from Kamal 2.13.0. Workers stop first, while your sites are still up. More data takes longer, and so does an app that does not end when it is asked to: Gocker waits up to 30 seconds for it. The page shows how long it was.

## What comes along

| In Kamal | In Gocker |
|---|---|
| The `web` role | An app with the name of the service, its addresses, its port and its health check |
| Other roles, such as `job` | An app of their own without an address, with their command. A role with cron goes on starting its commands |
| Destinations, such as `staging` | Apps of their own, in an environment with that name |
| Accessories with PostgreSQL, MySQL, MariaDB, MongoDB, Redis, Valkey, KeyDB or Dragonfly | A database, with its data, version and passwords |
| Other accessories | An app with the same image and its data |
| `env`, clear and secret | Variables. The likely secret ones are hidden |
| `volumes`, `files` and `directories` | Storage and files, as copies |
| `path_prefix` | The same part of the name |
| Certificates, from Let's Encrypt or your own | The same certificates. For a name without one, Gocker gets a new one right after the switch |

Apps still reach an accessory by its name, such as `shop-db`. Variables that led to it through the address of the server lead to the name now, because the ports of databases are closed here.

## What does not come along

- **Other servers.** Only what runs on this machine is taken. Gocker cannot see from here whether an app also runs elsewhere, so look into your `deploy.yml`.
- **Accessories on another server.** They stay there and go on running. Your apps keep using them by the address in their variables, so convert only the server with the apps.
- **Storage that several roles share.** Each app gets a copy of its own, and none sees what another one writes from then on. When your web and job roles use one SQLite file or one upload folder together, leave the server as it is. Gocker names such storage in the list.
- **An accessory that backs up the storage of another one**, for example with restic. From then on it would only save its own old copy. Leave it out and use [Gocker's backups](backups.md). One that asks the database over the network goes on working.
- What a container keeps outside its storage. Kamal lost that with every new version, too.
- Folders of the machine itself, such as `/etc`, and the socket of Docker.
- Variables that Kamal itself sets, such as `KAMAL_VERSION`.
- Hooks, aliases and other settings that exist only in your `deploy.yml`.
- `canonical_host`. Set up a redirect under **Sites → Redirects**.
- Kamal 1. Run `kamal upgrade` with Kamal 2 first.
- A server where another program stands in front of kamal-proxy.

## How new versions come now

| Way | What to do |
|---|---|
| From your repository | When you chose it before the start, Gocker builds the `Dockerfile` in it. New code goes online by itself, or with [`gocker deploy shop`](command-line.md) |
| From an image | Build and push it, for example with `kamal build push`. Then write its name with the new version under **Settings → Image** of the app and publish |

Roles are apps of their own, so each of them gets the new version.

For a private registry, add its sign-in under **Settings → Private images** before the next version. The versions that run now need no registry.

> Do not run `kamal deploy` for this server any more. It starts the old web server and the old containers again. If a workflow does that, switch it off.

## Bring everything back

Press **Bring everything back**, and kamal-proxy and the old containers start again as they were. What was written since the switch, such as new orders or comments, stays in Gocker and does not go back.

## When you are sure

Wait a few days and make [a backup](backups.md). Then say that all is well, and Gocker shows the commands that delete the old containers and volumes. It never runs them itself. The folder `.kamal` and those of the accessories stay in the home folder of the user Kamal signs in as; delete them by hand.
