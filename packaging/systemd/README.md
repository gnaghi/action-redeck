# systemd unit

`redeck.service` is a *user* unit. The Decky plugin and `scripts/install-deck.sh`
install it in `~/.config/systemd/user/`.

```sh
systemctl --user start redeck
systemctl --user stop redeck
systemctl --user status redeck
journalctl --user -u redeck
```

- It is not enabled at login. `systemctl --user enable redeck` does it, if you
  want the daemon to listen all the time.
- It starts again after a crash, not after a normal stop, nor when there is no
  network yet (exit status 2).
- Stopping it takes up to 30 seconds: cheats are undone and paused games are
  resumed first.
- It stops with the last session of the user, unless `loginctl enable-linger` is
  set. Nothing sets it for you.
- It uses the language of the system.
