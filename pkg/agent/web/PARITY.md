# TUI parity

Status of every TUI feature in the web UI. "done" does not mean tried in a
browser against a real provider; see the notes.

## Sessions

| TUI feature | Status | Notes |
| --- | --- | --- |
| New session (`/new`): name, workspace, project choice/new project, model | done | The box on `/` (Alt+N); the session is created with its first message. An empty name becomes the first line of the message; the TUI form requires one. |
| Sessions screen: list with agent tree, search | done | Home `/` (Alt+O): up to four slips "on the desk", then a ledger grouped by project and date, agents folded under their caller; Ctrl/⌘+K. |
| Open / resume a session (`--session`) | done | `infaiw ui --session`. |
| Close session (`c`) | done | The session's ⋯ menu and Alt+W; also in a row's ⋯ menu and `/close`. This tab does not reload what it closed. |
| Delete session (`d d`) | done | Confirmed with a dialog. |
| Rename session (`/rename`) | done | |
| Project rename | done | The ⋯ menu of a project group on `/`. |
| Parent / sidecar navigation, live child status | done | Links; child agents are read-only. Not exercised with a running sidecar. |
| `/quit`, Ctrl+C | not applicable | Close the window; `/close` releases the session. |

## Conversation

The session page is a notebook: each request is a numbered heading, runs of tool
calls fold into margin notes (inline below 1300px), and a call opens in a side
drawer. The outline, tasks and agents sit on the left; below 1100px tasks and
agents move above the message box and the outline is hidden. Redesign checked in
headless Chrome against a fake API, not against a real provider.

| TUI feature | Status | Notes |
| --- | --- | --- |
| Streaming answer, reasoning, tool calls and results, markdown | done | Model HTML is shown as text. |
| Edit / write diffs, bash script view | done | Plain red/green, no word diff or syntax highlighting. |
| Queued prompts during a turn | done | |
| Cancel turn (Esc Esc, 10 s) | done | Also a Stop button in the session bar while a turn runs. |
| Tool approval: approve, deny, deny with reason, hold, countdown | done | y / n / r / h. |
| Expand approval detail (Ctrl+G) | done | Always shown, scrollable. |
| Learning cards: learn / guidance / countdown | done | Stop the countdown with h. Not exercised in a browser. |
| MCP elicitation form | done | |
| Memory recall under a prompt | done | Not exercised in a browser. |
| Session task checklist | done | |
| Skill loads, project brief and learning job notes, eval results | done | Not exercised in a browser. |
| Generated images (artifacts) and save | done | Downloads through the browser; the TUI writes into the workspace. Not exercised in a browser. |
| HTML report (`/report`) | done | Downloaded, not written into the workspace. |
| Compaction (`/compact`) and automatic compaction | done | The summary is appended; the TUI also drops the earlier rows until the next open. |
| Timeline branching (`/timeline`) with search and tree | done | Search filters rows instead of n/N stepping. Also drawn as a line map (`/sessions/<id>/map`, Alt+L) with "Branch from here". |
| Session stats page (Ctrl+D) | done | Alt+S or the ⋯ menu; Ctrl+D is the browser's bookmark key. No per-category token bars. |
| Status line: model, folder, thinking, context, policy | done | Folder in the session bar; model, thinking, policy and context as chips under the message box. |
| MCP server unavailable notice | done | |

The line map reads the stored timeline and does not load a closed session. It
links a sidecar to its child session only from a delegation result or a signed
answer. "Read in notebook" works for the current line after the last compaction.

## Composer

| TUI feature | Status | Notes |
| --- | --- | --- |
| Slash command menu | done | Also a Ctrl/⌘+K palette. |
| `/skill:name` references | done | |
| MCP prompts `/server:prompt key=value`, argument form | done | |
| MCP resource picker (`#`) | done | |
| `@` file picker and `@path` → `[file:path]` | **missing** | The TUI reads the workspace from its own disk. The server has no route that lists or checks files, so this needs a server change. `@path` is sent as typed; `[file:path]` can be typed by hand. |
| Image paste (Ctrl+V), clear (Ctrl+U), limits, modality check | done | Also drag-and-drop and a file button. PNG/JPEG. |
| External editor (Ctrl+X) | not applicable | A browser cannot start `$EDITOR`. |
| Drag to copy, mouse scroll, themes of the terminal | not applicable | Native to the browser; the web theme is fixed. |
| PageUp/Down, Ctrl+↑/↓ scrolling | done | |

## Settings

| TUI feature | Status | Notes |
| --- | --- | --- |
| Model switch (`/model`, Ctrl+M) | done | Alt+M. |
| Thinking level (Ctrl+T) | done | Alt+T; Ctrl+T is the browser's new tab. |
| Tool policy switch (Shift+Tab) | done | In the message box, and a selector. |
| Persona prompt on first run | done | A banner linking to `/persona`, not a blocking page. |
| `/help` | done | `/help` page. |

## CLI subcommands (`cmd/agent`)

| Command | Status | Notes |
| --- | --- | --- |
| `provider list` | done | `/providers`. |
| `provider login` (API key, OAuth, Claude CLI, custom help) | done | Only the API-key path was run, with a dummy key. |
| `provider logout` | done | Confirmed. |
| `mcp list`, `add`, `edit`, `remove` | done | Arguments are one per line. Stored env/headers are removed with a checkbox. |
| `mcp add` probe | done | Also a Probe button. |
| `mcp refresh` (OAuth login) | done | Not exercised: no OAuth server in the test. |
| `hitl_policy list`, `add`, `remove` | done | `/policies`. |
| `browser status` | done | `/browser`: connected extensions and session tabs. |
| `browser status`: extension folder and Chrome profile check | **missing** | Read from the CLI machine's disk; no server route. |
| `server`, `ui` | not applicable | They start the server and this UI. |
