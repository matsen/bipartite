# agy-name.sh: sourced by agy-msg and agy-inbox-hook to name agy sessions.
# An agy session is named by BIP_AGY_NAME at launch, or later by a name file
# that `agy-msg --name` writes. The file is keyed by the boot and the agy
# process's pid and start time, so a later process that reuses the pid gets no
# name.
inbox_root=${BIP_AGY_INBOX:-${XDG_STATE_HOME:-$HOME/.local/state}/bip/agy-inbox}
names="$inbox_root/.names"

# agy_pid: the pid of the agy process this command runs under.
agy_pid() {
	local p=$$
	while [ "${p:-1}" -gt 1 ]; do
		[ "$(ps -o comm= -p "$p" 2>/dev/null)" = agy ] && { echo "$p"; return 0; }
		p=$(ps -o ppid= -p "$p" 2>/dev/null | tr -d ' ')
	done
	return 1
}

# agy_env <pid> <var>: the value of var in that process's environment.
agy_env() { tr '\0' '\n' 2>/dev/null <"/proc/$1/environ" | sed -n "s/^$2=//p" | head -n 1; }

# agy_name_file <pid>: the name file for that agy process.
agy_name_file() { echo "$names/$(cat /proc/sys/kernel/random/boot_id 2>/dev/null).$1.$(cut -d' ' -f22 "/proc/$1/stat" 2>/dev/null)"; }

# agy_name <pid>: that agy process's launch name, else the name it registered.
agy_name() {
	local n
	n=$(agy_env "$1" BIP_AGY_NAME)
	[ -n "$n" ] || n=$(cat "$(agy_name_file "$1")" 2>/dev/null)
	printf '%s' "$n"
}

# agy_footer_idle <pane>: agy's footer, the last line that is not blank, reads
# "? for shortcuts" when idle and "esc to cancel" in a turn. It is read alone,
# since the same text may be on screen in a turn.
agy_footer_idle() {
	tmux capture-pane -p -t "$1" | grep -v '^[[:space:]]*$' | tail -n 1 | grep -qF '? for shortcuts'
}
