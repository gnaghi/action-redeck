# Security

## Reporting a problem

Use **Report a vulnerability** in the *Security* tab of the repository on GitHub.
Do not open a public issue. Only the latest version is maintained.

## What is at stake

Whoever controls the daemon can read and change the memory of the running game.
It can be reached from the local network, so this is what protects it:

- **Pairing.** Every request needs a random 256-bit token, given by the QR code.
  Only `/health` answers without it.
- **Encryption.** HTTPS, with a certificate the app recognises by its SHA-256
  fingerprint, also in the QR code. The app trusts no other.
- **Reach.** The daemon listens on one local address. It runs only when it is
  turned on.
- **Browsers.** The `Host` header is checked, foreign origins are refused, and
  there is no CORS.
- **Guessing.** Tokens are compared in constant time and failures are limited to
  5 per minute and per address.
- **Processes.** Only those of the detected game can be attached. The Steam
  client, which holds the session of the account, is refused in all cases.
- **Code.** No request can carry code to put in a game. It comes from tables
  that are read by a strict parser, which never runs a script, and each cheat
  asks for a confirmation.
- **Privileges.** Nothing runs as root. Nothing is written outside the home
  folder.
- **Secrets.** The token is never logged. Files that hold secrets have mode
  0600.

## What is not protected

- A program that already runs under the same account on the Deck can read the
  token, and the memory of the game as well.
- A stolen token is valid until **Re-pair (new code)** is pressed in the plugin,
  or `redeck pair --reset` is run and the daemon restarted.
- `--insecure-http` sends everything in clear. It is meant for debugging, and the
  app shows it in red.
- Games only played online against others are recognised from the modes Steam
  gives and from a short list. A game missing from both is not refused.
- Detection of anti-cheats looks for known files and modules. It may miss one.
- A cheat table may do anything to the game it is made for, and to its save
  files. Import those you trust.

## Privacy

No account, no statistics, no server of ours. The app may ask the public servers
of Steam for the picture of a game, which tells them its number; this can be
turned off in its settings.
