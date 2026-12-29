package toolspec

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// WordlistDir is where the sandbox has the operator's wordlists.
const WordlistDir = "/wordlists"

// WordlistPath is the file that a wordlist name means in dir. A name that leaves dir
// is refused, so that no other file of the sandbox can pass for a wordlist.
// An absolute path already prefixed with dir (e.g. "/wordlists/common.txt") is
// normalized to its relative portion before the same confinement check runs.
func WordlistPath(dir, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", errors.New("wordlist is required")
	}
	candidate := name
	if prefix := strings.TrimRight(filepath.Clean(dir), "/") + "/"; strings.HasPrefix(candidate, prefix) {
		candidate = strings.TrimPrefix(candidate, prefix)
	}
	if clean := filepath.Clean(candidate); clean != "." && filepath.IsLocal(clean) {
		return filepath.Join(dir, clean), nil
	}
	return "", fmt.Errorf("invalid wordlist path %q (use a filename under %s, e.g. common.txt)", name, dir)
}

// builder puts a command line together. Its first error stays, and the command is
// worth nothing after one.
type builder struct {
	cmd      Command
	wordlist func(string) (string, error)
	err      error
}

func (b *builder) fail(format string, args ...any) {
	if b.err == nil {
		b.err = fmt.Errorf(format, args...)
	}
}

func (b *builder) run(program string, args ...string) {
	b.cmd.Program = program
	b.add(args...)
}

func (b *builder) add(args ...string) { b.cmd.Args = append(b.cmd.Args, args...) }

func (b *builder) addIf(set bool, args ...string) {
	if set {
		b.add(args...)
	}
}

// need returns a value that the tool cannot do without.
func (b *builder) need(field, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		b.fail("%s is required", field)
	}
	return value
}

// needWord is need for a value that stands alone on the command line.
func (b *builder) needWord(field, value string) string { return b.word(field, b.need(field, value)) }

// RefuseFlag refuses a value that a program would read as a flag. A target such as
// "--script=/tmp/x" would change what nmap does. It is needed for a value that no flag
// claims; what follows a "-u" is a value whatever it looks like.
func RefuseFlag(field, value string) error {
	if strings.HasPrefix(value, "-") {
		return fmt.Errorf("%s %q looks like a command-line flag, not a value — refusing to pass it through", field, value)
	}
	return nil
}

func (b *builder) word(field, value string) string {
	if err := RefuseFlag(field, value); err != nil && b.err == nil {
		b.err = err
	}
	return value
}

// option adds flag and value when there is a value.
func (b *builder) option(flag, field, value string) {
	if value = strings.TrimSpace(value); value != "" {
		b.add(flag, b.word(field, value))
	}
}

func (b *builder) headers(headers []string) {
	for _, h := range headers {
		b.option("-H", "header", h)
	}
}

func (b *builder) list(name string) string {
	path, err := b.wordlist(name)
	if err != nil && b.err == nil {
		b.err = err
	}
	return path
}

// users adds the one user name or the list of them that a password tool tries.
func (b *builder) users(flag, user, listFlag, list string) {
	switch {
	case user != "":
		b.add(flag, user)
	case list != "":
		b.add(listFlag, b.list(list))
	default:
		b.fail("user or user_list is required")
	}
}
