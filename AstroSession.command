#!/bin/sh
# Opens AstroSession, updating it and this file first if there is a new release.
# Put this file next to your AstroPhotography folder (or in the folder that holds
# your object folders) and double-click it.
# macOS opens the window and Linux the terminal version; on Windows use AstroSession.bat.

self=$(basename "$0")
cd "$(dirname "$0")" || exit 1
releases="https://github.com/coderGo93/AstroSession-Creator/releases"
# One folder per system, so that a drive can be used on several.
dir=".astrosession/$(uname -s)"

case "$(uname -s)-$(uname -m)" in
	Darwin-*) asset="AstroSession_mac.zip" app="$dir/AstroSession.app" run="$dir/AstroSession.app/Contents/MacOS/AstroSession" ;;
	Linux-x86_64) asset="AstroSession-Creator_linux_x64" app="$dir/AstroSession-Creator" run="$dir/AstroSession-Creator" ;;
	*) echo "There is no version for this computer: $(uname -sm)"; exit 1 ;;
esac

# The installed version is only replaced by a complete download.
download() {
	new="$dir/new"
	rm -rf "$new" && mkdir -p "$new" || return 1
	curl -fL --progress-bar --connect-timeout 10 -o "$new/$asset" "$releases/download/$latest/$asset" || return 1
	case "$asset" in
		*.zip) ditto -x -k "$new/$asset" "$new" && codesign --verify "$new/AstroSession.app" && ready="$new/AstroSession.app" || return 1 ;;
		*) chmod +x "$new/$asset" && ready="$new/$asset" || return 1 ;;
	esac
	rm -rf "$dir/old"
	if [ -e "$app" ]; then mv "$app" "$dir/old" || return 1; fi
	if ! mv "$ready" "$app"; then
		[ -e "$dir/old" ] && mv "$dir/old" "$app"
		return 1
	fi
	echo "$latest" > "$dir/version"
	rm -rf "$dir/old" "$new"
}

# The next time it opens, the new launcher is used. This one keeps running: the
# new file takes its name, without writing over it. Not in a copy of the code.
update_launcher() {
	[ "$latest" = "$(cat "$dir/launcher" 2>/dev/null)" ] || [ -e .git ] && return
	new=".astrosession/launcher.new"
	if curl -fsL -m 20 -o "$new" "$releases/download/$latest/AstroSession.command" &&
		[ "$(head -n 1 "$new")" = "#!/bin/sh" ] && sh -n "$new" 2>/dev/null &&
		chmod +x "$new" && mv -f "$new" "./$self"; then
		echo "$latest" > "$dir/launcher"
	fi
	rm -f "$new"
}

# The "latest" page redirects to .../tag/<version>. Empty without internet.
latest=$(curl -s -o /dev/null -m 10 -w '%{redirect_url}' "$releases/latest" | sed -n 's#.*/tag/##p')
installed=$(cat "$dir/version" 2>/dev/null)

if [ -z "$latest" ]; then
	echo "Could not check for updates; using the installed version."
elif [ "$latest" != "$installed" ] || [ ! -x "$run" ]; then
	echo "Downloading AstroSession $latest..."
	download || { rm -rf "$dir/new"; failed=yes; echo "The download failed; using the installed version."; }
fi

if [ ! -x "$run" ]; then
	echo "AstroSession is not installed yet. Connect to the internet and try again."
	exit 1
fi
[ -n "$latest" ] && update_launcher
echo "AstroSession $(cat "$dir/version" 2>/dev/null)"
if [ "$(uname -s)" = Darwin ]; then
	open "$app" --args "$PWD" || exit 1 # it looks for your objects here
	# Terminal would leave this window open. Only this one is closed, and Terminal
	# quits if it has no others. It waits outside for this script to end.
	if [ "$TERM_PROGRAM" = Apple_Terminal ] && [ -z "$failed" ]; then
		perl -MPOSIX -e 'fork and exit; setsid(); open STDIN, "</dev/null"; open STDOUT, ">/dev/null"; open STDERR, ">/dev/null"; sleep 1; exec "osascript", "-e", shift' "
			tell application \"Terminal\"
				close (every window whose tty of tab 1 is \"$(tty)\") saving no
				if (count windows) is 0 then quit
			end tell"
	fi
	exit 0
fi
exec "./$run" # launched by relative path, it looks for your objects here
