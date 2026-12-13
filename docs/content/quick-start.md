---
title: Quick start
weight: 3
aliases: ["/docs/quick-start/"]
---

Install [aims](../installation) and Claude Code or Codex. If you already use one account, keep it signed in.

## 1. Run the setup

```sh
aims init
```

1. Name the existing login, then add the second account. Use names you can recognize, such as `personal` and `work`.
2. Choose which account to try first. To resume a conversation across accounts, allow [shared history](../sharing). Choose separate histories if work and personal conversations must stay apart.
3. Enable shell integration if you want to use plain `claude` or `codex`. Otherwise, run `aims claude` or `aims codex`.
4. To let your tools check and switch accounts, select the [skill and MCP server](../ai-integration). Skip this option for a client that already uses the [aims plugin](../ai-integration#optional-plugins).

The first profile keeps its existing folder. Each new profile gets its own folder. If the browser selects the wrong login, use a private window for the second account. Avoid `/logout` in Claude Code because it ends that profile’s login.

For unattended setup, run `aims init --yes --current personal --second work --share all`. Sign in to each account later.

## 2. Check the result

```bash
aims status
```

```text
Claude Code
  ● personal  pro   ready
    work      max   ready

Codex
  ● personal  plus  ready
    work            not logged in
  a session at its limit has nowhere to move

Next
  → codex/work is not logged in  aims login codex work

Every limit and when it resets: aims usage
```

`●` marks the account sessions start on. The line under a tool says what a session does while an account is out. **Next** lists what is still missing, each with the command that does it; when it is empty, aims is fully set up. `aims usage` shows every limit with its reset time.

## 3. Use it

Start sessions the way you always do: `claude` and `codex`. With the shell integration, they go through aims in new terminals; without it, type `aims claude` and `aims codex`.

Each session says, as it starts, what aims will do with it:

```text
› claude: personal (auto → work)
```

and Claude Code's status line keeps saying it while the session runs:

```text
personal ▰▱▱▱▱  12% · 7d 31% · auto → work
```

| Start a session with | It starts on | At a limit | Status line |
| --- | --- | --- | --- |
| `claude`, `aims claude` | your first account | moves to the next one, and back once the first works again | `auto → work` |
| `aims claude@work` | work | stays on work | `pinned` |
| `claude` without the shell integration | whatever `~/.claude` is logged in as | stays | `not via aims` |

`aims` alone shows your accounts, the sessions open now (and which of them will not move), and what is left to set up. `aims order` changes which account comes first, in this project or, with `--global`, everywhere.

## 4. When an account hits its limit

Usually you do nothing. A session aims watches moves by itself: aims restarts it on the next usable account, continues the same conversation, and moves it back once the first account works again. When every account is limited, it waits for the first reset and goes on. New sessions skip the limited account too.

A pinned session (`aims claude@work`) or one started without aims keeps its account. To move its conversation, end the session and run:

```bash
aims failover claude --resume
```

This marks the account you were using as limited until its reset time and continues your last conversation, with all its context, on the next account. New sessions use that one until the limit resets, then go back to your active account on their own. [Limits and failover](../failover) explains what aims does on its own.

## Setting it up again

Run `aims init` again and pick **Go through setup again**. Accounts and logins stay. aims checks every login (not logged in, two profiles on one account, out of date details) and offers to log in again, asks which account comes first, then what it connects, and ends with how it works.

## Adding more accounts

Run `aims init` again and pick **Add an account**, or:

```bash
aims login claude client-x          # creates the profile and logs it in
aims login codex client-x -- --device-auth
```

Profile names are yours to choose: letters, digits, `.`, `_` and `-`.
