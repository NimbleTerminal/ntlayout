# Run from the repository root with: task record-demo
# Uses ntrecord (VHS-compatible .tape runner with native Kitty graphics support).
Output dist/demo.gif
Output dist/demo.txt

Set Shell /bin/sh
Env ENV ""
Env PS1 "demo> "
Env COLORTERM "truecolor"
Env CLICOLOR_FORCE "1"
Set FontFamily "Go Mono"
Set FontSize 16
Set Columns 120
Set Rows 34
Set Theme "Catppuccin Mocha"
Set Padding 16
Set Margin 10
Set MarginFill "#0b0f17"
Set WindowBar Colorful
Set BorderRadius 10
Set Framerate 10
Set TypingSpeed 60ms
Set WaitTimeout 15s

# 1. Launch CSS Grid Trading Dashboard cleanly while hidden.
Hide
Type@1ms "./bin/ntlayout-trading-dashboard"
Enter
Wait+Screen /NIMBLE MARKETS/
Sleep 700ms
Show

Screenshot dist/demo.png
Sleep 1.6s
Type "t"
Sleep 450ms
Type "t"
Sleep 450ms
Type "w"
Sleep 900ms
Type "b"
Sleep 900ms

# 2. Switch to 3D Wall of Screens (same dashboard.ntlayout.json projected onto 3D Cylinder + Plane).
Hide
Type "q"
Sleep 700ms
Ctrl+U
Sleep 100ms
Type@1ms "./bin/ntlayout-wall-of-screens"
Enter
Wait+Screen /NTLAYOUT 3D WALL/
Sleep 900ms
Show

Sleep 1.8s
Type "l"
Sleep 700ms
Type "l"
Sleep 700ms
Type "s"
Sleep 1.2s
Type "r"
Sleep 1.0s

# 3. Switch to Nebula Studio Shell (A/B split + $right-pane resize).
Hide
Type "q"
Sleep 700ms
Ctrl+U
Sleep 100ms
Type@1ms "./bin/ntlayout-nebula-editor-shell"
Enter
Wait+Screen /NEBULA STUDIO/
Sleep 600ms
Show

Sleep 1.2s
Type "b"
Sleep 900ms
Type "["
Sleep 700ms
Type "d"
Sleep 900ms

Hide
Type "q"
Sleep 300ms
