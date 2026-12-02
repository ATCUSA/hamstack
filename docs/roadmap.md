# Roadmap

## Available now

The CLI and terminal interface share the configuration and backend operations. The optional HTTPS dashboard provides service and station controls, a program catalog, network and maintenance views, and browser access to supported desktop apps. Its optional console exposes the existing CLI and TUI for advanced interactive operations. Updates are checked at startup and periodically while the TUI or dashboard is running.

## Next steps

- **Shared stations** ([design](multi-user.md)): dashboard accounts with member, admin and owner levels and two-factor sign-in are built, managed from the CLI or Settings, Accounts, with groups and per-rig and per-station grants. One operator per radio with access requests, and an audit log, are built too. Grants, groups and the audit log are in Settings, Accounts, and a system install (`hamstack setup --system`) runs the station as a service account, with program installs through a name-checking root helper. Next: moving an existing install into a system install for a computer several people use.

- **More direct browser controls:** replace remaining console-only guided workflows with accessible native forms and progress reporting, including operations that need interactive privilege approval.
- **Certificates:** offer configuration of ACME-issued certificates alongside the existing generated and user-supplied certificates.
- **Remote desktop compatibility:** test X11 and supported Wayland compositors on more distributions and improve diagnostics when capture or input protocols are missing.
- **Hardware and radio coverage:** expand real-radio, sound-interface, GPS and on-air reports; broaden coverage beyond simulated and container scenarios.
- **Network policy validation:** exercise firewall installation, address changes, site switches and recovery under real systemd across supported distributions.

These are directions for future work, not promises that a particular device or deployment has been verified. See [Testing](testing.md) and [Hardware testing](hardware-testing.md).
