# The README recording. Run it through tools/demo/record.sh, which sets up
# a made-up home first; nothing from your own machine shows.
Output demo.gif
Set Shell zsh
Set FontSize 15
Set Width 1360
Set Height 760
Set Padding 12
Set Theme "Catppuccin Mocha"
Set TypingSpeed 80ms

Hide
Type "(sh $DEMO_STAGE >/dev/null 2>&1 &); clear; herdr-tuios"
Enter
Sleep 15s
Show

# An agent at work; another space needs you, and one finished on another machine.
Sleep 4s
# Go to the agent that needs you, and answer it.
Ctrl+B
Type "o"
Sleep 2s
Type "y"
Enter
Sleep 3s
# Walk the spaces to the other machine.
Ctrl+B
Type "w"
Sleep 600ms
Down@500ms 2
Enter
Sleep 3s
# Back to the first agent: done.
Ctrl+B
Type "w"
Sleep 600ms
Up@500ms 3
Enter
Sleep 4s
