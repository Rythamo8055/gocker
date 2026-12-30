---
title: Messages when something breaks
short: Messages
description: Hear by mail, chat, phone or on-call service when an app stops, a backup fails or a site is down, and read the last messages in the panel.
---
Gocker tells you when an app stops, a backup fails, a site is down, a certificate cannot be renewed, a newer image is there for an app and more. First choose where it shall tell you.

## Where messages go

Open **Mail and alerts**, then the tab **Alerts**, and press **Add**.

| Kind | What you need |
|---|---|
| E-mail | A mail account under the tab **Mail account** |
| Slack, Discord, Mattermost, Microsoft Teams | The address of a webhook that you make there |
| Telegram | A bot from @BotFather and the number of the chat |
| ntfy | The address with the topic at the end, like `https://ntfy.sh/my-topic`. Whoever knows a topic on ntfy.sh can read it, so choose a name nobody guesses |
| Gotify, Pushover | The key of an application you make there |
| PagerDuty | The integration key of a service, kind "Events API V2" |
| Webhook | Any address of yours. It gets the message as [JSON with a signature](https://github.com/boracomet/gocker/blob/main/docs/API.md) |

You choose for each one what it hears about. Press **Test** to see whether it arrives.

PagerDuty only gets problems. When a site, a server or a warning is fine again, Gocker closes the incident there by itself.

## The week in short

Choose **Every Monday morning: the week in short** for a place, and it gets one message at eight o'clock by the clock of the machine: which new versions went live, what went wrong, which apps have a newer image waiting, and how full the disk is. When the disk has been growing steadily, the message also says in about how many days it will be full. That is an estimate from the last four weeks.

## When the line is down

A message that cannot be delivered is tried again for a day, with longer and longer pauses, also after a restart. When something new happens, or you test or change the channel, Gocker tries at once. When it arrives late, it says when it happened.

The tab **Last messages** keeps the newest 500 messages. You can read there what happened, also when no place was chosen or a place did not take a message. A mail counts as delivered once it waits to be sent; the tab **Sent mail** shows whether it really left.

## A service in your own network

Gocker only sends to addresses on the open internet. For ntfy, Gotify, Mattermost or a webhook at home, an owner can turn on **This service is in my own network** for that one place. It then also works without https inside the network. Addresses where clouds keep the keys of a machine stay closed in any case.

## Warnings about the machine

Under **Resources**, at **Warn me when**, you choose limits: for example when the disk is 90 percent full for ten minutes, or an app needs too much memory. You get one message when it begins and one when it is over.

Choose **Text in the output** to hear of a word an app writes, such as `panic` or `out of memory`. Capital letters do not matter. You get one message, and the next one only after the text has stayed away for the time you chose. The message names the word, not the whole line, because lines can hold details of your visitors.

Is the memory limit of an app right? Once an app in a container has run for three days, its **Settings** show the most it needed in the last 14 days, and a button for a limit that fits. Nothing changes until you press it, and the new limit counts from the next version on.

## Is my site up?

Under **Sites** Gocker opens an address regularly, every minute if you like. You hear when it does not answer several times in a row, when it works again, and before its certificate ends.

> A panel whose machine is off cannot tell you so. Under **Sites**, at **When the panel itself goes down**, enter the address a monitoring service gives you. Gocker opens it every 5 minutes, and that service speaks up when the sign stays away.

## Did the job run?

A nightly backup or an import that breaks says nothing, and often nobody notices for weeks. Under **Sites**, at **Jobs that report in**, press **Add a job**, and choose how often it runs and how late it may be. You get a secret address. Let the job call it at the end:

```sh
your-command && curl -fsS -m 10 "https://panel.example.com/hooks/sign/…"
```

When the call stays away, you get a message, and another one when it comes again. The job can also say at once that it went wrong: call the same address with `/fail` at the end. Before the first call Gocker expects nothing.

This works for jobs on any machine that can open the panel. If you have two machines with Gocker, each can watch the other: enter the address of the job as the sign of life of the other panel, and choose 5 minutes.

> When the panel itself was off, it may have missed a call. It then waits once more for the time a call may be late, and the message says that there is this doubt.

## A status page for your visitors

Under **Sites**, at **Public status page**, press **Set up**. Type a name of its own such as `status.example.com`, choose which checks the page shows and what each is called there. Then create the DNS record for the name, as for the domain of an app. Gocker gets the certificate by itself.

Everybody can open the page. It shows for every check you chose whether it works now, how many looks of the last 90 days worked, and the outages. You can also write a message on top, for example when it will work again. Visitors never see addresses, error messages or checks you did not choose.

After an update from an older Gocker the page begins with what is still known, at most 30 days, and grows from there.

> The page comes from the same machine as Gocker. When that machine is off, the page is gone too. It does not work through a permanent tunnel, so ports 80 and 443 have to be open to the internet.

## New versions of Gocker

Gocker installs new versions by itself unless you turn that off under **Settings, Panel**. You hear how it went. It waits while somebody uses a terminal, a temporary address is open or a backup runs. If a new version cannot be installed for more than a day, you get a message with the reason.
