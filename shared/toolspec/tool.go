// Package toolspec is what the orchestrator and the tool server inside the sandbox
// have to agree on: which tools there are, what arguments they take, and which
// command line those arguments mean. The operator approves the very command that runs.
package toolspec

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// Tool is one tool of the sandbox.
type Tool struct {
	Name        string
	Description string
	// Target names the argument that holds the network target. It is empty for a tool
	// that names none: what such a tool dials is up to the gateway alone.
	Target string
	// targetRequired is false only for a Target that is genuinely optional in the
	// tool's own schema — present on some calls, not others (e.g. browser_tabs' url,
	// which matters solely for action=new). Computed from the field's own tags, the
	// same two a model already relies on: no "omitempty" means the field is always
	// in a well-formed call; model:"required" means the model must always set it even
	// though "omitempty" lets it be absent in JSON. Fails closed (true) when Target
	// names no field of the struct at all, which should never happen for a
	// well-formed tool.
	targetRequired bool

	args  reflect.Type
	build func(args map[string]any, b *builder) error // nil unless the tool runs one program
}

// TargetRequired reports whether Target, when this tool names one at all, must be set
// on every call.
func (t Tool) TargetRequired() bool { return t.targetRequired }

// Command is the program a tool runs for one set of arguments.
type Command struct {
	Program string
	Args    []string
	Env     []string // set for this program only
	SaveTo  string   // file that also gets the output
	FillDir string   // directory the program writes into
}

// tool describes a tool that the server implements itself.
func tool[T any](name, target, description string) Tool {
	return Tool{
		Name: name, Description: description, Target: target,
		targetRequired: targetRequired[T](target), args: reflect.TypeFor[T](),
	}
}

// targetRequired inspects T's own field tags for the json name target, the same way
// ModelSchema already does for every field, to tell whether a call can legitimately
// omit it.
func targetRequired[T any](target string) bool {
	if target == "" {
		return false
	}
	t := reflect.TypeFor[T]()
	for i := range t.NumField() {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name != target {
			continue
		}
		return !slices.Contains(strings.Split(opts, ","), "omitempty") || f.Tag.Get("model") == "required"
	}
	return true // Target names no field of T: a malformed tool definition, fail closed.
}

// program describes a tool that runs one program.
func program[T interface{ build(*builder) }](name, target, description string) Tool {
	t := tool[T](name, target, description)
	t.build = func(args map[string]any, b *builder) error {
		typed, err := decode[T](args)
		if err != nil {
			return err
		}
		typed.build(b)
		return b.err
	}
	return t
}

// decode refuses an argument that T does not know, so that nobody approves a call that
// says more than its command line shows.
func decode[T any](args map[string]any) (T, error) {
	var typed T
	raw, err := json.Marshal(args)
	if err != nil {
		return typed, fmt.Errorf("arguments: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&typed); err != nil {
		return typed, fmt.Errorf("arguments: %w", err)
	}
	return typed, nil
}

var byName = func() map[string]Tool {
	all := make(map[string]Tool)
	for _, t := range All() {
		if _, twice := all[t.Name]; twice {
			panic("toolspec: two tools are named " + t.Name)
		}
		all[t.Name] = t
	}
	return all
}()

// Lookup returns the tool with this name.
func Lookup(name string) (Tool, bool) {
	t, ok := byName[name]
	return t, ok
}

// All lists every tool.
func All() []Tool { return slices.Concat(scanTools, sessionTools, otherTools) }

// Programs lists the tools that run one program.
func Programs() []Tool {
	return slices.DeleteFunc(slices.Clone(scanTools), func(t Tool) bool { return !t.RunsProgram() })
}

// RunsProgram reports whether Build works for this tool.
func (t Tool) RunsProgram() bool { return t.build != nil }

// Build returns the program that args mean. wordlist finds the file behind the name
// of a wordlist.
func (t Tool) Build(args map[string]any, wordlist func(name string) (string, error)) (Command, error) {
	if !t.RunsProgram() {
		return Command{}, fmt.Errorf("%s runs no program", t.Name)
	}
	b := builder{wordlist: wordlist}
	if err := t.build(args, &b); err != nil {
		return Command{}, err
	}
	return b.cmd, nil
}

// Schema is what the server checks a call against.
func (t Tool) Schema() (*jsonschema.Schema, error) {
	s, err := jsonschema.ForType(t.args, &jsonschema.ForOptions{})
	if err != nil {
		return nil, fmt.Errorf("schema of %s: %w", t.Name, err)
	}
	return s, nil
}

// ModelSchema is Schema the way a model reads it: without the other names an argument
// may have, which exist because models mix them up (`model:"-"`), and with what a call
// is useless without (`model:"required"`).
func (t Tool) ModelSchema() (*jsonschema.Schema, error) {
	s, err := t.Schema()
	if err != nil {
		return nil, err
	}
	s.AdditionalProperties = nil // some model servers refuse it
	for i := range t.args.NumField() {
		field := t.args.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		switch field.Tag.Get("model") {
		case "-":
			delete(s.Properties, name)
			continue
		case "required":
			s.Required = append(s.Required, name)
		}
		// A pointer or a list may be null in Go. No model has to be told.
		if p := s.Properties[name]; p != nil && len(p.Types) == 2 && p.Types[0] == "null" {
			p.Type, p.Types = p.Types[1], nil
		}
	}
	return s, nil
}
