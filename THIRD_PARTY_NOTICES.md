# Third-Party Notices

neoask is licensed under Apache-2.0 (see `LICENSE`). This document attributes
third-party software linked into or invoked by neoask.

## Invoked at runtime (separate process, not linked)

### tirith

neoask can download and invoke tirith as an external command safety checker.

tirith is licensed under AGPL-3.0-only.

Source:
https://github.com/sheeki03/tirith

neoask does not link against tirith. It invokes tirith as a separate executable.

## Compiled into the neoask binary

Each module below is fetched at build time and linked into the binary. The
license texts are available at each upstream source URL.

| Module | Version | License | Source |
|---|---|---|---|
| github.com/anthropics/anthropic-sdk-go | v1.41.0 | MIT | https://github.com/anthropics/anthropic-sdk-go |
| github.com/atotto/clipboard | v0.1.4 | BSD-3-Clause | https://github.com/atotto/clipboard |
| github.com/aymanbagabas/go-osc52/v2 | v2.0.1 | MIT | https://github.com/aymanbagabas/go-osc52 |
| github.com/bahlo/generic-list-go | v0.2.0 | BSD-3-Clause | https://github.com/bahlo/generic-list-go |
| github.com/buger/jsonparser | v1.1.2 | MIT | https://github.com/buger/jsonparser |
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
| github.com/google/uuid | v1.6.0 | BSD-3-Clause | https://github.com/google/uuid |
| github.com/invopop/jsonschema | v0.13.0 | MIT | https://github.com/invopop/jsonschema |
| github.com/lucasb-eyer/go-colorful | v1.3.0 | MIT | https://github.com/lucasb-eyer/go-colorful |
| github.com/mailru/easyjson | v0.7.7 | MIT | https://github.com/mailru/easyjson |
| github.com/mattn/go-isatty | v0.0.20 | MIT | https://github.com/mattn/go-isatty |
| github.com/mattn/go-runewidth | v0.0.19 | MIT | https://github.com/mattn/go-runewidth |
| github.com/muesli/ansi | v0.0.0-20230316100256-276c6243b2f6 | MIT | https://github.com/muesli/ansi |
| github.com/muesli/cancelreader | v0.2.2 | MIT | https://github.com/muesli/cancelreader |
| github.com/muesli/termenv | v0.16.0 | MIT | https://github.com/muesli/termenv |
| github.com/openai/openai-go | v1.12.0 | Apache-2.0 | https://github.com/openai/openai-go |
| github.com/rivo/uniseg | v0.4.7 | MIT | https://github.com/rivo/uniseg |
| github.com/santhosh-tekuri/jsonschema/v6 | v6.0.2 | Apache-2.0 | https://github.com/santhosh-tekuri/jsonschema |
| github.com/spf13/cobra | v1.8.1 | Apache-2.0 | https://github.com/spf13/cobra |
| github.com/spf13/pflag | v1.0.5 | BSD-3-Clause | https://github.com/spf13/pflag |
| github.com/standard-webhooks/standard-webhooks/libraries | v0.0.0-20260427160145-3afa6683f8b2 | MIT | https://github.com/standard-webhooks/standard-webhooks |
| github.com/tidwall/gjson | v1.18.0 | MIT | https://github.com/tidwall/gjson |
| github.com/tidwall/match | v1.1.1 | MIT | https://github.com/tidwall/match |
| github.com/tidwall/pretty | v1.2.1 | MIT | https://github.com/tidwall/pretty |
| github.com/tidwall/sjson | v1.2.5 | MIT | https://github.com/tidwall/sjson |
| github.com/wk8/go-ordered-map/v2 | v2.1.8 | Apache-2.0 | https://github.com/wk8/go-ordered-map |
| github.com/xo/terminfo | v0.0.0-20220910002029-abceb7e1c41e | MIT | https://github.com/xo/terminfo |
| golang.org/x/sync | v0.16.0 | BSD-3-Clause | https://golang.org/x/sync |
| golang.org/x/sys | v0.38.0 | BSD-3-Clause | https://golang.org/x/sys |
| golang.org/x/text | v0.28.0 | BSD-3-Clause | https://golang.org/x/text |
| gopkg.in/yaml.v3 | v3.0.1 | MIT and Apache-2.0 | https://gopkg.in/yaml.v3 |

Test-only modules (used during `go test` but not shipped) are not enumerated
here. The Go toolchain itself is licensed under BSD-3-Clause; see
https://go.dev/LICENSE.
