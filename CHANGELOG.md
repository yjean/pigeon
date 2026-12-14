# Changelog

All notable changes to pigeon. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/)
and versions follow [Semantic Versioning](https://semver.org/) (pre-1.0: minor versions may break things).

## [Unreleased]

### Added
- View the focused message as HTML in the browser. `O` loads remote images; in the `o` picker,
  *View as HTML* blocks them through a Content-Security-Policy, so tracking pixels stay silent, and
  *View as HTML with remote images* matches `O`. Either way scripts, frames and event handlers are
  stripped and inline (`cid:`) images are embedded. The page is written to `~/.cache/pigeon/html/` (0600).
- `mise.toml` pins Go 1.26 for building (`mise install`).
- Themes: `~/.config/pigeon/theme.toml` overrides any color of the Catppuccin Mocha default, and a
  running pigeon rereads it on `SIGUSR1`. The README shows how to follow the Omarchy theme with
  a template and a `theme-set` hook.
- `gl` goes to a label: a picker that filters the account's labels as you type (fuzzy, on the full
  path: `acfa` finds `Clients/Acme/Factures`), recently opened ones first, with unread counts.
  System labels are in it too (Important, Spam, Trash, the categories). The label opens as a
  mailbox, cached and synced like the inbox, with `U` for unread only.

### Changed
- Conversations read as an accordion: the newest and unread messages open, the others folded to
  one line (sender, date, snippet). In the reader `j`/`k` move between messages, `enter` expands /
  collapses one, `E` all of them; a bar marks the focused message and your own show in mauve.
- `r` `a` `f` reply to / forward the focused message, not always the latest one.

### Fixed
- A message taller than the reader can be scrolled again: `j`/`k` scroll through it before moving
  to the next message, and `pgdn`/`pgup` page the conversation.

## [0.4.0] - 2026-10-19

### Added
- Custom rail badge per account: optional `"badge"` key in `accounts.json`.

## [0.3.0] - 2026-10-09

### Added
- Batch actions: `x` selects / unselects the conversation, then `e` `#` `s` `u` apply to all
  selected ones; `z` undoes the whole batch, `esc` clears the selection.

## [0.2.0] - 2026-10-07

### Added
- Per-account signatures: `~/.config/pigeon/signatures/<email>.txt`, inserted under what you
  write and above the quote in replies and forwards.
- 📎 in front of list rows (mailboxes and search results) for conversations with attachments.
- `q` in the list asks before quitting (`q` or `y` confirms, any other key stays).

### Changed
- Conversations read newest message first, like the thread list, and open at the top.

### Fixed
- Accents garbled (`Ã©` for `é`) in emails declaring a charset other than UTF-8, such as
  Windows-1252 from Outlook: Gmail already converts them to UTF-8.

## [0.1.0] - 2026-10-06

First usable version.

### Added
- Several Gmail accounts (OAuth 2.0 + PKCE, tokens in the macOS Keychain), switched from a rail.
- Thread list and reading pane, with a disk cache for instant startup and incremental sync.
- Near-instant sync through Gmail history, polled every 10 s and on terminal focus.
- Compose, reply, reply all and forward (in-app editor or `$EDITOR`), drafts.
- Address autocomplete in To/Cc, learned from sent mail and synced senders.
- Attach files (`ctrl+a` or drag & drop); forwards keep their attachments.
- Links & attachments picker (`o`): open, save, copy.
- Archive, trash, star, mark unread, with undo.
- Unread-only inbox by default (`U` toggles), search with Gmail syntax (`/`).
- Catppuccin Mocha theme.
- `make install`.

[Unreleased]: https://github.com/yjean/pigeon/compare/v0.4.0...HEAD
[0.4.0]: https://github.com/yjean/pigeon/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/yjean/pigeon/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/yjean/pigeon/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/yjean/pigeon/releases/tag/v0.1.0
