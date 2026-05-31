// Package creds implements ~/.claude.json field-level merge, backups to
// ~/.pimix/configbackups/<ts>/, and quarantine on parse failure.
//
// See spec Requirements "creds/ 模块实施" (client spec) and
// "~/.claude.json 字段级 merge 与备份" / "~/.claude.json 损坏容错"
// (contracts-client-server).
//
// CRITICAL: AllowedTopFields and AllowedOAuthFields are the contract surface.
// Changing them requires an OpenSpec change to BOTH the contracts spec and the
// client spec; do NOT add fields without going through propose/archive.
package creds

// AllowedTopFields is the whitelist for top-level ~/.claude.json keys that
// pimix is permitted to write. Anything else in an approved payload MUST
// cause the entire merge to fail (per contracts Req "approved 下发 payload").
var AllowedTopFields = map[string]struct{}{
	"oauthAccount":           {},
	"hasCompletedOnboarding": {},
}

// AllowedOAuthFields is the whitelist for keys inside oauthAccount.
var AllowedOAuthFields = map[string]struct{}{
	"accountUuid":      {},
	"emailAddress":     {},
	"organizationUuid": {},
	"subscriptionType": {},
}

// SyntheticAccessTokenPrefix is what pimix-issued access tokens look like in
// ~/.claude/.credentials.json. Server-issued tokens must use this prefix.
const SyntheticAccessTokenPrefix = "sk-pimix-"
