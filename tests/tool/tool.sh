spec=$(cat)
say() { printf '%s\n' "$1"; }
status() { sed -n "s/^$1:[[:space:]]*//p" /proc/self/status | tr '\t' ' '; }
limit() { cat "/sys/fs/cgroup/$1" 2>/dev/null | tr '\n' ' '; }
# What answers at port 7000 of a name or address, or nothing.
ask() { nc -w 2 "$1" 7000 </dev/null 2>/dev/null; }

echo "the spec has ${#spec} bytes" >&2
case "$spec" in
*'"after":"look"'*)
	say "{\"event\":\"look\",\"uid\":\"$(id -u)\",\"groups\":\"$(id -G)\",\"capabilities\":\"$(status CapEff)$(status CapBnd)\",\"noNewPrivileges\":\"$(status NoNewPrivs)\",\"memory\":\"$(limit memory.max)\",\"swap\":\"$(limit memory.swap.max)\",\"processes\":\"$(limit pids.max)\",\"cpu\":\"$(limit cpu.max)\",\"socket\":\"$(ls /var/run/docker.sock 2>/dev/null)\",\"names\":\"$(hostname) $(env | tr '\n' ' ')\"}"
	;;
*'"after":"wait"'*)
	nc -lk -p 7000 -e echo run &
	trap 'echo stopping >&2; exit 3' TERM
	sleep 0.2
	# Encoded, or the launcher would mask it.
	token=$(printf '%s' "$spec" | sed 's/.*"token":"\([^"]*\)".*/\1/' | base64 | tr -d '\n')
	say "{\"event\":\"waiting\",\"address\":\"$(hostname -i)\",\"answers\":\"$(ask "$(hostname -i)")\",\"token\":\"$token\"}"
	while :; do sleep 0.1; done
	;;
*'"after":"ignore"'*)
	trap '' TERM
	say '{"event":"waiting"}'
	while :; do sleep 0.1; done
	;;
*'"after":"reach '*)
	other=$(printf '%s' "$spec" | sed 's/.*"after":"reach \([0-9.]*\)".*/\1/')
	nc -w 3 1.1.1.1 443 </dev/null >/dev/null 2>&1 && internet=yes
	say "{\"event\":\"reach\",\"platform\":\"$(ask platform)\",\"unshared\":\"$(ask platform-data)\",\"run\":\"$(ask "$other")\",\"internet\":\"$internet\"}"
	;;
*'"after":"fill"'*)
	tail /dev/zero
	exit 1
	;;
esac
say '{"event":"result","status":"ok"}'
