package threatscan

import "regexp"

// secrets.go says what a credential looks like, for every place that has to
// remove one: the log, the skill curator and procedural memory.

// SecretNames is a pattern, without flags or a group, for the words that mark a
// name as the name of a secret.
const SecretNames = `api[_-]?key|token|secret|passw(?:or)?d|authorization|cookie|credential`

// TokenShapes matches real credentials that can turn up inside other text, e.g.
// in a command or in the answer of a model server.
var TokenShapes = regexp.MustCompile(`(?i)(\bsk-[a-z0-9_-]{16,}|\bgh[pousr]_[a-z0-9]{20,}|\bAKIA[0-9A-Z]{16}\b|\bbearer\s+[a-z0-9._~+/-]{16,}=*` +
	// JSON web tokens, then crypt, bcrypt and Kerberos hashes.
	`|\b(?-i:eyJ)[a-z0-9_-]+\.[a-z0-9_-]+\.[a-z0-9_-]*` +
	`|\$(?:1|5|6|y|apr1)\$(?:[^\s'":$]*\$)+[^\s'":$]{16,}` +
	`|\$2[abxy]\$\d\d\$[a-z0-9./]{53}` +
	`|\$krb5(?:tgs|asrep|pa)\$[^\s'"]+)`)
