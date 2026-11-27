// Package connections owns user-associated VPN connection orchestration.
//
// It translates user/node intent into local Connection and IssuedConfig
// records, and delegates provider-specific network work to remote.Provider
// implementations from integrations.
package connections
