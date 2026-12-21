# Test secrets in the vault

Where the logins, tokens and 2FA seeds for trying work live, and who can read
them.

## The problem it solves

Checking a change in a test environment needs a login. Without a place for it,
the password ends up in the chat, in a record, or in one person's head, and the
agent cannot run the check. The vault keeps the value in the repository,
encrypted, so a fresh clone has what it needs and no reader of the repository
does.

## How it is stored

Each test environment has one age-encrypted file, committed with the workspace.
It is encrypted to every member's public key, which sits in their member file.
Each private key stays on its own machine, outside the workspace. Which secrets
an environment needs is declared in the open by name, kind and purpose, so
anyone can see what is missing.

A new member makes a key, and somebody who already has access re-encrypts the
files to include it. When a member leaves, re-encrypting stops them reading
later versions only: Git history still holds what they could read, so the values
themselves have to change.

Production has no vault. A production credential in a repository is the
mistake this is meant to prevent, not a case to support.

## Giving a value without a terminal

The member types it into a password box the CLI opens on their own computer. It
goes from them to the encrypted file. The agent starts the command and learns
only which fields were stored. Members never run commands: where no box can open
(a remote session, no desktop), the CLI says the value has to be typed on the
member's own computer and `check` keeps it listed as missing. Standard input
still works, for scripts.

## Letting a member in without commands

The agent makes a new member's key with `vault key` when `join`, `check` or a
vault error says this computer has none. `vault/<env>.keys`, written with every
seal, lists the public keys that file is encrypted to. Public keys are not
secret, so anyone can see who waits, including the member who cannot open the
file. `status` and `check` tell a member who can open it, and their agent
offers `vault rekey`. A file sealed before the list existed reports nothing
until its next seal.

- The box is the system's own: AppleScript on macOS, Windows Forms on Windows,
  zenity or kdialog on Linux. The CLI draws nothing and ships nothing for it.
- It says which environment, account and purpose the value is for. A password box
  nobody can place is one people learn to fill in without reading.
- Those words are passed as data and never as script, because they come from a
  shared file.
- A remote session is refused, since the box would open on the wrong computer.
- Nothing is stored unless every required value was given, and the workspace is
  not locked while somebody types.

## Three ways to use a value

| Way | Who sees it |
| --- | --- |
| Run a command with the values as variables | The command; its output is masked |
| Ask for a login's current 2FA code | The agent sees a code that expires |
| Reveal one value | The agent, only where the environment allows it |

Masking replaces known values in output. It stops accidents, not a command
written to encode a value before printing it, so it is a guard and not a
boundary.

Owner:

- `context-circuit-source@internal/cc/vault/vault.go` — keys, sealing, 2FA codes
  and masking.
- `context-circuit-source@internal/cc/app/window.go` — the password box on each
  system and how its ending is read.
- `context-circuit-source@internal/cc/app/vault.go` — the commands and their
  refusals.
- `context-circuit-source@product/v3/skills/cc-deliver/SKILL.md` — how the agent
  asks for a value without seeing it.
