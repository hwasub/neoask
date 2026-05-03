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

## License

[Apache License 2.0](LICENSE)

