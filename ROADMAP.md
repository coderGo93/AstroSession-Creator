# Roadmap

Approved and not built yet.

- **Backup**: a second copy of the captures on another drive of the user. It only
  appears if there is one, asks before copying, checks each copy and never
  deletes. Nothing goes to the internet. It copies photos, so it starts after an
  adversarial review of the code that already does (`fileops.go`, `import.go`).
- **Focus in the N.I.N.A. log**: the night graph only shows focus and meridian
  flips from the ASIAIR log. It needs a log of a real N.I.N.A. session.

Decided against: undoing a transfer. The preview shows everything before it
moves, and `AstroSession history.csv` says where each file was.
