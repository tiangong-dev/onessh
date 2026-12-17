# Commands

## Credential and store management

| Command | Description |
| --- | --- |
| `onessh init` | Initialize encrypted config |
| `onessh passwd` | Change master password |
| `onessh add <alias>` | Add a host |
| `onessh update <alias>` | Update a host |
| `onessh rm <alias>` | Remove a host |
| `onessh ls [--tag] [--filter]` | List hosts |
| `onessh show <alias>` | Show host details |
| `onessh user` (`ls`, `add`, `update`, `rm`) | Manage user profiles |
| `onessh logout [--all]` | Clear cached master password |
| `onessh log` | Show recent audit entries (`--last`, `--action`, `--alias`, `--format`); rotation: `--audit-log-max-size-mb`, `--audit-log-max-backups`, `--audit-log-max-age`, `--audit-log-compress`; subcommands `enable` / `disable` / `status` |
| `onessh agent` (`start`, `stop`, `status`, `clear-all`) | Memory cache agent |

## Separate and shared SSH logins

`add` creates separate login information by default, even if another host uses the same SSH username. A unique configuration name is generated automatically. To share credentials, explicitly select an existing saved login in the menu. An existing private key file can also be used by separate configurations; OneSSH does not copy the key.

`show <alias>` and successful login updates display whether the saved login is used by this host only or shared with other hosts.

To update a saved password without putting it in shell history:

```sh
onessh update macminim6 --password-prompt
```

For shared logins, the terminal asks whether to save separately for this host or update all listed hosts. Press Enter to cancel a flag-based shared update. In the full interactive `update` flow, Enter keeps the selected login unchanged; `q` cancels without saving.

The scope can also be specified explicitly:

```sh
onessh update macminim6 --scope host --password-prompt
onessh update macminim6 --scope shared --password-prompt
onessh update macminim6 --scope host
```

`host` saves separately and stops following the shared configuration. The last example separates the login without changing the saved username or authentication information. `shared` updates the common configuration. **These commands do not change passwords on remote machines.** `--password-prompt` requires a terminal and cannot be combined with `--password` or `--key-path`.

**Script compatibility:** non-interactive updates to a shared username or authentication information now require `--scope host` or `--scope shared`; missing scope fails without saving. To preserve the previous shared-update behavior, add `--scope shared`. Host-only field changes, rebinding with `--user-ref`, and updates to unshared logins do not require scope. Existing shared configurations are not migrated. `user update <configuration-name>` explicitly edits that configuration and reports the affected hosts.

The full interactive update flow cannot authorize shared-login edits from piped input; scripts must use explicit update flags and scope. Existing configuration names are matched exactly before applying legacy input normalization, so similarly named configurations are not mixed up.

## SSH operations

| Command | Description |
| --- | --- |
| `onessh <alias> [-- ssh-args...]` | Interactive SSH |
| `onessh exec <alias> <cmd> [args...]` | Non-interactive remote command |
| `onessh exec --tag <tag> <cmd>` | Batch exec by tag |
| `onessh cp <src>... <dst>` | Copy via scp (`alias:path` notation) |
| `onessh cp --tag <tag> files... :/path` | Batch upload by tag |
| `onessh ping [<alias>]` | Connectivity check; `--all`, `--tag`, `--filter` |
| `onessh completion` (`bash`, `zsh`, `fish`, `powershell`) | Shell completion |
| `onessh version` | Version and build info |

## Batch selectors

Remote commands support `--all`, `--tag <tag>`, and `--filter <glob>` (Go `filepath.Match`, full-string match). Combine tag and filter with AND semantics where supported. Use `--dry-run` to list matched hosts without running the operation.

## Global flags

Available on every command:

- `--data <path>` — override the data directory (default `~/.config/onessh/data`, env `ONESSH_DATA`).
- `--cache-ttl <duration>` / `--no-cache` — master password cache controls.
- `--agent-socket <path>` / `--agent-capability <token>` — memory cache agent IPC.
- `-q, --quiet` — suppress non-essential output.
- `--log` — enable audit logging for this command run.

See the [repository README](https://github.com/tiangong-dev/onessh/blob/main/README.md) for extended examples.
