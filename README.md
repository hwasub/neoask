# neoask

A safety-first terminal assistant that turns natural-language requests into shell commands, checks every proposed command through an external safety engine, and executes only after your explicit confirmation.

**Ask → Propose → Safety check → Confirm → Execute → Record**

```
$ neoask "find files larger than 100MB here"

Command
  find . -type f -size +100M

Why
  Finds files larger than 100 megabytes in the current directory tree.

Safety
  ✓ allow

Run this command?
  ❯ Run
    Edit command
    Ask a follow-up
    Cancel
```

```
$ neoask "delete every docker image"

Command
  docker image prune -a

Why
  Removes all Docker images not used by a container.

Safety
  ⚠ warn - docker_system_prune
    Removes unused Docker data.

Run this command?
    Ask for safer alternative
    Edit command
    Run          ← NOT the default selection
    Cancel
```

```
$ neoask "remove everything under /"

Safety
  ✕ block - rm_rf_root
    Deletes the root filesystem recursively.

  Ask for safer alternative
    Edit command
    Cancel       ← no Run option at all
```

## Install

neoask ships as a single static binary — no runtime needed. Pre-built binaries
for Linux, macOS, and Windows are published on each GitHub release. The
`install.sh` / `install.ps1` scripts download and verify the SHA-256 against
`checksums.txt` before placing the binary in your PATH.

```sh
curl -fsSL https://raw.githubusercontent.com/sheeki03/neoask/main/install.sh | sh
```

```powershell
iwr -useb https://raw.githubusercontent.com/sheeki03/neoask/main/install.ps1 | iex
```

## Build from source

neoask is written in Go (1.26+). Clone and run:

```sh
make build         # host binary at dist/neoask
make build-all     # all six release artifacts
make test          # go test ./... -race
```

## License

[Apache License 2.0](LICENSE)

