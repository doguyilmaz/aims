---
title: What accounts share
weight: 6
aliases: ["/docs/sharing/"]
---

Each account (aims calls it a profile) has its own folder. The login in it is private; the rest links to the tool's normal folder, `~/.claude` or `~/.codex`, which aims calls the hub.

## Sharing modes

Choose per profile, when you create it or later in the [config file](../configuration):

| Mode | Shares | Keeps to itself | For |
| --- | --- | --- | --- |
| `all` (default) | history and settings | the login | one person with several subscriptions |
| `settings` | settings, skills, MCP servers | the login and conversation history | a client or employer whose conversations must stay apart |
| `none` | nothing | everything | a fully separate setup |

```bash
aims add claude client-x --share settings
aims login codex sandbox --share none
```

## Claude Code

| Shared | What it is | History |
| --- | --- | --- |
| `projects/` | conversations and auto memory, per project | yes |
| `file-history/`, `todos/`, `plans/`, `tasks/` | session state | yes |
| `history.jsonl` | your prompt history | yes |
| `agent-memory/` | what your subagents remember; a profile that shares only `settings` keeps its own | |
| `settings.json`, `keybindings.json`, `CLAUDE.md` | your settings and global instructions | |
| `commands/`, `agents/`, `skills/`, `output-styles/`, `hooks/`, `plugins/`, `rules/`, `workflows/`, `themes/` | your customizations | |

Private to each profile: `.credentials.json` (or the macOS keychain entry) and `.claude.json`, which holds the account, per-project trust and the MCP servers you added with `claude mcp add`. aims keeps the settings in it the same across your accounts: user MCP servers, and per project the trust, allowed tools, MCP servers, `.mcp.json` approvals and whether `CLAUDE.md` may import files from outside the project. Before each launch and each move to another account, what you added, changed or removed in one account reaches the others. When two accounts changed the same setting, the newer edit wins, and trust given in one account is never taken back by another. A `.claude.json` that was reset or made anew gets the settings back from the other accounts. aims takes Claude Code's own lock on the file and edits only these keys; the account fields are never read or copied. Log in to OAuth MCP servers (Atlassian, Figma, Slack) once per account: those tokens are kept with each login.

## Codex

| Shared | What it is | History |
| --- | --- | --- |
| `sessions/`, `archived_sessions/` | conversations | yes |
| `thread-writer-locks/` | prevents two processes from writing the same shared conversation | yes |
| `history.jsonl` | prompt history | yes |
| `memories/`, `state_*.sqlite`, `goals_*.sqlite` and similar | memory and session databases; aims also sets `CODEX_SQLITE_HOME` to the hub, so a database a new Codex adds is shared from its start | yes |
| `config.toml` | settings, MCP servers, profiles | |
| `AGENTS.md`, `prompts/`, `skills/`, `rules/`, `plugins/` | your instructions and customizations | |
| `.hook-trust/` | hooks you reviewed, so a moved session does not ask again | |

Each profile keeps its own `auth.json`, file-backed MCP OAuth store (`.credentials.json`), and encrypted `secrets/` directory. Codex can also use the OS keyring. Daemon processes and their control sockets are private to each profile.

## Work and personal accounts

By default a work and a personal account share everything above: conversations, settings, skills, MCP servers and project trust. `aims doctor --logins` points out such a pair. If your company's rules keep work data out of a personal account, give the work profile `"share": "settings"` (its own conversations, everything else shared) or `"none"` (nothing shared) in `~/.aims/config.json`; see [Changing the mode later](#changing-the-mode-later).

Shared MCP servers reach every account with their settings, so keep tokens out of them: `${NAME}` in Claude Code's `.claude.json`, `env_vars` or `bearer_token_env_var` in Codex's `config.toml`. `aims doctor --logins` names a server that has one written out.

## Keeping one entry private

To share everything except, say, Claude Code's `settings.json` for one account, list it under `exclude` in the config file:

```json
"work": { "exclude": ["settings.json"] }
```

The next launch replaces the link with a private copy.

## When a tool replaces a link

Tools often save a file by writing a new one and renaming it over the old, which turns aims' link into a plain file inside the profile. aims repairs that on every launch, before the tool starts:

- A file or folder that exists only in the profile moves to the hub, and the link comes back.
- Folders present in both are merged. Nothing is overwritten: when the same file differs, both copies are kept, the profile's with an `.aims-<profile>-<time>` suffix.
- For a plain file in both places, the newer one wins and the other is kept next to it as a backup.
- Prompt history files (`.jsonl`) are appended, not replaced; the original source is retained with an `.aims-<profile>-<time>` suffix. Equal independent files are also retained, so a writer opened just after the idle check cannot lose its reachable source inode.
- A database that may be open or has any SQLite recovery sidecar (`-wal`, `-shm`, `-journal`, even empty) is kept. Close the tool and recover/checkpoint it with SQLite before explicitly running `aims sync`. `--fix` never overrides this protection.
- If both the profile and hub already have a Codex database with the same name, both are kept. For an index or log, Codex reads the hub's (`CODEX_SQLITE_HOME`) and doctor names the profile's copy as unused; for one that holds data, the profile keeps using its own and doctor reports incomplete history sharing. A database this aims does not know changes nothing: Codex reads the hub's.
- An existing private `thread-writer-locks/` directory is never merged: replacing a lock file could bypass a live writer's lock. aims sets it aside, on its own, only once no process has a file in it open. See [private writer locks](../troubleshooting#private-writer-locks).

`aims doctor` leaves profile files and sharing links untouched. `aims doctor --fix` repairs missing links and explicit sharing-policy changes, and archives verified-unused index/log copies with their sidecars. Independent files and data databases stay. `aims sync` explicitly reconciles independent files and folders, keeping conflicting versions; it reports failure if anything still needs a decision.

## Changing the mode later

Edit `share` in the config file. On the next launch, entries the profile should no longer share are replaced: settings with a private copy, history and `agent-memory/` with an empty folder, so work conversations and what subagents noted from them never copy into another account's folder. What was there stays in the shared folder. Going back to `all` merges history folders, but existing databases and writer lock directories may require the steps above. Close the tools before changing sharing modes.

If detachment is incomplete, including when another aims process holds the repair lock, aims refuses to start that profile until its privacy policy is effective. Bridge launches and T3 exports check this too; they never repair files. Close affected tools, then run `aims doctor --fix`. An adopted login lives in the hub itself: it cannot keep an entry private from another profile that still shares that hub entry. Use a separate private profile or stop sharing the entry in its peers.

Adding an adopted login with `--existing` rejects restrictive sharing/exclusion options instead of silently dropping them. For an already adopted profile with a manually tightened policy, every peer must stop sharing the affected entries and complete detachment before new private work can start in the hub.

Automatic moves require shared history on both profiles. A profile using `settings` or `none`, excluding a history entry, or still holding a private data database or writer lock directory cannot move a conversation to another account or receive one from it. aims checks existing links before choosing another profile and again before stopping the current session for a move. Explicit database or memory home overrides must also resolve to the same storage for both profiles; shared transcripts alone cannot carry private goals or memory into another store. `aims doctor` reports such overrides without changing them.

Claude Code asks before it continues a conversation that belongs to another account ("This session belongs to another account"), because that account then reads the history. Sharing history already answers that, and the question would stop a move while you are away. So aims sets `CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1` for profiles that share conversations. To be asked again, set it to `0` in your environment or in the profile's `env`. A profile that keeps its conversations to itself is still asked.

## Runtime cost and disk use

Once links are in place, profiles access the same files. Normal synchronization checks the home directory's entries and link targets; it does not read database contents, walk conversation directories, copy history, or produce recurring backups. The move checks are also metadata-only and do not call a model or a provider API.

Repairs run when a tool starts or when you explicitly run `aims sync` or `aims doctor --fix`; there is no background migration loop. If a tool replaces a link, the next repair may need to move or merge that entry. On the same filesystem, file moves use rename without replacing an existing destination on Linux, macOS and Windows. Directory reconciliation preserves directory permissions and internal/external skill/plugin symlink targets, including Windows junctions. Read-only copies are populated before their final permissions are restored. The filesystem preflight happens before source links are removed; a source is never recursively deleted. Platforms that cannot guarantee a safe directory move leave it in place. Cross-filesystem moves are refused: an offline copy must be performed deliberately, because copying and then deleting a live source can lose writes. Settings replacements check filesystem compatibility before moving the hub file aside. If a replacement still fails, aims attempts to restore the original hub file without overwriting another file and reports any restoration error. Comparing duplicate files and appending prompt history stream data with bounded memory.

Backups are retained for actual conflicts, not on every launch. Existing independent databases remain untouched until a deliberate migration reconciles them; aims cannot safely discard one merely because the other looks newer. Do not change sharing or migrate history while the affected tools are running.

If an internal skill/plugin link would be redirected to a conflicting hub file after a merge, aims keeps the source tree for explicit reconciliation. Renaming a conflicting file must not silently make a plugin load another account's instructions or settings.
