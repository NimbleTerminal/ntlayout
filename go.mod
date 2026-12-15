module nimbleterminal.dev/ntlayout

go 1.26.8

require (
	charm.land/bubbletea/v2 v2.3.0
	charm.land/lipgloss/v2 v2.1.1
	github.com/charmbracelet/x/ansi v0.12.0
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3
	go.yaml.in/yaml/v3 v3.0.6
	nimbleterminal.dev/ntfonts v0.3.1
	nimbleterminal.dev/nttypeset v0.4.0
)

require (
	github.com/NimbleMarkets/oksvg v0.1.7 // indirect
	github.com/alecthomas/chroma/v2 v2.27.0 // indirect
	github.com/bits-and-blooms/bitset v1.30.0 // indirect
	github.com/charmbracelet/colorprofile v0.4.3 // indirect
	github.com/charmbracelet/ultraviolet v0.0.0-20261204153200-39a299002c94 // indirect
	github.com/charmbracelet/x/term v0.2.2 // indirect
	github.com/charmbracelet/x/termios v0.1.1 // indirect
	github.com/charmbracelet/x/windows v0.2.2 // indirect
	github.com/clipperhouse/displaywidth v0.11.0 // indirect
	github.com/clipperhouse/uax29/v2 v2.7.0 // indirect
	github.com/dlclark/regexp2/v2 v2.14.0 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/lucasb-eyer/go-colorful v1.4.1 // indirect
	github.com/mattn/go-runewidth v0.0.33 // indirect
	github.com/muesli/cancelreader v0.2.2 // indirect
	github.com/rivo/uniseg v0.4.7 // indirect
	github.com/srwiley/rasterx v0.0.0-20261128054241-78f2104be592 // indirect
	github.com/xo/terminfo v1.3.1 // indirect
	golang.org/x/image v0.49.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
	nimbleterminal.dev/ntconfine v0.4.0 // indirect
	nimbleterminal.dev/ntconfine/pkg/confine v0.4.0 // indirect
	nimbleterminal.dev/ntmediabox v0.3.0 // indirect
	nimbleterminal.dev/ntmediabox/pkg/mediabox v0.3.0 // indirect
)

// Vector rendering fork used by nttypeset.
replace github.com/srwiley/rasterx => github.com/neomantra/rasterx v0.1.1
