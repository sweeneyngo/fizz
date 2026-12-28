#!/bin/sh
# Reproduce a successful login followed by a failed first connection.
set -eu
root=$(mktemp -d)
trap 'rm -rf "$root"' EXIT
mkdir "$root/local" "$root/bin"
cp local/stack "$root/local/"
for name in docker-compose launchctl colima curl; do
 printf '#!/bin/sh\nexit 0\n' > "$root/bin/$name"
 chmod +x "$root/bin/$name"
done
export HOME="$root" PATH="$root/bin:$PATH"
state="$HOME/Library/Application Support/FizzLocal"
mkdir -p "$state/admin" "$state/member"
touch "$state/fizz-server" "$state/admin.invite" "$state/member.invite"
chmod +x "$state/fizz-server"
cat > "$root/local/fizz" <<'STUB'
#!/bin/sh
set -eu
state="$HOME/Library/Application Support/FizzLocal"
echo "$@" >> "$HOME/commands"
case "$2" in
 login) touch "$state/$1/session";;
 connect) if [ ! -e "$HOME/interrupted" ]; then touch "$HOME/interrupted"; exit 1; fi;;
esac
STUB
chmod +x "$root/local/fizz"
if "$root/local/stack" start; then exit 1; fi
"$root/local/stack" start
"$root/local/stack" start
for user in admin member; do
 test "$(grep -c "^$user login" "$root/commands")" = 1
 test "$(grep -c "^$user sync" "$root/commands")" = 1
done
