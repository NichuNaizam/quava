# Windows port

Ticked means it works on a Windows PC. Anything that needs a phone is listed under
"Test with a phone" until someone has tried it.

## Daemon

- [x] Daemon and `quava` CLI run on Windows
- [x] Only one daemon at a time, and recovery after a crash
- [x] Received files go to `Downloads\Quava`
- [x] System volume, mute and output device
- [x] Touchpad and keyboard input
- [x] Media code shared between Linux and Windows
- [ ] Media controls (play, pause, skip, what's playing)
- [ ] Show phone notifications on the PC
- [ ] Send PC notifications to the phone
- [ ] Browse the PC's files from the phone
- [ ] Browse the phone's files from the PC
- [ ] Open a PC terminal from the phone

## Desktop app

- [x] Runs on Windows and talks to the daemon
- [x] Starts the daemon if it isn't running
- [x] Opens received files, with a warning before running programs
- [x] Windows wording instead of `systemctl` and PipeWire
- [x] Icon and version details on the `.exe`
- [x] `make windows` build
- [ ] Restart the daemon if it crashes while the app is open
- [ ] Button to stop the daemon

## Release

- [x] Windows section in the readme
- [x] Windows CI job for the desktop app
- [ ] Windows CI job for the daemon and CLI
- [ ] `make windows` also builds `quavad.exe`
- [ ] Installer
- [ ] Windows builds in the release workflow
- [ ] Start at login (optional; Linux doesn't start the daemon at login either)

## Test with a phone

- [ ] Discovery and pairing
- [ ] Reconnecting after sleep or a network change
- [ ] Clipboard sync, both ways
- [ ] File transfer, both ways
- [ ] Touchpad and keyboard, including right-click
- [ ] Volume and output device

## Other checks

- [ ] CI passes, including the new Windows job
- [ ] Linux still works after the shared code changes
- [ ] `golangci-lint` passes on the daemon
- [ ] Media, Files and Settings pages on Windows, in light and dark themes
