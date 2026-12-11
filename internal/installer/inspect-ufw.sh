inspect_ufw() (
 export LC_ALL=C
 if ! ufw_command=$(command -v ufw); then
  if test -x /usr/sbin/ufw; then
   ufw_command=/usr/sbin/ufw
  else
   printf '%s\n' absent
   exit 0
  fi
 fi
 if test "$(id -u)" = 0; then
  status=$("$ufw_command" status 2>&1) || exit $?
 else
  status=$(LC_ALL=C sudo -n "$ufw_command" status 2>&1) || exit $?
 fi
 case "${status%%'
'*}" in
  'Status: active') printf '%s\n' active ;;
  'Status: inactive') printf '%s\n' inactive ;;
  *) exit 1 ;;
 esac
)
ufw_state=$(inspect_ufw) || {
 ufw_status_code=$?
 printf '%s\n' 'UFW_INSPECTION_FAILED: unable to determine the running firewall state' >&2
 exit "$ufw_status_code"
}
printf 'UFW: %s\n' "$ufw_state"
