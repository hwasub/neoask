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
| github.com/atotto/clipboard | v0.1.4 | BSD-3-Clause | https://github.com/atotto/clipboard |
| github.com/aymanbagabas/go-osc52/v2 | v2.0.1 | MIT | https://github.com/aymanbagabas/go-osc52 |
| github.com/charmbracelet/bubbles | v1.0.0 | MIT | https://github.com/charmbracelet/bubbles |
| github.com/charmbracelet/bubbletea | v1.3.10 | MIT | https://github.com/charmbracelet/bubbletea |
| github.com/charmbracelet/colorprofile | v0.4.1 | MIT | https://github.com/charmbracelet/colorprofile |
| github.com/charmbracelet/lipgloss | v1.1.0 | MIT | https://github.com/charmbracelet/lipgloss |
| github.com/charmbracelet/x/ansi | v0.11.6 | MIT | https://github.com/charmbracelet/x |
| github.com/charmbracelet/x/cellbuf | v0.0.15 | MIT | https://github.com/charmbracelet/x |
| github.com/charmbracelet/x/term | v0.2.2 | MIT | https://github.com/charmbracelet/x |
| github.com/clipperhouse/displaywidth | v0.9.0 | MIT | https://github.com/clipperhouse/displaywidth |
| github.com/clipperhouse/stringish | v0.1.1 | MIT | https://github.com/clipperhouse/stringish |
| github.com/clipperhouse/uax29/v2 | v2.5.0 | MIT | https://github.com/clipperhouse/uax29 |
| github.com/erikgeiser/coninput | v0.0.0-20211004153227-1c3628e74d0f | MIT | https://github.com/erikgeiser/coninput |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | https://github.com/google/uuid |
| github.com/inconshreveable/mousetrap | v1.1.0 | Apache-2.0 | https://github.com/inconshreveable/mousetrap |
| github.com/lucasb-eyer/go-colorful | v1.3.0 | MIT | https://github.com/lucasb-eyer/go-colorful |
| github.com/mattn/go-isatty | v0.0.20 | MIT | https://github.com/mattn/go-isatty |
| github.com/mattn/go-localereader | v0.0.1 | MIT | https://github.com/mattn/go-localereader |
| github.com/mattn/go-runewidth | v0.0.19 | MIT | https://github.com/mattn/go-runewidth |
| github.com/muesli/ansi | v0.0.0-20230316100256-276c6243b2f6 | MIT | https://github.com/muesli/ansi |
| github.com/muesli/cancelreader | v0.2.2 | MIT | https://github.com/muesli/cancelreader |
| github.com/muesli/termenv | v0.16.0 | MIT | https://github.com/muesli/termenv |
| github.com/rivo/uniseg | v0.4.7 | MIT | https://github.com/rivo/uniseg |
| github.com/santhosh-tekuri/jsonschema/v6 | v6.0.2 | Apache-2.0 | https://github.com/santhosh-tekuri/jsonschema |
| github.com/spf13/cobra | v1.10.2 | Apache-2.0 | https://github.com/spf13/cobra |
| github.com/spf13/pflag | v1.0.9 | BSD-3-Clause | https://github.com/spf13/pflag |
| github.com/xo/terminfo | v0.0.0-20220910002029-abceb7e1c41e | MIT | https://github.com/xo/terminfo |
| golang.org/x/sys | v0.42.0 | BSD-3-Clause | https://golang.org/x/sys |
| golang.org/x/text | v0.28.0 | BSD-3-Clause | https://golang.org/x/text |
| mvdan.cc/sh/v3 | v3.13.1 | BSD-3-Clause | https://mvdan.cc/sh |

Test-only modules (used during `go test` but not shipped) are not enumerated
here. The Go toolchain itself is licensed under BSD-3-Clause; see
https://go.dev/LICENSE.
