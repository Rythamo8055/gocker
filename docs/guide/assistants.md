---
title: Let Claude run it for you
short: Claude and assistants
description: Connect Claude or another assistant that speaks MCP to your panel, with a key that may only look, work, or have full control.
---
Give Claude, or another assistant that speaks the Model Context Protocol (MCP), a key of its own. Then say what you want, for example: "Which apps run on my Gocker?"

## Connect Claude Code

1. Open **Settings → Connect Claude** in the panel.
2. Choose what the assistant may do, and for which apps.
3. Press **Create key**. The panel shows a finished command. Paste it into a terminal and start `claude`.

The key is shown only once. Make one key per computer, so you can take back a single one.

## What it may do

| | |
|---|---|
| **Only look** | Lists, logs and numbers. It changes nothing. |
| **Work** | Publishes, restarts, sets variables and domains. What asks for your password stays closed. |
| **Full control** | Everything you may do yourself |

Start with **Only look**. A key can also end by itself after 30 days, 90 days or a year.

## Other assistants

For Cursor, VS Code and others, the same page shows the lines for their MCP settings.

Is your panel only reachable from your own computer? Then the command line can pass the questions on. [Sign in](command-line.md) first, then add it:

```sh
claude mcp add gocker -- gocker mcp
```

## Two shortcuts for assistants

- **Wait for a version.** After publishing, the assistant waits in one step until the version is online or failed, and gets the reason with it.
- **What is wrong with this app?** One answer holds the state, why the newest version failed, addresses with a problem, warnings, memory and the last output.

## One page about Gocker

```sh
mkdir -p ~/.claude/skills/gocker
gocker guide > ~/.claude/skills/gocker/SKILL.md
```

`gocker guide` prints one page for assistants: how to publish and go back, how `gocker.yaml` looks, what usually goes wrong, and what they must not do. The lines above give it to Claude Code. For other assistants, add it to the `AGENTS.md` of your project. It [lies in the repository](https://github.com/boracomet/gocker/blob/main/docs/assistant/SKILL.md) too.

> An assistant can make mistakes. Give it only the apps it needs, and look at **People and roles → Activity** to see what was done.

## Ask about a version that failed

When a version does not go live, its page has the button **Ask an assistant**. It puts the reason, the settings that matter and the end of the log into one text that you can paste into Claude, ChatGPT or any other assistant.

Gocker sends nothing by itself. It takes out the values you marked as secret and what looks like a password or a key, but it cannot know everything, so look through the text before you share it.
