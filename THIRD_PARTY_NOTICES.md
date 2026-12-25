# Third-Party Notices

neoask is licensed under Apache-2.0 (see `LICENSE`). This document attributes
third-party software linked into neoask.

## Compiled into the neoask binary

Each module below is fetched at build time and linked into the binary (including
platform-specific transitive dependencies). The license texts are available at
each upstream source URL. The list was generated from `go list -deps ./cmd/neoask`
across the release `GOOS`/`GOARCH` targets.

| Module | Version | License | Source |
|---|---|---|---|
| charm.land/bubbles/v2 | v2.2.2 | MIT | https://github.com/charmbracelet/bubbles |
| charm.land/bubbletea/v2 | v2.4.1 | MIT | https://github.com/charmbracelet/bubbletea |
| charm.land/lipgloss/v2 | v2.1.1 | MIT | https://github.com/charmbracelet/lipgloss |
| github.com/atotto/clipboard | v0.1.4 | BSD-3-Clause | https://github.com/atotto/clipboard |
| github.com/bits-and-blooms/bitset | v1.30.2 | BSD-3-Clause | https://github.com/bits-and-blooms/bitset |
| github.com/charmbracelet/colorprofile | v0.4.3 | MIT | https://github.com/charmbracelet/colorprofile |
| github.com/charmbracelet/ultraviolet | v0.0.0-20261204153200-39a299002c94 | MIT | https://github.com/charmbracelet/ultraviolet |
| github.com/charmbracelet/x/ansi | v0.12.2 | MIT | https://github.com/charmbracelet/x |
| github.com/charmbracelet/x/term | v0.2.2 | MIT | https://github.com/charmbracelet/x |
| github.com/charmbracelet/x/termios | v0.1.1 | MIT | https://github.com/charmbracelet/x |
| github.com/charmbracelet/x/windows | v0.2.2 | MIT | https://github.com/charmbracelet/x |
| github.com/clipperhouse/displaywidth | v0.11.0 | MIT | https://github.com/clipperhouse/displaywidth |
| github.com/clipperhouse/uax29/v2 | v2.7.0 | MIT | https://github.com/clipperhouse/uax29 |
| github.com/creack/pty | v1.1.24 | MIT | https://github.com/creack/pty |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | https://github.com/google/uuid |
| github.com/inconshreveable/mousetrap | v1.1.0 | Apache-2.0 | https://github.com/inconshreveable/mousetrap |
| github.com/lucasb-eyer/go-colorful | v1.5.0 | MIT | https://github.com/lucasb-eyer/go-colorful |
| github.com/mattn/go-runewidth | v0.0.34 | MIT | https://github.com/mattn/go-runewidth |
| github.com/muesli/cancelreader | v0.2.2 | MIT | https://github.com/muesli/cancelreader |
| github.com/rivo/uniseg | v0.4.8-0.20261110175422-3a370411ca06 | MIT | https://github.com/rivo/uniseg |
| github.com/santhosh-tekuri/jsonschema/v6 | v6.0.3 | Apache-2.0 | https://github.com/santhosh-tekuri/jsonschema |
| github.com/spf13/cobra | v1.10.2 | Apache-2.0 | https://github.com/spf13/cobra |
| github.com/spf13/pflag | v1.1.0 | BSD-3-Clause | https://github.com/spf13/pflag |
| github.com/xo/terminfo | v1.3.1 | MIT | https://github.com/xo/terminfo |
| golang.org/x/sync | v0.25.0 | BSD-3-Clause | https://golang.org/x/sync |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause | https://golang.org/x/sys |
| golang.org/x/text | v0.45.0 | BSD-3-Clause | https://golang.org/x/text |
| mvdan.cc/sh/v3 | v3.15.0 | BSD-3-Clause | https://mvdan.cc/sh |

Test-only modules (used during `go test` but not shipped) are not enumerated
here. The Go toolchain itself is licensed under BSD-3-Clause; see
https://go.dev/LICENSE.
