# Roadmap

Open items and ideas. Nothing here is a promise or a date. Bugs and feature
requests are welcome as GitHub issues.

## Known bugs

- The board's auto-summary (ollama) can describe work that did not happen. It
  is optional, and the summary column can be turned off in settings.
- Scrolling and copy/paste inside an agent window can fail in some cases.

## Planned

- Loop workflows: chain loops together (repeat loops and `rex loop` exist).
- Session diff, prompt templates and spawn presets.
- Board sections you can rename in settings, such as In review or Testing.
- More agent tools, with settings that auto-detect which are installed.
- Pick a model automatically from the prompt in insert mode.
- Workspaces: delete from the CLI, and system-wide management of workspace
  boards.
- Linear sync for the board.

## Ideas

- A native Mac app that talks to `rex-daemon` over the socket, like the board.
- Multiplayer sessions.
