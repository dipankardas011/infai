# infaiw web UI

A browser client of the `infaiw server` HTTP API, built with Vite, React and
TypeScript. Like the TUI it is a separate process: the server is the API alone. The build output in `dist/` is embedded in the binary but not committed:
run `make web-build` before `go build ./cmd/agent`, or the binary has no UI.

## Run

```bash
infaiw server     # the API, on localhost:7000
infaiw ui         # from the project folder; serves the UI on 127.0.0.1:7001
```

`infaiw ui` serves the page and relays its `/v1` calls to the server until
Ctrl+C; closing the window does not stop it. `--host` and `--port` name the
server, `--ui-port` the local port, `--session <uuid>` opens a session and
`--no-open` skips the window.

When the server is on the same machine, the folder `ui` runs in becomes the
default workspace of a new session. Otherwise folders are the server's, and that
of the most recent session is offered.

For a server on another machine, tunnel to it:
`ssh -L 7000:localhost:7000 <machine>`, then `infaiw ui`.

## Pages

`/` is home: the box that gives work to a new or existing session, then every
session grouped by project. `/sessions` redirects there. `/sessions/<id>` is one
session; `/providers`, `/mcp`, `/policies`, `/persona`, `/browser` and `/help`
are linked from the top bar. A session has its own single bar instead; from
there the other pages are reached with Ctrl/⌘+K or their slash commands.

## Build

Needs Node 22.22 or newer.

```bash
make web-build    # from the repository root; npm ci, then npm run build
npm test          # in this folder
```

After a source change, run `make web-build` again, then rebuild the binary.

## Structure and design rules

```
src/
  main.tsx    routes and app-wide shortcuts
  styles/     tokens.css (colours, font stacks, scales), base.css (reset, native elements)
  ui/         shared primitives: Button, Select, TextInput, Chip, Card, Dialog, Menu, …
  features/   one folder per screen or part of one, each with its CSS modules
  lib/        API, stream, timeline, types and other pure logic, with tests
```

- Colour literals, font stacks, type, spacing and control heights live only in
  `styles/tokens.css`.
- Only `ui/` writes a raw `<button>` or `<select>`. A feature passes `className`
  for layout; a new look is a new variant in `ui/`.
- A control with a border on all four sides has a 1px border and is 28px (`sm`)
  or 36px (`md`) tall. `variant="plain"` has neither border nor fixed height.
- Sizes are in rem and breakpoints in em, so the page follows the browser's font
  size and grows on a large window (`html` in `base.css`). Only hairlines and the
  paper grid are in px. The heights above are at a 16px base.
- A session's state is always `ui/Status`; its words are in `lib/status.ts`.
- Two strengths of line: `--line` around a box or control, `--rule` between its
  parts. An accent down the left side is 2px.
- A label in capitals is `--text-xs` with `--track-label`; nothing else is
  letter-spaced. Load a font weight before using it: the browser fakes none.
- Boxes are square: the only `border-radius` is `0`. No shadows, no
  `!important`. Focus is shown by an outline.
- Newsreader only for text an agent wrote (messages and their headings, sidecar
  reports, compaction summaries). Victor Mono, always italic, for emphasis in it
  and for the quieter voice: quotes, thinking, placeholders, page intros, empty
  lists; never for a control, a name or a status. Bitcount only for the logo and
  large page titles. Geist Mono for everything else.
- A font size is one of `--text-xs` to `--text-2xl` or `--text-page`. To change
  a size, change the token; `styles/type.test.js` refuses a literal.
- Every symbol is a `ui/Icon` (Lucide, drawn with square ends), or a mask from
  `tokens.css` in a pseudo-element. Never type one as text: the fonts lack most
  of them, so each system would draw its own.
- The word is "thinking", not "reasoning".
- `.tsx` and `.css` files stay within 300 lines, `.ts` files within 400.

## Keys

| Key | Action |
| --- | --- |
| Enter / Shift+Enter | send / new line |
| Ctrl/⌘+K | command palette and session switcher |
| Alt+N / Alt+O | home: give work / search sessions |
| / | home: search sessions |
| ↑ ↓ or j k, Enter | home: move between sessions, open one |
| Alt+W | close the session and release its MCP processes |
| Alt+M / Alt+T / Alt+S | switch model / cycle thinking / session stats |
| Alt+↑ / Alt+↓ | session: previous / next request |
| j / k, Esc | tool call drawer: next / previous call, close |
| Shift+Tab | in the message box, cycle the tool policy |
| Esc Esc | cancel the running turn (inside a question form, Esc cancels the question) |
| Tab | from the message box, go to a pending approval or question |
| y / n / r / h | approve / deny / deny with reason / hold; ignored while a text field has focus |

`/help` in the UI lists the rest.

Two things the TUI does are missing, as the server has no route for them: the `@`
file picker, and the check of the browser extension's folder.

## Access

Neither side has a login or encryption. Both the server and `infaiw ui` reject
state-changing requests from other origins and, on a loopback address, any `Host`
that is not a loopback name. `ui` listens on loopback only. A server bound to
another address gives full access to everyone who can reach the port.
