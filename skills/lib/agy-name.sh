# agy-name.sh: sourced by agy-msg and agy-inbox-hook to name agy sessions.
# An agy session is named by BIP_AGY_NAME at launch, or later by a name file
# that `agy-msg --name` writes. The file is keyed by the agy process's pid and
# start time, so a later process that reuses the pid gets no name.
# Callers set $inbox_root first.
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

# agy_key <pid>: the name file for that agy process.
agy_key() { echo "$names/$1.$(cut -d' ' -f22 "/proc/$1/stat" 2>/dev/null)"; }

# agy_name <pid>: that agy process's launch name, else the name it registered.
agy_name() {
	local n
	n=$(tr '\0' '\n' 2>/dev/null <"/proc/$1/environ" | sed -n 's/^BIP_AGY_NAME=//p' | head -n 1)
	[ -n "$n" ] || n=$(cat "$(agy_key "$1")" 2>/dev/null)
	printf '%s' "$n"
}
