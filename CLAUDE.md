@AGENTS.md

## This fork

The user's fork of `Thelost77/pine` (remote `upstream`). The rules above apply.

- Work on `main` only; push to `origin` when done.
- Install for the user: `go build -o ~/.local/bin/pine .`. They restart pine with
  Super + A, and must, to get a new build.
- The user's waybar (`~/play/desktop`) drives pine over MPRIS: Next/Previous skip by
  `seek_forward_seconds` / `seek_backward_seconds`, Rate is the speed, and the skip
  labels read `~/.config/pine/config.toml`. Keep those working.
- Only change pine when asked.
