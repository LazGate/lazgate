package managedweb

// Accept legacy fragments only when their complete contents match an old
// LazGate-generated route. Arbitrary root-owned fragments are not sufficient.
const routeOwnership = `
verify_route_owner() {
 file=$1; owner=$2
 [ "$(head -n 1 "$file")" = "# LazGate route owner: $owner" ] && return 0
 [ "$owner" != shoes ] || fail 'Unowned Shoes Caddy route'
 domain=$(head -n 1 "$file" | sed -n 's|^http://\([a-z0-9.-]*\) {$|\1|p')
 [ -n "$domain" ] || fail 'Unowned Caddy route'
 actual=$(cat "$file")
 if [ "$owner" = hysteria ]; then
  for response in 'respond 404' 'reverse_proxy 127.0.0.1:28264'; do
   expected=$(cat <<LEGACY_HYSTERIA
http://$domain {
  handle /.well-known/acme-challenge/* {
    reverse_proxy 127.0.0.1:28263
  }
  handle {
    redir https://$domain{uri} permanent
  }
}
https://$domain {
  $response
}
LEGACY_HYSTERIA
)
   [ "$actual" != "$expected" ] || return 0
  done
 else
  expected=$(cat <<LEGACY_MASQUE
http://$domain {
 handle /.well-known/acme-challenge/* {
  reverse_proxy 127.0.0.1:28265
 }
 handle {
  respond 404
 }
}
LEGACY_MASQUE
)
  [ "$actual" != "$expected" ] || return 0
 fi
 fail 'Unowned Caddy route'
}
route_domain_available() {
 for other in "$sites"/*.caddy; do
  [ "$other" != "$2" ] || continue
  [ -f "$other" ] || continue
  if grep -Fqx "http://$1 {" "$other" || grep -Fqx "https://$1 {" "$other"; then
   fail 'VPN domain belongs to another Caddy route'
  fi
 done
}
`
